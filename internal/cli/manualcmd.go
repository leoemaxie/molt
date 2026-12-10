/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/manual"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// bundleFlag is what a command needs to find a bundle that is not in the
// default place: empty, or ` -bundle PATH`.
func bundleFlag(bundle string) string {
	if bundle == defaultBundle {
		return ""
	}

	if strings.ContainsAny(bundle, " \t") {
		bundle = `"` + bundle + `"`
	}

	return " -bundle " + bundle
}

// manualTracker is the checklist of manual steps for one bundle. Its methods
// accept a nil tracker, which behaves as an empty list that is never saved.
type manualTracker struct {
	led   *manual.Ledger
	path  string
	flags string
}

// openManual reads the checklist for the bundle whose manifest is data. A
// list that cannot be read is reported and treated as empty: it is a
// convenience and must never stop a move.
func (a *app) openManual(stateDir string, data []byte, bundle string) *manualTracker {
	path := manual.Path(stateDir, engine.JournalKeyFor(data))

	led, err := manual.Load(path)
	if err != nil {
		fmt.Fprintf(a.stderr, "%s the manual steps list could not be read and is ignored: %v\n", a.style.Yellow("warning:"), err)

		led = &manual.Ledger{Schema: manual.Schema}
	}

	return &manualTracker{led: led, path: path, flags: bundleFlag(bundle)}
}

func (m *manualTracker) done(id string) bool { return m != nil && m.led.IsDone(id) }

// flagsOrEmpty is the bundle flag for commands to suggest.
func (m *manualTracker) flagsOrEmpty() string {
	if m == nil {
		return ""
	}

	return m.flags
}

// record adds the plan's manual steps to the list and saves it.
func (m *manualTracker) record(a *app, actions []pluginapi.Action, save bool) {
	if m == nil {
		return
	}

	if m.led.Record(actions, time.Now()) && save {
		if err := m.led.Save(m.path); err != nil {
			fmt.Fprintf(a.stderr, "%s could not save the manual steps list: %v\n", a.style.Yellow("warning:"), err)
		}
	}
}

// views describes the plan's manual steps as tasks, in plan order.
func (m *manualTracker) views(actions []pluginapi.Action) []manual.View {
	if m == nil {
		return nil
	}

	var out []manual.View

	for _, act := range actions {
		if act.Status != pluginapi.StatusManual {
			continue
		}

		for _, e := range m.led.Steps {
			if e.ID == act.ID {
				out = append(out, manual.ViewOf(e, m.flags))

				break
			}
		}
	}

	return out
}

// split divides a plan's manual steps into those still open and those the
// person has done.
func (m *manualTracker) split(actions []pluginapi.Action) (open, done []pluginapi.Action) {
	for _, act := range actions {
		if act.Status != pluginapi.StatusManual {
			continue
		}

		if m.done(act.ID) {
			done = append(done, act)
		} else {
			open = append(open, act)
		}
	}

	return open, done
}

type verifyData struct {
	Bundle   string        `json:"bundle"`
	Open     int           `json:"open"`
	Done     int           `json:"done"`
	Resolved []string      `json:"resolved,omitempty"` // steps Molt found done on this check
	Steps    []manual.View `json:"steps"`
}

func verifyCommand() command {
	return command{
		name:    "verify",
		summary: "Check the steps Molt cannot do for you, and show what is left.\nA step is done when Molt can see it is (a key now in place, a tool now on PATH) or when you said so with \"molt done\".",
		usage:   "verify [-bundle DIR]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", defaultBundle, "bundle directory or molt.toml path")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("verify takes no arguments")
				}

				eng, plan, data, dir, err := a.loadPlan(ctx, *bundle, "", false)
				if err != nil {
					return err
				}

				m := a.openManual(eng.Env.Platform.StateDir(), data, *bundle)
				resolved := m.led.Sync(plan.Actions, time.Now())

				if err := m.led.Save(m.path); err != nil {
					return fmt.Errorf("save the manual steps list: %w", err)
				}

				out := verifyData{Bundle: dir, Open: len(m.led.Open()), Steps: m.led.Views(m.flags)}
				out.Done = len(out.Steps) - out.Open

				for _, e := range resolved {
					out.Resolved = append(out.Resolved, e.ID)
				}

				if a.g.json {
					a.emitJSON("molt.verify.v1", out, plan.Warnings)

					return nil
				}

				a.printChecklist(m, len(resolved))

				return nil
			}
		},
	}
}

type doneData struct {
	Bundle  string        `json:"bundle"`
	Undone  bool          `json:"undone,omitempty"`
	Changed []manual.View `json:"changed"`
	Open    int           `json:"open"`
}

func doneCommand() command {
	return command{
		name:    "done",
		summary: "Say that you did a manual step, or take that back with -undo.\nA step is named by the start of its ID (at least 4 characters, shown by \"molt verify\"), or \"all\".",
		usage:   "done [-bundle DIR] [-undo] STEP...",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", defaultBundle, "bundle directory or molt.toml path")
			undo := fs.Bool("undo", false, "reopen steps you had marked done")

			return func(ctx context.Context, a *app, args []string) error {
				args, err := parseInterleaved(fs, args)
				if err != nil {
					return usageError{err.Error()}
				}

				if len(args) == 0 {
					return usagef("done needs at least one step: the start of an ID from \"molt verify\", or \"all\"")
				}

				_, path := resolveBundle(*bundle)

				data, err := os.ReadFile(path)
				if errors.Is(err, os.ErrNotExist) {
					return noBundle(path)
				}

				if err != nil {
					return err
				}

				dir, _ := resolveBundle(*bundle)
				m := a.openManual(platform.Current().StateDir(), data, *bundle)

				var changed []manual.Entry
				if *undo {
					changed, err = m.led.Unack(args)
				} else {
					changed, err = m.led.Ack(args, time.Now())
				}

				if err != nil {
					var me *manual.Error
					if errors.As(err, &me) {
						return codedError{code: "error", reason: me.Reason, next: "molt verify" + m.flags, msg: me.Msg}
					}

					return err
				}

				if err := m.led.Save(m.path); err != nil {
					return fmt.Errorf("save the manual steps list: %w", err)
				}

				out := doneData{Bundle: dir, Undone: *undo, Changed: []manual.View{}, Open: len(m.led.Open())}
				for _, e := range changed {
					out.Changed = append(out.Changed, manual.ViewOf(e, m.flags))
				}

				if a.g.json {
					a.emitJSON("molt.done.v1", out, nil)

					return nil
				}

				a.printDone(out, m)

				return nil
			}
		},
	}
}
