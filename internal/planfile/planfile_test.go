/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package planfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

var manifestData = []byte("schema = 1\n")

func exec(id, desc string, status pluginapi.ActionStatus, cmd ...string) pluginapi.Action {
	return pluginapi.Action{ID: id, Plugin: "git", Type: pluginapi.ActionExec, Status: status, Description: desc, Command: cmd}
}

func sample(now time.Time) *File {
	return New(manifestData, "linux", nil, false, []pluginapi.Action{
		exec("a1", "Install git", pluginapi.StatusPending, "apt", "install", "git"),
		exec("a2", "Install curl", pluginapi.StatusSatisfied),
	}, nil, now)
}

func TestIDIsStableAndIgnoresTime(t *testing.T) {
	a := sample(time.Unix(1000, 0))
	b := sample(time.Unix(9999, 0))

	if !ValidID(a.ID) {
		t.Fatalf("bad ID %q", a.ID)
	}

	if a.ID != b.ID {
		t.Fatalf("same plan, different IDs: %s %s", a.ID, b.ID)
	}
}

func TestIDChangesWithContent(t *testing.T) {
	base := sample(time.Now()).ID

	cases := map[string]*File{
		"manifest": New([]byte("schema = 1\n# edited\n"), "linux", nil, false, sample(time.Now()).Actions, nil, time.Now()),
		"os":       New(manifestData, "darwin", nil, false, sample(time.Now()).Actions, nil, time.Now()),
		"only":     New(manifestData, "linux", []string{"git"}, false, sample(time.Now()).Actions, nil, time.Now()),
		"exact":    New(manifestData, "linux", nil, true, sample(time.Now()).Actions, nil, time.Now()),
		"action":   New(manifestData, "linux", nil, false, []pluginapi.Action{exec("zz", "Other", pluginapi.StatusPending, "x")}, nil, time.Now()),
	}
	for name, f := range cases {
		if f.ID == base {
			t.Errorf("%s change did not change the ID", name)
		}
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	f := sample(time.Now())

	path, err := Save(dir, f)
	if err != nil {
		t.Fatal(err)
	}

	if path != filepath.Join(dir, "plans", f.ID+".json") {
		t.Fatalf("path %s", path)
	}

	got, err := Load(dir, f.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != f.ID || len(got.Actions) != 2 || got.Manifest != f.Manifest {
		t.Fatalf("round trip lost data: %+v", got)
	}

	// No temporary files are left behind.
	entries, _ := os.ReadDir(filepath.Join(dir, "plans"))
	if len(entries) != 1 {
		t.Fatalf("expected one file, got %d", len(entries))
	}
}

func TestLoadRefusals(t *testing.T) {
	dir := t.TempDir()
	f := sample(time.Now())

	path, err := Save(dir, f)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Load(dir, "plan-00000000"); err == nil || !strings.Contains(err.Error(), "no saved plan") {
		t.Errorf("missing plan: %v", err)
	}

	for _, bad := range []string{"../plan-7f3a91c2", "plan-xyz", "", "plan-7f3a91c2/../x", `..\plan-7f3a91c2`} {
		if _, err := Load(dir, bad); err == nil || !strings.Contains(err.Error(), "not a plan ID") {
			t.Errorf("Load(%q) = %v, want an invalid ID error", bad, err)
		}
	}

	// A hand edit of what was approved is caught: here a pending step is
	// marked satisfied, which would hide it from review.
	data, _ := os.ReadFile(path)

	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"status": "pending"`, `"status": "satisfied"`, 1)), 0o600); err != nil { //nolint:gosec // G703: temporary test file
		t.Fatal(err)
	}

	if _, err := Load(dir, f.ID); err == nil || !strings.Contains(err.Error(), "changed after it was saved") {
		t.Errorf("edited plan loaded: %v", err)
	}
}

func TestDrift(t *testing.T) {
	f := sample(time.Now())

	same := []pluginapi.Action{
		exec("a1", "Install git", pluginapi.StatusPending, "apt", "install", "git"),
		exec("a2", "Install curl", pluginapi.StatusSatisfied),
	}

	tests := []struct {
		name     string
		manifest []byte
		os       string
		current  []pluginapi.Action
		want     string // substring of the one expected reason; empty means no drift
	}{
		{"unchanged", manifestData, "linux", same, ""},
		{"resume: step finished", manifestData, "linux", []pluginapi.Action{
			exec("a1", "Install git", pluginapi.StatusSatisfied),
			exec("a2", "Install curl", pluginapi.StatusSatisfied),
		}, ""},
		{"step gone", manifestData, "linux", same[:1], ""},
		{"manifest edited", []byte("schema = 1\n# x\n"), "linux", same, "molt.toml changed"},
		{"other os", manifestData, "darwin", same, "made for linux"},
		{"new pending step", manifestData, "linux", append([]pluginapi.Action{exec("a3", "Install ripgrep", pluginapi.StatusPending, "apt", "install", "ripgrep")}, same...), "new step: Install ripgrep"},
		{"satisfied step now pending", manifestData, "linux", []pluginapi.Action{
			same[0],
			exec("a2", "Install curl", pluginapi.StatusPending, "apt", "install", "curl"),
		}, "not pending when approved"},
		{"command changed", manifestData, "linux", []pluginapi.Action{
			exec("a1", "Install git", pluginapi.StatusPending, "apt", "install", "git", "--allow-unauthenticated"),
			same[1],
		}, "step changed"},
		{"now elevated", manifestData, "linux", []pluginapi.Action{
			{ID: "a1", Plugin: "git", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "Install git", Command: []string{"apt", "install", "git"}, Elevated: true},
			same[1],
		}, "step changed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := f.Drift(tt.manifest, tt.os, tt.current)

			switch {
			case tt.want == "" && len(got) > 0:
				t.Errorf("unexpected drift: %v", got)
			case tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)):
				t.Errorf("drift = %v, want one reason containing %q", got, tt.want)
			}
		})
	}
}
