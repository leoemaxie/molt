/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// listFullBelow is how many steps `plan` lists one by one before it groups
// them by plugin.
const listFullBelow = 15

// verdictParts joins the parts of a one line summary, leaving out zeros.
func (a *app) verdict(parts ...string) string {
	var out []string

	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}

	return strings.Join(out, a.style.Dim(" · "))
}

func count(n int, format string, paint func(string) string) string {
	if n == 0 {
		return ""
	}

	return paint(fmt.Sprintf(format, n))
}

// printPlan shows a plan: the verdict, what needs the person, what will run.
// docs/HUMAN_VIEW.md.
func (a *app) printPlan(plan *planner.Plan) {
	s := a.style

	for _, w := range plan.Warnings {
		fmt.Fprintf(a.stderr, "%s %s\n", s.Yellow("warning:"), w)
	}

	var pending, manual, satisfied []pluginapi.Action

	admin := 0

	for _, act := range plan.Actions {
		switch act.Status {
		case pluginapi.StatusPending:
			pending = append(pending, act)

			if act.Elevated {
				admin++
			}
		case pluginapi.StatusManual:
			manual = append(manual, act)
		case pluginapi.StatusSatisfied:
			satisfied = append(satisfied, act)
		}
	}

	verdict := a.verdict(
		count(len(pending), "%d to run", s.Cyan),
		count(len(manual), "%d need you", s.Yellow),
		count(len(satisfied), "%d already here", s.Dim),
		count(admin, "%d need admin", s.Yellow),
	)
	if verdict == "" {
		verdict = s.Dim("nothing to do")
	}

	fmt.Fprintf(a.stdout, "%s   %s\n", s.Bold("Plan"), verdict)

	if len(manual) > 0 {
		a.printManual(manual)
	}

	if len(pending) > 0 {
		fmt.Fprintf(a.stdout, "\n%s\n", s.Bold(fmt.Sprintf("Will run (%d)", len(pending))))

		if len(pending) <= listFullBelow || a.g.verbose {
			a.printSteps(pending, a.g.verbose)
		} else {
			a.printGroups(pending)
		}
	}

	if len(satisfied) > 0 {
		fmt.Fprintf(a.stdout, "\n%s\n", s.Bold(fmt.Sprintf("Already here (%d)", len(satisfied))))

		if a.g.verbose {
			a.printSteps(satisfied, false)
		} else {
			fmt.Fprintln(a.stdout, s.Dim("  Use -verbose to list them."))
		}
	}
}

// printManual lists the steps only the person can do, always in full.
func (a *app) printManual(manual []pluginapi.Action) {
	fmt.Fprintf(a.stdout, "\n%s\n", a.style.Bold(fmt.Sprintf("Needs you (%d)", len(manual))))

	for _, act := range manual {
		fmt.Fprintf(a.stdout, "  %s  %s\n", a.style.Yellow(a.sym.Manual), act.Description)

		if act.Reason != "" {
			fmt.Fprintf(a.stdout, "     %s\n", a.style.Dim(act.Reason))
		}
	}
}

// printSteps lists steps in execution order, numbered from 1.
func (a *app) printSteps(list []pluginapi.Action, commands bool) {
	s := a.style

	for i, act := range list {
		line := fmt.Sprintf("  %3d. %s %s", i+1, s.Dim("["+act.Plugin+"]"), act.Description)
		if act.Elevated {
			line += s.Yellow(" (admin)")
		}

		fmt.Fprintln(a.stdout, line)

		if act.Reason != "" && act.Status != pluginapi.StatusPending {
			fmt.Fprintf(a.stdout, "        %s\n", s.Dim(act.Reason))
		}

		if commands && len(act.Command) > 0 {
			fmt.Fprintf(a.stdout, "        %s\n", s.Dim("$ "+strings.Join(act.Command, " ")))
		}
	}
}

