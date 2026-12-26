/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/term"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// screen is a tiny terminal: enough of the escape sequences the views use to
// show what a person would see once everything has been drawn and erased.
type screen struct {
	rows         [][]rune
	r, c         int
	cursorHidden bool
	raw          bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.raw.Write(p)

	in := []rune(string(p))

	for i := 0; i < len(in); i++ {
		switch ch := in[i]; {
		case ch == '\x1b' && i+1 < len(in) && in[i+1] == '[':
			j := i + 2
			for j < len(in) && (in[j] < '@' || in[j] > '~') {
				j++
			}

			if j < len(in) {
				s.csi(string(in[i+2:j]), in[j])
			}

			i = j
		case ch == '\n':
			s.r, s.c = s.r+1, 0
		case ch == '\r':
			s.c = 0
		default:
			s.put(ch)
		}
	}

	return len(p), nil
}

func (s *screen) put(ch rune) {
	for len(s.rows) <= s.r {
		s.rows = append(s.rows, nil)
	}

	for len(s.rows[s.r]) <= s.c {
		s.rows[s.r] = append(s.rows[s.r], ' ')
	}

	s.rows[s.r][s.c] = ch
	s.c++
}

func (s *screen) csi(params string, final rune) {
	n := 1
	if p := strings.TrimLeft(params, "?"); p != "" && final == 'A' {
		n = 0
		for _, d := range p {
			n = n*10 + int(d-'0')
		}
	}

	switch final {
	case 'A':
		s.r = max(s.r-n, 0)
	case 'J':
		if s.r < len(s.rows) {
			if s.c < len(s.rows[s.r]) {
				s.rows[s.r] = s.rows[s.r][:s.c]
			}

			s.rows = s.rows[:s.r+1]
		}
	case 'K':
		if s.r < len(s.rows) && s.c < len(s.rows[s.r]) {
			s.rows[s.r] = s.rows[s.r][:s.c]
		}
	case 'l':
		if params == "?25" {
			s.cursorHidden = true
		}
	case 'h':
		if params == "?25" {
			s.cursorHidden = false
		}
	}
}

// lines is the visible text, one string per row, without trailing blanks.
func (s *screen) lines() []string {
	var out []string

	for _, r := range s.rows {
		out = append(out, strings.TrimRight(string(r), " "))
	}

	// The cursor rests on an empty row after the last newline.
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}

	return out
}

func (s *screen) text() string { return strings.Join(s.lines(), "\n") }

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestLive(width int) (*liveView, *screen, *clock) {
	scr, clk := &screen{}, &clock{t: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)}
	v := newLiveView(scr, term.Style{On: true}, term.GlyphsFor(true), width, clk.now)

	return v, scr, clk
}

func started(desc string) engine.Event {
	return engine.Event{Kind: engine.ActionStarted, Index: 0, Total: 3, Action: &pluginapi.Action{ID: "a", Description: desc}}
}

func finished(desc string, out executor.Outcome, took time.Duration, errText string) engine.Event {
	return engine.Event{
		Kind: engine.ActionFinished, Index: 0, Total: 3, Action: &pluginapi.Action{ID: "a", Description: desc},
		Result: &executor.ActionResult{Description: desc, Outcome: out, Duration: took, Error: errText},
	}
}

func TestLiveStepFromStartToFinish(t *testing.T) {
	v, scr, clk := newTestLive(80)

	v.Observe(started("Install Git"))
	v.Output("a", "stdout", "Downloading git.exe")
	v.Output("a", "stdout", "Verifying checksum")

	clk.t = clk.t.Add(3 * time.Second)

	v.tick()

	got := scr.lines()
	if len(got) != 3 || !strings.Contains(got[0], "Install Git") || !strings.Contains(got[0], "3.0s") ||
		!strings.Contains(got[1], "│ Downloading git.exe") || !strings.Contains(got[2], "│ Verifying checksum") {
		t.Fatalf("live region:\n%s", scr.text())
	}

	// A second refresh replaces the region, it does not stack another one.
	v.tick()

	if len(scr.lines()) != 3 {
		t.Fatalf("region stacked:\n%s", scr.text())
	}

	v.Observe(finished("Install Git", executor.OutcomeDone, 1800*time.Millisecond, ""))

	got = scr.lines()
	if len(got) != 1 || !strings.HasPrefix(got[0], "  ✓  Install Git") || !strings.HasSuffix(got[0], "1.8s") {
		t.Fatalf("after finishing, only the permanent line should stay:\n%s", scr.text())
	}
}

