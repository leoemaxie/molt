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
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/planfile"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type planData struct {
	Bundle   string                         `json:"bundle"`
	Counts   map[pluginapi.ActionStatus]int `json:"counts"`
	Actions  []pluginapi.Action             `json:"actions"`
	PlanID   string                         `json:"plan_id,omitempty"`   // with -save
	PlanFile string                         `json:"plan_file,omitempty"` // with -save
}

// noBundle is the error for a bundle that is not where it was looked for.
func noBundle(path string) error {
	return codedError{
		code: "error", reason: "no_bundle",
		msg: fmt.Sprintf("no bundle at %s; run \"molt scan\" on the old machine and copy the %s folder here", path, defaultBundle),
	}
}

// loadPlan reads a bundle and plans it on this machine.
func (a *app) loadPlan(ctx context.Context, bundle, only string, exact bool) (*engine.Engine, *planner.Plan, []byte, string, error) {
	dir, path := resolveBundle(bundle)

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil, "", noBundle(path)
	}

	if err != nil {
		return nil, nil, nil, "", err
	}

	m, err := manifest.Parse(data)
	if err != nil {
		return nil, nil, nil, "", fmt.Errorf("%s: %w", path, err)
	}

	eng, err := a.engine(ctx, dir)
	if err != nil {
		return nil, nil, nil, "", err
	}

	eng.Env.ExactVersions = exact
	plan, err := eng.Plan(ctx, m, planner.Options{Only: splitList(only)})

	return eng, plan, data, dir, err
}

func planCommand() command {
	return command{
		name:    "plan",
		summary: "Show what apply would do on this machine. Changes nothing.",
		usage:   "plan [-bundle DIR] [-only PLUGINS] [-exact] [-save]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", defaultBundle, "bundle directory or molt.toml path")
			only := fs.String("only", "", "comma separated plugins to plan (default: all)")
			exact := fs.Bool("exact", false, "install the versions recorded in the bundle, falling back to the latest where one is gone")
			save := fs.Bool("save", false, "save the plan in the bundle under an ID, so \"molt apply ID\" carries out exactly this plan")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("plan takes no arguments")
				}

				eng, plan, data, dir, err := a.loadPlan(ctx, *bundle, *only, *exact)
				if err != nil {
					return err
				}

				out := planData{Bundle: dir, Counts: plan.Counts(), Actions: plan.Actions}

				if *save {
					f := planfile.New(data, eng.Env.Platform.OS(), splitList(*only), *exact, plan.Actions, plan.Warnings, time.Now())

					path, err := planfile.Save(dir, f)
					if err != nil {
						return fmt.Errorf("save plan: %w", err)
					}

					out.PlanID, out.PlanFile = f.ID, path
				}

				if a.g.json {
					a.emitJSON("molt.plan.v1", out, plan.Warnings)

					return nil
				}

				a.printPlan(plan)

				if n := plan.Counts()[pluginapi.StatusPending]; n > 0 {
					run := "molt apply"
					if out.PlanID != "" {
						run += " " + out.PlanID
					}

					fmt.Fprintf(a.stdout, "\nRun %s to carry out the %d pending steps.\n", a.style.Cyan(run), n)
				}

				if out.PlanFile != "" {
					fmt.Fprintln(a.stdout, a.style.Dim("Plan saved: "+out.PlanFile))
				}

				return nil
			}
		},
	}
}

func (a *app) printPlan(plan *planner.Plan) {
	s := a.style
	for _, w := range plan.Warnings {
		fmt.Fprintf(a.stderr, "%s %s\n", s.Yellow("warning:"), w)
	}

	groups := []struct {
		status pluginapi.ActionStatus
		title  string
	}{
		{pluginapi.StatusPending, "Will run"},
		{pluginapi.StatusManual, "Needs you"},
		{pluginapi.StatusSatisfied, "Already here"},
	}
	for _, g := range groups {
		var list []pluginapi.Action

		for _, act := range plan.Actions {
			if act.Status == g.status {
				list = append(list, act)
			}
		}

		if len(list) == 0 {
			continue
		}

		fmt.Fprintf(a.stdout, "\n%s (%d)\n", s.Bold(g.title), len(list))

		if g.status == pluginapi.StatusSatisfied && !a.g.verbose {
			fmt.Fprintln(a.stdout, s.Dim("  Use -verbose to list them."))

			continue
		}

		for i, act := range list {
			line := fmt.Sprintf("  %3d. %s %s", i+1, s.Dim("["+act.Plugin+"]"), act.Description)
			if act.Elevated {
				line += s.Yellow(" (admin)")
			}

			fmt.Fprintln(a.stdout, line)

			if act.Reason != "" && g.status != pluginapi.StatusPending {
				fmt.Fprintf(a.stdout, "        %s\n", s.Dim(act.Reason))
			}

			if a.g.verbose && len(act.Command) > 0 {
				fmt.Fprintf(a.stdout, "        %s\n", s.Dim("$ "+strings.Join(act.Command, " ")))
			}
		}
	}
}
