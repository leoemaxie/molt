/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/planfile"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type applyData struct {
	Bundle string           `json:"bundle"`
	PlanID string           `json:"plan_id,omitempty"` // when a saved plan was applied
	DryRun bool             `json:"dry_run"`
	Result *executor.Result `json:"result"`
}

func applyCommand() command {
	return command{
		name:    "apply",
		summary: "Carry out the plan on this machine. Shows the plan and asks first; -yes skips the question.\nCompleted steps are journaled, so running apply again resumes after a failure.",
		usage:   "apply [-bundle DIR] [-only PLUGINS] [-yes] [-dry-run] [-exact] [PLAN_ID]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", defaultBundle, "bundle directory or molt.toml path")
			only := fs.String("only", "", "comma separated plugins to apply (default: all)")
			yes := fs.Bool("yes", false, "approve the plan without asking (required with -json or without a terminal)")
			dryRun := fs.Bool("dry-run", false, "go through the plan without changing anything")
			exact := fs.Bool("exact", false, "install the versions recorded in the bundle, falling back to the latest where one is gone")

			return func(ctx context.Context, a *app, args []string) error {
				args, err := parseInterleaved(fs, args)
				if err != nil {
					return usageError{err.Error()}
				}

				if len(args) > 1 {
					return usagef("apply takes at most one argument, a plan ID")
				}

				planID := ""
				if len(args) == 1 {
					planID = args[0]
					if *only != "" || *exact {
						return usagef("a saved plan fixes -only and -exact; run \"molt plan -save\" with them instead")
					}
				}

				var saved *planfile.File

				if planID != "" {
					dir, _ := resolveBundle(*bundle)

					var err error
					if saved, err = planfile.Load(dir, planID); err != nil {
						var pe *planfile.Error
						if errors.As(err, &pe) {
							return codedError{code: "error", reason: pe.Reason, next: savePlanCommand(*bundle), msg: pe.Msg}
						}

						return err
					}

					*only, *exact = strings.Join(saved.Only, ","), saved.Exact
				}

				eng, plan, data, dir, err := a.loadPlan(ctx, *bundle, *only, *exact)
				if err != nil {
					return err
				}

				if saved != nil {
					if drift := saved.Drift(data, eng.Env.Platform.OS(), plan.Actions); len(drift) > 0 {
						return codedError{
							code: "plan_drifted", reason: "plan_drifted", next: savePlanCommand(*bundle),
							msg: fmt.Sprintf("%s no longer matches this machine:\n  - %s\nNothing was changed. Run \"molt plan -save\" to review the current plan.",
								planID, strings.Join(drift, "\n  - ")),
						}
					}
				}

				pending := plan.Counts()[pluginapi.StatusPending]
				if !a.g.json {
					a.printPlan(plan)
					fmt.Fprintln(a.stdout)
				}

				if pending == 0 {
					a.announceApply(dir, planID, *dryRun, plan.Actions)

					if a.g.json {
						a.emitJSON("molt.apply.v1", applyData{Bundle: dir, PlanID: planID, DryRun: *dryRun, Result: &executor.Result{}}, plan.Warnings)
					} else {
						fmt.Fprintln(a.stdout, a.style.Green("Nothing to do."))
					}

					return nil
				}

				if !*yes && !*dryRun {
					if a.g.json || !a.tty {
						next := ""
						if planID == "" {
							next = savePlanCommand(*bundle)
						}

						return codedError{
							code: "usage", reason: "approval_required", next: next, exit: ExitUsage,
							msg: "apply needs -yes when not run in an interactive terminal",
						}
					}

					if !a.confirm(fmt.Sprintf("Run %d steps?", pending)) {
						fmt.Fprintln(a.stdout, "Nothing changed.")

						return nil
					}
				}

				if needsAdmin(plan.Actions) && !eng.Env.Platform.IsElevated() && !a.g.json && !*dryRun {
					a.prepareAdmin(eng.Env.Platform.OS())
				}

				a.announceApply(dir, planID, *dryRun, plan.Actions)

				opts := engine.ApplyOptions{DryRun: *dryRun, JournalKey: engine.JournalKeyFor(data)}

				switch {
				case a.stream != nil:
					eng.Observe, opts.Output = a.applyEvents, a.stepOutput
				case !a.g.json:
					eng.Observe = a.applyProgress
				}

				res, err := eng.Apply(ctx, plan, opts)
				if err != nil {
					return err
				}

				if a.g.json {
					a.emitJSON("molt.apply.v1", applyData{Bundle: dir, PlanID: planID, DryRun: *dryRun, Result: res}, plan.Warnings)
				} else {
					a.printApplySummary(res, plan.Counts()[pluginapi.StatusManual], *dryRun)
				}

				if res.Failed > 0 {
					return exitError{ExitPartial}
				}

				return nil
			}
		},
	}
}

