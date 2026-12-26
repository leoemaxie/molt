/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/manual"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/pkg/manifest"
)

// home is what the first screen knows. It is read from files only: nothing
// is planned and nothing is scanned.
type home struct {
	bundle   string    // the bundle folder looked at
	stateDir string    // where the journal and manual steps list are kept
	host     string    // this computer's name
	now      time.Time // for "2 days ago"
}

// printHome says where the person is in a move and what to do next. docs/MANUAL_STEPS.md.
func (a *app) printHome(h home) {
	s := a.style

	fmt.Fprintf(a.stdout, "%s   %s\n\n", s.Bold("Molt"), "moves your developer environment to a new machine")

	_, path := resolveBundle(h.bundle)

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(a.stdout, "%s   %s\n\n", s.Bold("Bundle"), s.Dim("none in this folder yet"))
		fmt.Fprintf(a.stdout, "%s   %s\n", s.Bold("Next"), "on the old computer: "+s.Cyan("molt scan"))
		fmt.Fprintf(a.stdout, "       %s\n", "on the new computer: "+s.Cyan("molt pull")+s.Dim("   (or copy the bundle folder here)"))
		a.homeFooter()

		return
	}

	m, perr := manifest.Parse(data)
	if err != nil || perr != nil {
		fmt.Fprintf(a.stdout, "%s   %s\n\n", s.Bold("Bundle"), s.Red(path+" cannot be read"))
		fmt.Fprintf(a.stdout, "%s   %s\n", s.Bold("Next"), s.Cyan("molt doctor -bundle "+h.bundle)+s.Dim("   shows what is wrong"))
		a.homeFooter()

		return
	}

	where := strings.TrimSpace(m.Machine.Hostname + " (" + m.Machine.OS + ")")
	fmt.Fprintf(a.stdout, "%s   %s  ·  scanned on %s %s  ·  %d items\n", s.Bold("Bundle"), h.bundle, where, ago(h.now, m.Machine.ScannedAt), len(m.Items))

	key := engine.JournalKeyFor(data)
	_, journal := os.Stat(filepath.Join(h.stateDir, "journal-"+key+".jsonl")) //nolint:gosec // G703: key is a hash of the manifest contents
	applied := journal == nil

	led, err := manual.Load(manual.Path(h.stateDir, key))
	if err != nil {
		led = &manual.Ledger{}
	}

	open := len(led.Open())
	sameComputer := m.Machine.Hostname != "" && strings.EqualFold(m.Machine.Hostname, h.host)
	flags := bundleFlag(h.bundle)

	var state, next, why string

	switch {
	case applied && open > 0:
		state = fmt.Sprintf("started here  ·  %d manual %s open", open, plural(open, "step", "steps"))
		next, why = "molt verify"+flags, "check the steps that are left for you"
	case applied:
		state = "started here"
		next, why = "molt apply"+flags, "continues where it stopped; nothing runs twice"
	case sameComputer:
		state = "this is the computer it was scanned on"
		next, why = "molt doctor"+flags, "see what to fix before you move"
	default:
		state = "not applied here yet"
		next, why = "molt plan -save"+flags, "see what would happen, then apply it by its ID"
	}

	fmt.Fprintf(a.stdout, "%s    %s\n\n", s.Bold("State"), state)
	fmt.Fprintf(a.stdout, "%s   %s   %s\n", s.Bold("Next"), s.Cyan(next), s.Dim(why))
	a.homeFooter()
}

func (a *app) homeFooter() {
	fmt.Fprintf(a.stdout, "\n%s\n", a.style.Dim("molt help lists every command."))
}

// ago says how long before now a time was, in the words a person uses.
func ago(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}

	d := now.Sub(t)

	switch {
	case d < 0, d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d %s ago", int(d.Minutes()), plural(int(d.Minutes()), "minute", "minutes"))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d %s ago", int(d.Hours()), plural(int(d.Hours()), "hour", "hours"))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d %s ago", int(d.Hours()/24), plural(int(d.Hours()/24), "day", "days"))
	}

	return "on " + t.Format("2 Jan 2006")
}

// showHome prints the first screen, for a bare "molt" in a terminal.
func (a *app) showHome() {
	host, _ := os.Hostname()
	a.printHome(home{bundle: defaultBundle, stateDir: platform.Current().StateDir(), host: host, now: time.Now()})
}
