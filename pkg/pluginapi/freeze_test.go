/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package pluginapi

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leoemaxie/molt/pkg/manifest"
)

var update = flag.Bool("update", false, "rewrite frozen copies in testdata")

// fullProtocol sets every field of every message, so a renamed, removed or
// retyped field shows up in the frozen copy.
func fullProtocol() map[string]any {
	used := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	found := true
	item := manifest.Item{
		ID: "config:p:x", Kind: manifest.KindConfig, Name: "x", Version: "1", Source: "s", Plugin: "p", Include: true,
		LastUsed: &used, Note: "n", Attrs: map[string]string{"k": "v"},
		Artifact: &manifest.Artifact{Path: "files/p/x", URL: "https://example.com/x", SHA256: "ab", Size: 1},
	}
	info := Info{
		Name: "p", Version: "1", API: APIVersion, Description: "d", Homepage: "https://example.com",
		Platforms: []string{"linux"}, Capabilities: []Capability{CapDetect, CapCollect, CapPlan, CapDoctor, CapShare}, Priority: 50,
	}
	action := Action{
		ID: "a", Plugin: "p", ItemID: "config:p:x", Type: ActionExec, Status: StatusPending, Description: "d", Reason: "r",
		Command: []string{"c"}, Fallback: []string{"f"}, Source: "files/p/x", Target: "~/x", Name: "N", Value: "V", Expand: true,
		Requires: []string{"r"}, Provides: []string{"p"}, Elevated: true,
	}
	finding := Finding{Rule: "r", Severity: SeverityWarning, Title: "t", Detail: "d", Fix: "f", Plugin: "p", ItemID: "i", Location: "l"}
	share := ShareSpec{Name: "cache", Description: "d", Path: "~/.cache/p"}
	m := manifest.New(manifest.Machine{OS: "linux"})

	return map[string]any{
		"api":          APIVersion,
		"methods":      []string{MethodDescribe, MethodDetect, MethodCollect, MethodPlan, MethodDoctor, MethodShares},
		"action_types": []ActionType{ActionExec, ActionCopy, ActionEnv, ActionPath, ActionManual},
		"statuses":     []ActionStatus{StatusPending, StatusSatisfied, StatusManual},
		"severities":   []Severity{SeverityInfo, SeverityWarning, SeverityError},
		"request": Request{
			API: APIVersion, Method: MethodPlan, Platform: Platform{OS: "linux", Arch: "arm64", Home: "/home/u"},
			Items: []manifest.Item{item}, Manifest: m,
		},
		"response": Response{
			API: APIVersion, Info: &info, Detected: &found, Items: []manifest.Item{item},
			Captures: []Capture{{ItemID: "config:p:x", Path: "~/x", Name: "x"}},
			Actions:  []Action{action}, Findings: []Finding{finding}, Shares: []ShareSpec{share}, Error: "e",
		},
	}
}

// TestProtocolIsFrozen keeps plugin API 1 stable for plugins already
// published. A new optional field is allowed: rerun with -update and note it
// in CHANGELOG.md. Removing, renaming or retyping anything needs API 2.
func TestProtocolIsFrozen(t *testing.T) {
	got, err := json.MarshalIndent(fullProtocol(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	got = append(got, '\n')

	frozen := filepath.Join("testdata", "protocol.v1.json")
	if *update {
		if err := os.WriteFile(frozen, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(frozen)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Fatalf("the plugin protocol changed. API %d is frozen: only add optional fields, then run go test ./pkg/pluginapi -update. Anything else needs a new API version.\n%s", APIVersion, got)
	}
}