// savePlanCommand is the command that makes a fresh saved plan for bundle,
// ready to print as a next step.
func savePlanCommand(bundle string) string {
	cmd := "molt plan -save"
	if bundle == defaultBundle {
		return cmd
	}

	if strings.ContainsAny(bundle, " \t") {
		bundle = `"` + bundle + `"`
	}

	return cmd + " -bundle " + bundle
}

func needsAdmin(actions []pluginapi.Action) bool {
	for _, a := range actions {
		if a.Elevated && a.Status == pluginapi.StatusPending {
			return true
		}
	}

	return false
}

func (a *app) confirm(question string) bool {
	fmt.Fprintf(a.stdout, "%s [y/N] ", question)

	line, _ := bufio.NewReader(a.stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}

	return false
}

func (a *app) applyProgress(ev engine.Event) {
	if ev.Action == nil {
		return
	}

	prefix := a.style.Dim(fmt.Sprintf("[%d/%d]", ev.Index+1, ev.Total))
	if ev.Kind == engine.ActionStarted {
		fmt.Fprintf(a.stdout, "%s %s ... ", prefix, ev.Action.Description)

		return
	}

	r := ev.Result
	switch r.Outcome {
	case executor.OutcomeDone:
		fmt.Fprintf(a.stdout, "%s %s\n", a.style.Green("done"), a.style.Dim(r.Duration.Round(100*time.Millisecond).String()))

		if r.Backup != "" {
			fmt.Fprintf(a.stdout, "      %s\n", a.style.Dim("previous file kept at "+r.Backup))
		}
	case executor.OutcomeSkipped:
		fmt.Fprintln(a.stdout, a.style.Dim("done in an earlier run"))
	case executor.OutcomeDryRun:
		fmt.Fprintln(a.stdout, a.style.Dim("dry run"))
	case executor.OutcomeFailed:
		fmt.Fprintf(a.stdout, "%s\n      %s\n", a.style.Red("failed"), strings.ReplaceAll(strings.TrimSpace(r.Error), "\n", "\n      "))
	}
}

func (a *app) printApplySummary(res *executor.Result, manual int, dryRun bool) {
	fmt.Fprintln(a.stdout)

	if dryRun {
		fmt.Fprintf(a.stdout, "Dry run: %d steps would run. Nothing changed.\n", len(res.Actions))

		return
	}

	fmt.Fprintf(a.stdout, "%s %d done, %d failed, %d already done earlier.\n", a.style.Bold("Apply:"), res.Done, res.Failed, res.Skipped)

	if res.Failed > 0 {
		fmt.Fprintf(a.stdout, "Fix the failures above and run %s again; finished steps are skipped.\n", a.style.Cyan("molt apply"))
	}

	if manual > 0 {
		fmt.Fprintf(a.stdout, "%d steps need you; see \"Needs you\" above.\n", manual)
	}

	if res.Journal != "" {
		fmt.Fprintln(a.stdout, a.style.Dim("Journal: "+res.Journal))
	}
}

// prepareAdmin gets ready for steps that need administrator rights. On
// Windows each installer shows its own prompt. On Unix, sudo asks for the
// password once now, while the terminal is free, so later steps run
// without stopping in the middle of a progress line.
func (a *app) prepareAdmin(goos string) {
	note := func(msg string) { _, _ = fmt.Fprintln(a.stderr, a.style.Yellow("note:")+" "+msg) }

	if goos == "windows" {
		note("some steps need administrator rights; expect a Windows prompt for each, or rerun from an elevated terminal.")

		return
	}

	if _, err := exec.LookPath("sudo"); err != nil || !a.tty {
		note("some steps need administrator rights; they will fail unless you run molt apply as root or with sudo.")

		return
	}

	note("some steps install system packages with sudo. Enter your password once:")

	cmd := exec.Command("sudo", "-v")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, a.stderr, a.stderr

	if err := cmd.Run(); err != nil {
		note("sudo did not accept; steps that need it will fail and can be resumed later.")
	}
}
