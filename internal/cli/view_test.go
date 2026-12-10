/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/internal/term"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func plainApp() (*app, *bytes.Buffer) {
	var out bytes.Buffer

	return &app{stdout: &out, stderr: &out, sym: term.GlyphsFor(false)}, &out
}

func step(plugin, desc string, status pluginapi.ActionStatus, admin bool) pluginapi.Action {
	return pluginapi.Action{Plugin: plugin, Description: desc, Status: status, Elevated: admin, Type: pluginapi.ActionExec}
}

func TestPlanViewLeadsWithTheVerdictAndWhatNeedsYou(t *testing.T) {
	a, out := plainApp()

	manual := step("ssh", "Copy your SSH keys", pluginapi.StatusManual, false)
	manual.Reason = "keys are never moved, by design"

	a.printPlan(&planner.Plan{Actions: []pluginapi.Action{
		step("winget", "Install Git", pluginapi.StatusPending, false),
		step("winget", "Install Docker", pluginapi.StatusPending, true),
		manual,
		step("git", "Set git user", pluginapi.StatusSatisfied, false),
		step("git", "Set git editor", pluginapi.StatusSatisfied, false),
		step("git", "Set git pager", pluginapi.StatusSatisfied, false),
	}})

	got := out.String()
	if !strings.HasPrefix(got, "Plan   2 to run · 1 need you · 3 already here · 1 need admin\n") {
		t.Fatalf("verdict first:\n%s", got)
	}

	order := []string{"Needs you (1)", "  !  Copy your SSH keys", "     keys are never moved, by design", "Will run (2)", "   1. [winget] Install Git", "   2. [winget] Install Docker (admin)", "Already here (3)", "Use -verbose to list them."}
	pos := 0

	for _, want := range order {
		i := strings.Index(got[pos:], want)
		if i < 0 {
			t.Fatalf("missing or out of order %q in:\n%s", want, got)
		}

		pos += i + len(want)
	}
}

func TestPlanViewVerdictLeavesOutZeros(t *testing.T) {
	a, out := plainApp()
	a.printPlan(&planner.Plan{Actions: []pluginapi.Action{step("a", "x", pluginapi.StatusPending, false)}})

	if first, _, _ := strings.Cut(out.String(), "\n"); first != "Plan   1 to run" {
		t.Errorf("verdict = %q", first)
	}

	a, out = plainApp()
	a.printPlan(&planner.Plan{})

	if out.String() != "Plan   nothing to do\n" {
		t.Errorf("empty plan = %q", out.String())
	}
}

