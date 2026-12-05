/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package executor_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/journal"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func TestRunJournalsAndResumes(t *testing.T) {
	env, pf, rn := plugintest.Env(t, "windows")
	rn.Set("tool ok", "")
	rn.Errors["tool bad"] = &runner.ExitError{Command: []string{"tool", "bad"}, Code: 1}

	plugintest.Write(t, env.BundleDir, "files/shell/profile", "new contents")
	plugintest.Write(t, env.Home(), ".profile", "old contents")

	actions := []pluginapi.Action{
		{ID: "a1", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "ok", Command: []string{"tool", "ok"}},
		{ID: "a2", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "bad", Command: []string{"tool", "bad"}},
		{ID: "a3", Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "copy", Source: "files/shell/profile", Target: "~/.profile"},
		{ID: "a4", Type: pluginapi.ActionEnv, Status: pluginapi.StatusPending, Description: "env", Name: "GOPATH", Value: `%USERPROFILE%\go`, Expand: true},
		{ID: "a5", Type: pluginapi.ActionPath, Status: pluginapi.StatusPending, Description: "path", Value: `C:\tools`},
		{ID: "a6", Type: pluginapi.ActionExec, Status: pluginapi.StatusSatisfied, Description: "skip me", Command: []string{"never"}},
		{ID: "a7", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "needs", Command: []string{"cargo", "x"}, Requires: []string{"cargo"}},
	}
	jpath := filepath.Join(t.TempDir(), "journal.jsonl")

	j, err := journal.Open(jpath)
	if err != nil {
		t.Fatal(err)
	}

	res, err := executor.Run(context.Background(), env, actions, executor.Options{Journal: j})
	if err != nil {
		t.Fatal(err)
	}

	if res.Done != 4 || res.Failed != 2 || res.Skipped != 0 {
		t.Fatalf("first run: %+v", res)
	}

	if data, _ := os.ReadFile(filepath.Join(env.Home(), ".profile")); string(data) != "new contents" {
		t.Errorf("copy: %q", data)
	}

	if b := res.Actions[2].Backup; b == "" || !strings.Contains(b, ".molt-backup-") {
		t.Errorf("expected a backup, got %q", b)
	}

	if len(pf.Env) != 1 || !pf.Env[0].Expand || len(pf.Path) != 1 {
		t.Errorf("platform: env %+v path %+v", pf.Env, pf.Path)
	}

	if rn.Called("never") {
		t.Error("satisfied actions must not run")
	}

	// Second run with a fresh journal handle: done actions are skipped.
	j2, _ := journal.Open(jpath)

	res2, err := executor.Run(context.Background(), env, actions, executor.Options{Journal: j2})
	if err != nil {
		t.Fatal(err)
	}

	if res2.Skipped != 4 || res2.Failed != 2 || res2.Done != 0 {
		t.Fatalf("second run: %+v", res2)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	env, _, rn := plugintest.Env(t, "linux")
	actions := []pluginapi.Action{{ID: "a", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "x", Command: []string{"rm", "-rf", "/"}}}

	res, err := executor.Run(context.Background(), env, actions, executor.Options{DryRun: true})
	if err != nil || res.Actions[0].Outcome != executor.OutcomeDryRun || len(rn.Calls) != 0 {
		t.Fatalf("dry run ran something: %+v %v", res, rn.Calls)
	}
}

func TestCopyRefusesEscape(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	actions := []pluginapi.Action{{ID: "a", Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "x", Source: "../../etc/passwd", Target: "~/x"}}

	res, _ := executor.Run(context.Background(), env, actions, executor.Options{})
	if res.Failed != 1 || !strings.Contains(res.Actions[0].Error, "escapes") {
		t.Fatalf("got %+v", res.Actions[0])
	}
}

func TestFallbackWhenExactVersionIsGone(t *testing.T) {
	env, _, rn := plugintest.Env(t, "windows")
	rn.Errors["tool install x@1.0"] = &runner.ExitError{Command: []string{"tool"}, Code: 1}
	rn.Set("tool install x", "")

	acts := []pluginapi.Action{{ID: "a1", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "x",
		Command: []string{"tool", "install", "x@1.0"}, Fallback: []string{"tool", "install", "x"}}}

	res, err := executor.Run(context.Background(), env, acts, executor.Options{})
	if err != nil || res.Done != 1 || res.Failed != 0 {
		t.Fatalf("%+v %v", res, err)
	}

	if !rn.Called("tool install x") {
		t.Error("fallback did not run")
	}
}

func TestElevatedActionsRunThroughThePlatform(t *testing.T) {
	env, pf, rn := plugintest.Env(t, "linux")
	pf.Sudo = "sudo"

	rn.Set("sudo apt-get install -y jq", "")
	rn.Paths["apt-get"] = "/usr/bin/apt-get"

	actions := []pluginapi.Action{
		{ID: "a", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "jq", Command: []string{"apt-get", "install", "-y", "jq"}, Requires: []string{"apt-get"}, Elevated: true},
	}

	res, err := executor.Run(context.Background(), env, actions, executor.Options{})
	if err != nil || res.Done != 1 {
		t.Fatalf("%+v %v", res, err)
	}

	if !rn.Called("sudo apt-get install -y jq") {
		t.Errorf("calls = %v", rn.Calls)
	}

	if pf.Finished != 1 {
		t.Errorf("FinishApply called %d times", pf.Finished)
	}
}
