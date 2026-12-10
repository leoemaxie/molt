/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package manual keeps the checklist of steps Molt cannot do for a person.
// See docs/MANUAL_STEPS.md.
package manual

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Schema names the state file's shape.
const Schema = "molt.manualstate.v1"

// How a step was done.
const (
	ViaAcknowledged = "acknowledged" // the person said so
	ViaVerified     = "verified"     // Molt saw it was no longer needed
)

// Reasons carried by Error, stable so callers can branch on them.
const (
	ReasonNoSteps     = "no_manual_steps"
	ReasonUnknownStep = "unknown_step"
)

// Error is a failure the caller can explain with a reason.
type Error struct{ Reason, Msg string }

func (e *Error) Error() string { return e.Msg }

// minPrefix is the shortest text that picks a step by its ID.
const minPrefix = 4

// Entry is one manual step.
type Entry struct {
	ID          string     `json:"id"`
	Plugin      string     `json:"plugin"`
	Description string     `json:"description"`
	Reason      string     `json:"reason,omitempty"`
	Seen        time.Time  `json:"seen"`
	DoneAt      *time.Time `json:"done_at,omitempty"`
	Via         string     `json:"via,omitempty"`
}

// Done reports whether the step is finished.
func (e Entry) Done() bool { return e.DoneAt != nil }

// Ledger is the checklist for one bundle, in the order steps were first seen.
type Ledger struct {
	Schema string  `json:"schema"`
	Steps  []Entry `json:"steps"`
}

// Path is where the checklist for a manifest key is kept.
func Path(stateDir, key string) string {
	return filepath.Join(stateDir, "manual-"+key+".json")
}

// Load reads a checklist. A missing file is an empty one.
func Load(path string) (*Ledger, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Ledger{Schema: Schema}, nil
	}

	if err != nil {
		return nil, err
	}

	var l Ledger
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if l.Schema != Schema {
		return nil, fmt.Errorf("%s: unknown schema %q", path, l.Schema)
	}

	return &l, nil
}

// Save writes the checklist, through a temporary file so a reader never
// sees half of it.
func (l *Ledger) Save(path string) error {
	l.Schema = Schema

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	if err := enc.Encode(l); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".manual-*.tmp")
	if err != nil {
		return err
	}

	_, werr := tmp.Write(buf.Bytes())
	cerr := tmp.Close()

	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())

		return err
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())

		return err
	}

	return nil
}

func (l *Ledger) find(id string) *Entry {
	for i := range l.Steps {
		if l.Steps[i].ID == id {
			return &l.Steps[i]
		}
	}

	return nil
}

// IsDone reports whether the step with this ID is finished. An unknown step
// is not.
func (l *Ledger) IsDone(id string) bool {
	e := l.find(id)

	return e != nil && e.Done()
}

// Open lists the steps still to do.
func (l *Ledger) Open() []Entry {
	var out []Entry

	for _, e := range l.Steps {
		if !e.Done() {
			out = append(out, e)
		}
	}

	return out
}

// Record adds the manual steps of a plan that are not yet on the list. A step
// Molt had marked verified that comes back is open again. It never resolves
// anything, so it is safe with a plan made for only some plugins. It reports
// whether anything changed.
func (l *Ledger) Record(actions []pluginapi.Action, now time.Time) bool {
	changed := false

	for _, a := range actions {
		if a.Status != pluginapi.StatusManual {
			continue
		}

		e := l.find(a.ID)
		if e == nil {
			l.Steps = append(l.Steps, Entry{ID: a.ID, Plugin: a.Plugin, Description: a.Description, Reason: a.Reason, Seen: now.UTC().Truncate(time.Second)})
			changed = true

			continue
		}

		if e.Done() && e.Via == ViaVerified {
			e.DoneAt, e.Via = nil, ""
			changed = true
		}

		if e.Description != a.Description || e.Reason != a.Reason {
			e.Description, e.Reason = a.Description, a.Reason
			changed = true
		}
	}

	return changed
}

