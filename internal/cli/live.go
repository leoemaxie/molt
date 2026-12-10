/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/term"
)

// applyView shows the progress of apply to a person. docs/HUMAN_VIEW.md.
type applyView interface {
	// Observe receives the engine's step events.
	Observe(engine.Event)
	// WantsOutput reports whether Output should be given what steps print.
	WantsOutput() bool
	Output(actionID, stream, line string)
	// Close leaves the terminal as it found it. It is safe to call twice.
	Close()
}

const (
	liveTailLines = 3 // lines a running step shows under its own
	keepOnFail    = 8 // lines of a failed step kept on screen
	refreshEvery  = 125 * time.Millisecond
)

// newApplyView picks the live view for a terminal that shows color and the
// plain one for everything else.
func (a *app) newApplyView(total int) applyView {
	if a.tty && a.style.On {
		v := newLiveView(a.stdout, a.style, a.sym, a.width(), time.Now)
		v.run(total)

		return v
	}

	return &plainView{a: a}
}

// width is the terminal width for output written to stdout.
func (a *app) width() int {
	if f, ok := a.stdout.(*os.File); ok {
		return term.Width(f)
	}

	return 80
}

// plainView prints two lines per step and never moves the cursor.
type plainView struct {
	a  *app
	mu sync.Mutex
}

func (p *plainView) WantsOutput() bool { return p.a.g.verbose }

func (p *plainView) Close() {}

func (p *plainView) Output(_, _, line string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	fmt.Fprintf(p.a.stdout, "       %s %s\n", p.a.style.Dim(p.a.sym.Bar), p.a.style.Dim(sanitize(line)))
}

