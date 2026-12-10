/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package executor carries out an approved plan. It is the only part of
// Molt that changes the machine. Every action is journaled before and after
// it runs, completed actions are skipped on the next run, and one failure
// does not stop the rest.
package executor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/journal"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Outcome of one action.
type Outcome string

// Outcomes.
const (
	OutcomeDone    Outcome = "done"
	OutcomeSkipped Outcome = "skipped" // finished in an earlier run
	OutcomeFailed  Outcome = "failed"
	OutcomeDryRun  Outcome = "dry-run"
)

// ActionResult reports one action.
type ActionResult struct {
	ActionID    string        `json:"action_id"`
	Description string        `json:"description"`
	Outcome     Outcome       `json:"outcome"`
	Error       string        `json:"error,omitempty"`
	Backup      string        `json:"backup,omitempty"`
	Duration    time.Duration `json:"duration_ns"`
}

// Result reports a whole run.
type Result struct {
	Actions []ActionResult `json:"actions"`
	Done    int            `json:"done"`
	Skipped int            `json:"skipped"`
	Failed  int            `json:"failed"`
	Journal string         `json:"journal,omitempty"`
}

// Event is sent to the observer as actions start and finish.
type Event struct {
	Index, Total int
	Action       pluginapi.Action
	Result       *ActionResult // nil when the action is starting
}

// Options control a run.
type Options struct {
	DryRun        bool
	Journal       *journal.Journal
	ActionTimeout time.Duration // per action; default 30 minutes
	Observe       func(Event)
	// Output, when set, receives each line a step's commands print, while
	// they run. It may be called from several goroutines at once.
	Output func(actionID, stream, line string)
}

// Run executes the pending actions in order.
func Run(ctx context.Context, env *plugin.Env, actions []pluginapi.Action, opts Options) (*Result, error) {
	if opts.ActionTimeout == 0 {
		opts.ActionTimeout = 30 * time.Minute
	}

	// A run with nothing to do reports an empty list, not null, so readers
	// can loop over it.
	res := &Result{Actions: []ActionResult{}}
	if opts.Journal != nil {
		res.Journal = opts.Journal.Path()
	}

	var pending []pluginapi.Action

	for _, a := range actions {
		if a.Status == pluginapi.StatusPending {
			pending = append(pending, a)
		}
	}

	for i, a := range pending {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		if opts.Observe != nil {
			opts.Observe(Event{Index: i, Total: len(pending), Action: a})
		}

		r := ActionResult{ActionID: a.ID, Description: a.Description}
		start := time.Now()

		switch {
		case opts.DryRun:
			r.Outcome = OutcomeDryRun
		case opts.Journal != nil && opts.Journal.Done(a.ID):
			r.Outcome = OutcomeSkipped
			res.Skipped++
		default:
			if opts.Journal != nil {
				if err := opts.Journal.Append(journal.Entry{ActionID: a.ID, Status: journal.Started, Description: a.Description}); err != nil {
					return res, fmt.Errorf("write journal: %w", err)
				}
			}

			actx, cancel := context.WithTimeout(ctx, opts.ActionTimeout)
			if opts.Output != nil {
				id := a.ID
				actx = runner.WithOutput(actx, func(stream, line string) { opts.Output(id, stream, line) })
			}

			backup, err := do(actx, env, a)

			cancel()

			r.Backup = backup
			entry := journal.Entry{ActionID: a.ID, Status: journal.Done, Description: a.Description, Backup: backup}

			if err != nil {
				r.Outcome, r.Error = OutcomeFailed, err.Error()
				entry.Status, entry.Error = journal.Failed, err.Error()
				res.Failed++
			} else {
				r.Outcome = OutcomeDone
				res.Done++
			}

			if opts.Journal != nil {
				if err := opts.Journal.Append(entry); err != nil {
					return res, fmt.Errorf("write journal: %w", err)
				}
			}
		}

		r.Duration = time.Since(start)

		res.Actions = append(res.Actions, r)
		if opts.Observe != nil {
			opts.Observe(Event{Index: i, Total: len(pending), Action: a, Result: &r})
		}
	}

	if f, ok := env.Platform.(platform.Finisher); ok && !opts.DryRun && res.Done > 0 {
		if err := f.FinishApply(); err != nil && env.Log != nil {
			env.Log.Warn("finish apply", "err", err)
		}
	}

	return res, nil
}

// do performs one action and returns the path of any backup it made.
func do(ctx context.Context, env *plugin.Env, a pluginapi.Action) (string, error) {
	for _, req := range a.Requires {
		if !env.Has(req) {
			return "", fmt.Errorf("%s is not on PATH; install it and run molt apply again", req)
		}
	}

	switch a.Type {
	case pluginapi.ActionExec:
		if len(a.Command) == 0 {
			return "", errors.New("empty command")
		}

		cmd, fallback := a.Command, a.Fallback
		if a.Elevated && !env.Platform.IsElevated() {
			cmd = env.Platform.ElevateCommand(cmd)
			if len(fallback) > 0 {
				fallback = env.Platform.ElevateCommand(fallback)
			}
		}

		_, err := env.Runner.Run(ctx, cmd[0], cmd[1:]...)
		if err != nil && len(fallback) > 0 && ctx.Err() == nil {
			// The exact version may no longer be offered; take the latest.
			_, err = env.Runner.Run(ctx, fallback[0], fallback[1:]...)
		}

		if err != nil {
			return "", err
		}
		// A tool installed by this action may be needed by the next one.
		_ = env.Platform.RefreshPath()

		return "", nil
	case pluginapi.ActionCopy:
		if env.BundleDir == "" {
			return "", errors.New("no bundle directory")
		}

		if !filepath.IsLocal(filepath.FromSlash(a.Source)) {
			return "", fmt.Errorf("source %q escapes the bundle", a.Source)
		}

		src := env.BundlePath(a.Source)

		return fsutil.CopyFile(src, fsutil.ExpandHome(a.Target, env.Home()), env.Time())
	case pluginapi.ActionEnv:
		return "", env.Platform.SetUserEnv(envVar(a))
	case pluginapi.ActionPath:
		if err := env.Platform.AddUserPath(a.Value); err != nil {
			return "", err
		}

		return "", env.Platform.RefreshPath()
	case pluginapi.ActionManual:
		return "", errors.New("manual actions cannot run")
	}

	return "", fmt.Errorf("unknown action type %q", a.Type)
}

func envVar(a pluginapi.Action) platform.EnvVar {
	return platform.EnvVar{Name: a.Name, Value: a.Value, Expand: a.Expand}
}