func TestPlanViewGroupsLongLists(t *testing.T) {
	var actions []pluginapi.Action

	for i := range 12 {
		actions = append(actions, step("winget", fmt.Sprintf("Install tool %d", i), pluginapi.StatusPending, i < 2))
	}

	for i := range 8 {
		actions = append(actions, step("vscode", fmt.Sprintf("Install extension %d", i), pluginapi.StatusPending, false))
	}

	actions = append(actions, step("git", "Set git user", pluginapi.StatusPending, false))

	a, out := plainApp()
	a.printPlan(&planner.Plan{Actions: actions})

	got := out.String()

	for _, want := range []string{"Will run (21)", "  winget   12 steps, 2 need admin", "  vscode    8 steps", "  git       1 step", "Use -verbose to list every step."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	if strings.Contains(got, "Install tool 0") || strings.Contains(got, "  1. ") {
		t.Errorf("a long list should be grouped, not listed:\n%s", got)
	}

	// Groups appear in the order plugins first run.
	if strings.Index(got, "winget") > strings.Index(got, "vscode") || strings.Index(got, "vscode") > strings.Index(got, "  git ") {
		t.Errorf("groups out of execution order:\n%s", got)
	}

	a, out = plainApp()
	a.g.verbose = true
	a.printPlan(&planner.Plan{Actions: actions})

	if !strings.Contains(out.String(), "  21. [git] Set git user") || !strings.Contains(out.String(), "   1. [winget] Install tool 0 (admin)") {
		t.Errorf("-verbose lists every step in execution order:\n%s", out.String())
	}
}

func TestPlanViewShowsCommandsWhenVerbose(t *testing.T) {
	a, out := plainApp()
	a.g.verbose = true

	act := step("winget", "Install Git", pluginapi.StatusPending, false)
	act.Command = []string{"winget", "install", "Git.Git"}
	a.printPlan(&planner.Plan{Actions: []pluginapi.Action{act}})

	if !strings.Contains(out.String(), "$ winget install Git.Git") {
		t.Errorf("%s", out.String())
	}
}

func TestApplyCardRepeatsFailuresAndManualSteps(t *testing.T) {
	a, out := plainApp()

	manual := step("ssh", "Copy your SSH keys", pluginapi.StatusManual, false)
	manual.Reason = "keys are never moved"

	a.printApplySummary(applyEnd{
		res: &executor.Result{
			Done: 2, Failed: 1, Skipped: 1, Journal: "/state/journal.jsonl",
			Actions: []executor.ActionResult{
				{Description: "Install Git", Outcome: executor.OutcomeDone},
				{Description: "Install Foo", Outcome: executor.OutcomeFailed, Error: "exit status 1: no such package\nsecond line"},
			},
		},
		plan:   &planner.Plan{Actions: []pluginapi.Action{manual}},
		took:   192 * time.Second,
		resume: "molt apply plan-7f3a91c2",
	})

	got := out.String()
	for _, want := range []string{
		"Apply   2 done · 1 failed · 1 done earlier · 3m 12s\n",
		"Failed (1)\n  x  Install Foo\n     exit status 1: no such package\n",
		"Needs you (1)\n  !  Copy your SSH keys\n     keys are never moved\n",
		"Next   molt apply plan-7f3a91c2     finished steps are skipped\n       Journal: /state/journal.jsonl\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	if strings.Contains(got, "second line") {
		t.Error("only the first line of an error belongs in the card")
	}
}

func TestApplyCardWhenAllWentWell(t *testing.T) {
	a, out := plainApp()
	a.printApplySummary(applyEnd{res: &executor.Result{Done: 5}, plan: &planner.Plan{}, took: 1500 * time.Millisecond})

	if got := out.String(); got != "\nApply   5 done · 1.5s\n" {
		t.Errorf("got %q", got)
	}
}

func TestApplyCardForADryRun(t *testing.T) {
	a, out := plainApp()
	a.printApplySummary(applyEnd{res: &executor.Result{Actions: make([]executor.ActionResult, 2)}, plan: &planner.Plan{}, dryRun: true})

	if got := out.String(); got != "\nDry run   2 steps would run · nothing changed\n" {
		t.Errorf("got %q", got)
	}
}

func TestResumeCommand(t *testing.T) {
	for _, tt := range []struct{ bundle, id, want string }{
		{defaultBundle, "", "molt apply"},
		{defaultBundle, "plan-1", "molt apply plan-1"},
		{"/mnt/usb/b", "plan-1", "molt apply -bundle /mnt/usb/b plan-1"},
		{"/my folder/b", "", `molt apply -bundle "/my folder/b"`},
	} {
		if got := resumeCommand(tt.bundle, tt.id); got != tt.want {
			t.Errorf("resumeCommand(%q, %q) = %q, want %q", tt.bundle, tt.id, got, tt.want)
		}
	}
}

// The human output of real runs: not a terminal, so the plain view.
func TestHumanOutputOfARealRun(t *testing.T) {
	bundle := planBundle(t)

	out, _, code := run(t, "plan", "-save", "-bundle", bundle)
	if code != ExitOK || !strings.HasPrefix(out, "Plan   1 to run\n") || !strings.Contains(out, "Run molt apply plan-") || !strings.Contains(out, "to carry out the 1 step.") {
		t.Fatalf("plan: %d\n%s", code, out)
	}

	out, _, code = run(t, "apply", "-yes", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("apply: %d\n%s", code, out)
	}

	if strings.Contains(out, "\x1b") {
		t.Errorf("not a terminal, but escape codes were printed: %q", out)
	}

	for _, want := range []string{"[1/1] ", "       done ", "Apply   1 done · "} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	// Running again: everything is here.
	out, _, code = run(t, "apply", "-yes", "-bundle", bundle)
	if code != ExitOK || !strings.Contains(out, "Plan   1 already here") || !strings.Contains(out, "Nothing to do.") {
		t.Errorf("second apply: %d\n%s", code, out)
	}
}