func (p *plainView) Observe(ev engine.Event) {
	if ev.Action == nil {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	a := p.a
	if ev.Kind == engine.ActionStarted {
		fmt.Fprintf(a.stdout, "%s %s\n", a.style.Dim(fmt.Sprintf("[%d/%d]", ev.Index+1, ev.Total)), sanitize(ev.Action.Description))

		return
	}

	r := ev.Result

	switch r.Outcome {
	case executor.OutcomeDone:
		fmt.Fprintf(a.stdout, "       %s %s\n", a.style.Green("done"), a.style.Dim(fmtDuration(r.Duration)))

		if r.Backup != "" {
			fmt.Fprintf(a.stdout, "       %s\n", a.style.Dim("previous file kept at "+r.Backup))
		}
	case executor.OutcomeSkipped:
		fmt.Fprintf(a.stdout, "       %s\n", a.style.Dim("done in an earlier run"))
	case executor.OutcomeDryRun:
		fmt.Fprintf(a.stdout, "       %s\n", a.style.Dim("dry run"))
	case executor.OutcomeFailed:
		fmt.Fprintf(a.stdout, "       %s\n       %s\n", a.style.Red("failed"), strings.ReplaceAll(strings.TrimSpace(r.Error), "\n", "\n       "))
	}
}

// liveView draws a timeline: one permanent line per finished step and a live
// region at the bottom for the step that is running. It writes only through
// its own lock, so the refresh ticker and the engine do not interleave.
type liveView struct {
	mu    sync.Mutex
	w     io.Writer
	st    term.Style
	sym   term.Glyphs
	width int
	now   func() time.Time

	cur     *liveStep
	drawn   int // lines in the live region on screen now
	earlier int // steps done in an earlier run, not yet printed
	frame   int
	closed  bool

	stop chan struct{}
	done chan struct{}
}

type liveStep struct {
	desc    string
	started time.Time
	tail    []string // last liveTailLines lines, for the live region
	recent  []string // last keepOnFail lines, kept if the step fails
}

func newLiveView(w io.Writer, st term.Style, sym term.Glyphs, width int, now func() time.Time) *liveView {
	return &liveView{w: w, st: st, sym: sym, width: max(width, 20), now: now}
}

// run prints the header, hides the cursor and starts the refresh ticker.
func (v *liveView) run(total int) {
	v.mu.Lock()
	fmt.Fprintf(v.w, "%s\n\n", v.st.Bold(fmt.Sprintf("Applying %d %s", total, plural(total, "step", "steps"))))
	fmt.Fprint(v.w, "\x1b[?25l")
	v.mu.Unlock()

	v.stop, v.done = make(chan struct{}), make(chan struct{})

	go func() {
		defer close(v.done)

		t := time.NewTicker(refreshEvery)
		defer t.Stop()

		for {
			select {
			case <-v.stop:
				return
			case <-t.C:
				v.tick()
			}
		}
	}()
}

func (v *liveView) WantsOutput() bool { return true }

func (v *liveView) Observe(ev engine.Event) {
	if ev.Action == nil {
		return
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.closed {
		return
	}

	if ev.Kind == engine.ActionStarted {
		// Drawn by the next refresh, so steps that finish at once never flicker.
		v.cur = &liveStep{desc: sanitize(ev.Action.Description), started: v.now()}

		return
	}

	v.erase()

	step := v.cur
	v.cur = nil

	r := ev.Result
	if r.Outcome == executor.OutcomeSkipped {
		v.earlier++

		return
	}

	v.flushEarlier()

	desc := sanitize(r.Description)

	switch r.Outcome {
	case executor.OutcomeFailed:
		fmt.Fprintf(v.w, "  %s  %s\n", v.st.Red(v.sym.Fail), v.cut(desc, 5))

		for _, l := range strings.Split(strings.TrimSpace(r.Error), "\n") {
			fmt.Fprintf(v.w, "     %s\n", v.cut(sanitize(l), 5))
		}

		if step != nil {
			for _, l := range step.recent {
				fmt.Fprintf(v.w, "     %s %s\n", v.st.Dim(v.sym.Bar), v.st.Dim(v.cut(l, 7)))
			}
		}
	case executor.OutcomeDryRun:
		fmt.Fprintf(v.w, "  %s  %s %s\n", v.st.Dim(v.sym.OK), v.cut(desc, 5+len(" (dry run)")), v.st.Dim("(dry run)"))
	default:
		fmt.Fprintf(v.w, "  %s  %s\n", v.st.Green(v.sym.OK), v.row(desc, fmtDuration(r.Duration)))
	}
}

func (v *liveView) Output(_, _, line string) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.cur == nil {
		return
	}

	line = sanitize(line)
	if strings.TrimSpace(line) == "" {
		return
	}

	v.cur.tail = appendLast(v.cur.tail, line, liveTailLines)
	v.cur.recent = appendLast(v.cur.recent, line, keepOnFail)
}

// tick redraws the live region: spinner, elapsed time and the output tail.
func (v *liveView) tick() {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.closed || v.cur == nil {
		return
	}

	v.frame++
	v.erase()

	spin := v.sym.Spinner[v.frame%len(v.sym.Spinner)]
	elapsed := fmtDuration(v.now().Sub(v.cur.started))

	lines := []string{fmt.Sprintf("  %s  %s", v.st.Cyan(spin), v.row(v.cur.desc, elapsed))}
	for _, l := range v.cur.tail {
		lines = append(lines, fmt.Sprintf("     %s %s", v.st.Dim(v.sym.Bar), v.st.Dim(v.cut(l, 7))))
	}

	for _, l := range lines {
		fmt.Fprintln(v.w, l)
	}

	v.drawn = len(lines)
}

func (v *liveView) Close() {
	v.mu.Lock()

	if v.closed {
		v.mu.Unlock()

		return
	}

	v.closed = true

	v.erase()
	v.flushEarlier()
	fmt.Fprint(v.w, "\x1b[?25h")
	v.mu.Unlock()

	if v.stop != nil {
		close(v.stop)
		<-v.done
	}
}

// erase removes the live region from the screen. The cursor sits on the line
// below it, so go up by its height and clear to the end.
func (v *liveView) erase() {
	if v.drawn == 0 {
		return
	}

	fmt.Fprintf(v.w, "\x1b[%dA\r\x1b[J", v.drawn)
	v.drawn = 0
}

func (v *liveView) flushEarlier() {
	if v.earlier == 0 {
		return
	}

	fmt.Fprintf(v.w, "  %s  %s\n", v.st.Dim(v.sym.Earlier), v.st.Dim(fmt.Sprintf("%d %s done in an earlier run", v.earlier, plural(v.earlier, "step", "steps"))))
	v.earlier = 0
}

// row is a description with a time at the right, cut to fit the terminal.
func (v *liveView) row(desc, took string) string {
	col := min(v.width-12, 64)
	desc = v.cutTo(desc, col)

	return desc + strings.Repeat(" ", max(col-runeLen(desc), 0)) + "  " + v.st.Dim(took)
}

// cut shortens text so a line that starts after indent columns fits.
func (v *liveView) cut(text string, indent int) string { return v.cutTo(text, v.width-1-indent) }

func (v *liveView) cutTo(text string, n int) string {
	if runeLen(text) <= n {
		return text
	}

	ell := []rune(v.sym.Ellipsis)
	r := []rune(text)

	return string(r[:max(n-len(ell), 0)]) + v.sym.Ellipsis
}

func runeLen(s string) int { return len([]rune(s)) }

func appendLast(list []string, line string, n int) []string {
	list = append(list, line)
	if len(list) > n {
		list = list[len(list)-n:]
	}

	return list
}

var (
	csiSequence = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	oscSequence = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

// sanitize makes a line a tool printed safe to show inside the live region:
// no escape sequences and no control characters, which could move the cursor
// or colour what follows.
func sanitize(line string) string {
	line = oscSequence.ReplaceAllString(line, "")
	line = csiSequence.ReplaceAllString(line, "")

	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
			return -1
		}

		return r
	}, line)
}

// fmtDuration is a short time: 0.4s, 12s, 3m 12s.
func fmtDuration(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}

	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}

	return many
}