func TestLiveFastStepsNeverFlicker(t *testing.T) {
	v, scr, _ := newTestLive(80)

	v.Observe(started("Set a variable"))
	v.Observe(finished("Set a variable", executor.OutcomeDone, 3*time.Millisecond, ""))

	if strings.Contains(scr.raw.String(), "⠙") || strings.Contains(scr.raw.String(), "\x1b[1A") {
		t.Errorf("a step that finished before the first refresh was drawn live: %q", scr.raw.String())
	}

	if got := scr.lines(); len(got) != 1 || !strings.Contains(got[0], "Set a variable") {
		t.Errorf("screen:\n%s", scr.text())
	}
}

func TestLiveCollapsesStepsFromAnEarlierRun(t *testing.T) {
	v, scr, _ := newTestLive(80)

	for range 3 {
		v.Observe(started("old"))
		v.Observe(finished("old", executor.OutcomeSkipped, 0, ""))
	}

	v.Observe(started("New step"))
	v.Observe(finished("New step", executor.OutcomeDone, time.Second, ""))

	got := scr.lines()
	if len(got) != 2 || !strings.Contains(got[0], "↻  3 steps done in an earlier run") || !strings.Contains(got[1], "New step") {
		t.Fatalf("screen:\n%s", scr.text())
	}
}

func TestLiveCollapsedLineIsPrintedAtTheEnd(t *testing.T) {
	v, scr, _ := newTestLive(80)

	v.Observe(started("old"))
	v.Observe(finished("old", executor.OutcomeSkipped, 0, ""))
	v.Close()

	if got := scr.lines(); len(got) != 1 || !strings.Contains(got[0], "1 step done in an earlier run") {
		t.Fatalf("screen:\n%s", scr.text())
	}
}

func TestLiveFailureKeepsItsOutput(t *testing.T) {
	v, scr, clk := newTestLive(80)

	v.Observe(started("Install Foo"))

	for _, l := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"} {
		v.Output("a", "stderr", l)
	}

	clk.t = clk.t.Add(time.Second)

	v.tick()

	if len(scr.lines()) != 1+liveTailLines {
		t.Fatalf("live region should show %d output lines:\n%s", liveTailLines, scr.text())
	}

	v.Observe(finished("Install Foo", executor.OutcomeFailed, time.Second, "exit status 1: no such package"))

	got := scr.lines()
	if len(got) != 1+1+keepOnFail || !strings.Contains(got[0], "✗  Install Foo") || !strings.Contains(got[1], "exit status 1: no such package") {
		t.Fatalf("a failure keeps its error and the last %d lines:\n%s", keepOnFail, scr.text())
	}

	if !strings.Contains(got[2], "│ three") || !strings.Contains(got[len(got)-1], "│ ten") {
		t.Errorf("kept the wrong lines:\n%s", scr.text())
	}
}

func TestLiveStripsEscapesFromOutput(t *testing.T) {
	v, scr, _ := newTestLive(80)

	v.Observe(started("Install"))
	v.Output("a", "stdout", "\x1b[2J\x1b[Hbefore\x1b[31m red \x1b[0m\x1b]0;title\x07after\rbell\x07")
	v.tick()

	if strings.Contains(scr.raw.String(), "\x1b[2J") || strings.Contains(scr.raw.String(), "title") {
		t.Fatalf("a tool's escape sequences reached the terminal: %q", scr.raw.String())
	}

	got := scr.lines()
	if len(got) != 2 || !strings.Contains(got[1], "before red afterbell") {
		t.Fatalf("screen:\n%s", scr.text())
	}
}