// printGroups summarizes a long list by plugin, in the order plugins first
// appear, with how many of their steps need administrator rights.
func (a *app) printGroups(list []pluginapi.Action) {
	type group struct {
		name         string
		steps, admin int
	}

	var (
		groups []*group
		byName = map[string]*group{}
		wide   int
	)

	for _, act := range list {
		g := byName[act.Plugin]
		if g == nil {
			g = &group{name: act.Plugin}
			byName[act.Plugin], groups = g, append(groups, g)
			wide = max(wide, len(act.Plugin))
		}

		g.steps++

		if act.Elevated {
			g.admin++
		}
	}

	for _, g := range groups {
		line := fmt.Sprintf("  %-*s  %3d %s", wide, g.name, g.steps, plural(g.steps, "step", "steps"))
		if g.admin > 0 {
			line += a.style.Yellow(fmt.Sprintf(", %d need admin", g.admin))
		}

		fmt.Fprintln(a.stdout, line)
	}

	fmt.Fprintln(a.stdout, a.style.Dim("  Use -verbose to list every step."))
}

// applyEnd is what the closing card needs to know about a run.
type applyEnd struct {
	res    *executor.Result
	plan   *planner.Plan
	dryRun bool
	took   time.Duration
	resume string // the command that continues the run
}

// printApplySummary ends a run: the verdict, every failure again (it may
// have scrolled away), what still needs the person, and what to run next.
func (a *app) printApplySummary(e applyEnd) {
	s, res := a.style, e.res

	fmt.Fprintln(a.stdout)

	if e.dryRun {
		fmt.Fprintf(a.stdout, "%s   %s\n", s.Bold("Dry run"), a.verdict(
			fmt.Sprintf("%d %s would run", len(res.Actions), plural(len(res.Actions), "step", "steps")),
			s.Dim("nothing changed"),
		))

		return
	}

	head := s.Bold("Apply")
	if res.Failed > 0 {
		head = s.Red("Apply")
	} else if res.Done > 0 {
		head = s.Green("Apply")
	}

	fmt.Fprintf(a.stdout, "%s   %s\n", head, a.verdict(
		count(res.Done, "%d done", s.Green),
		count(res.Failed, "%d failed", s.Red),
		count(res.Skipped, "%d done earlier", s.Dim),
		s.Dim(fmtDuration(e.took)),
	))

	if res.Failed > 0 {
		fmt.Fprintf(a.stdout, "\n%s\n", s.Bold(fmt.Sprintf("Failed (%d)", res.Failed)))

		for _, r := range res.Actions {
			if r.Outcome != executor.OutcomeFailed {
				continue
			}

			fmt.Fprintf(a.stdout, "  %s  %s\n", s.Red(a.sym.Fail), r.Description)
			fmt.Fprintf(a.stdout, "     %s\n", s.Dim(firstLine(r.Error)))
		}
	}

	var manual []pluginapi.Action

	for _, act := range e.plan.Actions {
		if act.Status == pluginapi.StatusManual {
			manual = append(manual, act)
		}
	}

	if len(manual) > 0 {
		a.printManual(manual)
	}

	if res.Failed > 0 {
		fmt.Fprintf(a.stdout, "\n%s   %s     %s\n", s.Bold("Next"), s.Cyan(e.resume), s.Dim("finished steps are skipped"))

		if res.Journal != "" {
			fmt.Fprintf(a.stdout, "       %s\n", s.Dim("Journal: "+res.Journal))
		}
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return sanitize(line)
}

// resumeCommand is the command that continues an apply after a failure.
func resumeCommand(bundle, planID string) string {
	cmd := "molt apply"

	if bundle != defaultBundle {
		if strings.ContainsAny(bundle, " \t") {
			bundle = `"` + bundle + `"`
		}

		cmd += " -bundle " + bundle
	}

	if planID != "" {
		cmd += " " + planID
	}

	return cmd
}