// Sync is Record for a complete plan, which also resolves: an open step that
// is no longer manual in the plan is marked verified. It returns the steps it
// resolved. Use it only with a plan made for every plugin.
func (l *Ledger) Sync(actions []pluginapi.Action, now time.Time) []Entry {
	l.Record(actions, now)

	stillManual := map[string]bool{}

	for _, a := range actions {
		if a.Status == pluginapi.StatusManual {
			stillManual[a.ID] = true
		}
	}

	var resolved []Entry

	for i := range l.Steps {
		e := &l.Steps[i]
		if e.Done() || stillManual[e.ID] {
			continue
		}

		t := now.UTC().Truncate(time.Second)
		e.DoneAt, e.Via = &t, ViaVerified
		resolved = append(resolved, *e)
	}

	return resolved
}

// match returns the entries an argument names: all open ones for "all",
// otherwise those whose ID starts with it.
func (l *Ledger) match(arg string, want func(Entry) bool) ([]*Entry, error) {
	var out []*Entry

	if strings.EqualFold(arg, "all") {
		for i := range l.Steps {
			if want(l.Steps[i]) {
				out = append(out, &l.Steps[i])
			}
		}

		return out, nil
	}

	arg = strings.ToLower(arg)
	if len(arg) < minPrefix {
		return nil, &Error{ReasonUnknownStep, fmt.Sprintf("%q is too short to name a step; give at least %d characters of its ID, or \"all\"", arg, minPrefix)}
	}

	for i := range l.Steps {
		if strings.HasPrefix(l.Steps[i].ID, arg) && want(l.Steps[i]) {
			out = append(out, &l.Steps[i])
		}
	}

	switch len(out) {
	case 0:
		return nil, &Error{ReasonUnknownStep, fmt.Sprintf("no step to change starts with %q; \"molt verify\" lists them", arg)}
	case 1:
		return out, nil
	}

	return nil, &Error{ReasonUnknownStep, fmt.Sprintf("%d steps start with %q; give more of the ID", len(out), arg)}
}

func (l *Ledger) change(args []string, want func(Entry) bool, apply func(*Entry)) ([]Entry, error) {
	if len(l.Steps) == 0 {
		return nil, &Error{ReasonNoSteps, "no manual steps are recorded for this bundle yet; run \"molt verify\" first"}
	}

	// Resolve every argument before changing anything, so a typo in the last
	// one does not leave the first applied.
	var picked []*Entry

	for _, arg := range args {
		got, err := l.match(arg, want)
		if err != nil {
			return nil, err
		}

		picked = append(picked, got...)
	}

	var out []Entry

	seen := map[string]bool{}

	for _, e := range picked {
		if seen[e.ID] {
			continue
		}

		seen[e.ID] = true

		apply(e)

		out = append(out, *e)
	}

	return out, nil
}

// Ack marks steps done on the person's word. An argument is "all" or the
// start of a step ID. Steps already done are left alone.
func (l *Ledger) Ack(args []string, now time.Time) ([]Entry, error) {
	t := now.UTC().Truncate(time.Second)

	return l.change(args, func(e Entry) bool { return !e.Done() }, func(e *Entry) { e.DoneAt, e.Via = &t, ViaAcknowledged })
}

// Unack reopens steps a person had marked done.
func (l *Ledger) Unack(args []string) ([]Entry, error) {
	return l.change(args, func(e Entry) bool { return e.Done() && e.Via == ViaAcknowledged }, func(e *Entry) { e.DoneAt, e.Via = nil, "" })
}

// View is a step as a task, for people and for agents.
type View struct {
	ID          string `json:"id"`
	Plugin      string `json:"plugin"`
	Task        string `json:"task"`
	Why         string `json:"why,omitempty"`
	State       string `json:"state"` // open or done
	Via         string `json:"via,omitempty"`
	HowToVerify string `json:"how_to_verify"`
	MarkDone    string `json:"mark_done"`
}

// ViewOf describes a step. flags is what the commands need to find the
// bundle, such as ` -bundle /mnt/usb/b`, or empty for the default.
func ViewOf(e Entry, flags string) View {
	v := View{
		ID: e.ID, Plugin: e.Plugin, Task: e.Description, Why: e.Reason, State: "open", Via: e.Via,
		HowToVerify: "molt verify" + flags, MarkDone: "molt done" + flags + " " + e.ID,
	}
	if e.Done() {
		v.State = "done"
	}

	return v
}

// Views describes every step on the list.
func (l *Ledger) Views(flags string) []View {
	out := make([]View, 0, len(l.Steps))
	for _, e := range l.Steps {
		out = append(out, ViewOf(e, flags))
	}

	return out
}