func TestLiveCutsLinesToTheWidth(t *testing.T) {
	v, scr, _ := newTestLive(40)

	long := strings.Repeat("abcdefghij", 10)

	v.Observe(started(long))
	v.Output("a", "stdout", long)
	v.tick()

	for i, l := range scr.lines() {
		if n := len([]rune(l)); n > 39 {
			t.Errorf("row %d is %d columns wide, terminal is 40 (a wrapped row breaks the redraw): %q", i, n, l)
		}
	}

	v.Observe(finished(long, executor.OutcomeFailed, time.Second, long))

	for i, l := range scr.lines() {
		if n := len([]rune(l)); n > 39 {
			t.Errorf("after failing, row %d is %d wide: %q", i, n, l)
		}
	}

	if !strings.Contains(scr.text(), "…") {
		t.Error("cut lines should end with an ellipsis")
	}
}

func TestLiveAsciiGlyphs(t *testing.T) {
	scr := &screen{}
	v := newLiveView(scr, term.Style{}, term.GlyphsFor(false), 80, time.Now)

	v.Observe(started("Install"))
	v.Output("a", "stdout", "hello")
	v.tick()
	v.Observe(finished("Install", executor.OutcomeDone, time.Second, ""))

	for _, r := range scr.text() {
		if r > 0x7e {
			t.Fatalf("non-ASCII %q on screen:\n%s", r, scr.text())
		}
	}

	if !strings.HasPrefix(scr.lines()[0], "  +  Install") {
		t.Errorf("screen:\n%s", scr.text())
	}
}

func TestLiveCloseLeavesTheTerminalClean(t *testing.T) {
	v, scr, _ := newTestLive(80)

	v.run(3)

	if !scr.cursorHidden {
		t.Error("cursor should be hidden while live")
	}

	v.Observe(started("Install Git"))
	time.Sleep(3 * refreshEvery) // let the real ticker draw the region

	v.Close() // as when apply is interrupted

	if scr.cursorHidden {
		t.Error("cursor still hidden after Close")
	}

	got := scr.lines()
	if len(got) != 1 || got[0] != "Applying 3 steps" {
		t.Fatalf("Close should erase the live region and leave the header:\n%s", scr.text())
	}

	v.Close() // twice is fine

	v.Observe(finished("late", executor.OutcomeDone, time.Second, ""))

	if len(scr.lines()) != 1 {
		t.Errorf("events after Close must be ignored:\n%s", scr.text())
	}
}

func TestPlainViewPrintsTwoLinesPerStep(t *testing.T) {
	var out bytes.Buffer

	a := &app{stdout: &out, stderr: &out, sym: term.GlyphsFor(false)}
	p := &plainView{a: a}

	if p.WantsOutput() {
		t.Error("plain view should not ask for output unless -verbose")
	}

	p.Observe(started("Install Git"))
	p.Observe(finished("Install Git", executor.OutcomeDone, 1800*time.Millisecond, ""))
	p.Observe(started("Install Foo"))
	p.Observe(finished("Install Foo", executor.OutcomeFailed, time.Second, "exit status 1\nsecond line"))

	want := "[1/3] Install Git\n       done 1.8s\n[1/3] Install Foo\n       failed\n       exit status 1\n       second line\n"
	if out.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", out.String(), want)
	}

	a.g.verbose = true

	out.Reset()

	if !p.WantsOutput() {
		t.Error("verbose plain view wants output")
	}

	p.Output("a", "stdout", "\x1b[31mhello\x1b[0m")

	if out.String() != "       | hello\n" {
		t.Errorf("verbose output = %q", out.String())
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                                "plain",
		"tab\tseparated":                       "tab separated",
		"\x1b[1;31mred\x1b[0m":                 "red",
		"\x1b]8;;http://x\x07link\x1b]8;;\x07": "link",
		"a\x00b\x07c\rd":                       "abcd",
		"café ✓":                               "café ✓",
	} {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFmtDuration(t *testing.T) {
	for in, want := range map[time.Duration]string{
		400 * time.Millisecond:  "0.4s",
		9900 * time.Millisecond: "9.9s",
		12 * time.Second:        "12s",
		192 * time.Second:       "3m 12s",
		65 * time.Minute:        "1h 05m",
	} {
		if got := fmtDuration(in); got != want {
			t.Errorf("fmtDuration(%v) = %q, want %q", in, got, want)
		}
	}
}
