/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/manual"
	"github.com/leoemaxie/molt/internal/term"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// A bundle from a Windows machine with two steps only the person can do: an
// SSH key (which Molt can see arrive) and a package nothing here offers
// (which Molt cannot).
const manualBundleToml = `schema = 1

[machine]
os = "windows"
arch = "amd64"
hostname = "old-pc"
scanned_at = 2026-12-01T10:00:00Z

[[items]]
id = "secret:ssh:id_ed25519"
kind = "secret"
name = "id_ed25519"
plugin = "ssh"
include = true

[items.attrs]
location = "~/.ssh/id_ed25519"

[[items]]
id = "package:winget:Contoso.InHouseTool"
kind = "package"
name = "Contoso.InHouseTool"
plugin = "winget"
include = true
`

// manualBundle makes the bundle on a "new machine" with an empty home.
func manualBundle(t *testing.T) (bundle, home string) {
	t.Helper()

	home = isolate(t)
	bundle = filepath.Join(t.TempDir(), "b")

	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bundle, "molt.toml"), []byte(manualBundleToml), 0o600); err != nil {
		t.Fatal(err)
	}

	return bundle, home
}

type verifyOut struct {
	Data struct {
		Open     int      `json:"open"`
		Done     int      `json:"done"`
		Resolved []string `json:"resolved"`
		Steps    []struct {
			ID          string `json:"id"`
			Task        string `json:"task"`
			Why         string `json:"why"`
			State       string `json:"state"`
			Via         string `json:"via"`
			HowToVerify string `json:"how_to_verify"`
			MarkDone    string `json:"mark_done"`
		} `json:"steps"`
	} `json:"data"`
}

func verify(t *testing.T, bundle string) verifyOut {
	t.Helper()

	out, _, code := run(t, "verify", "-json", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("verify: %d\n%s", code, out)
	}

	var v verifyOut
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	return v
}

func TestVerifySeesAKeyArrive(t *testing.T) {
	bundle, home := manualBundle(t)

	v := verify(t, bundle)
	if v.Data.Open != 2 || len(v.Data.Steps) != 2 {
		t.Fatalf("two steps for the person at the start: %+v", v.Data)
	}

	var key string

	for _, s := range v.Data.Steps {
		if strings.Contains(s.Task, "id_ed25519") {
			key = s.ID

			if s.State != "open" || s.Why == "" || s.HowToVerify != "molt verify -bundle "+bundle || !strings.HasPrefix(s.MarkDone, "molt done -bundle "+bundle+" ") {
				t.Errorf("a step is a task with a reason and two commands: %+v", s)
			}
		}
	}

	if key == "" {
		t.Fatalf("the SSH key step is missing: %+v", v.Data.Steps)
	}

	// The person copies the key over.
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), []byte("not a real key"), 0o600); err != nil {
		t.Fatal(err)
	}

	v = verify(t, bundle)
	if v.Data.Open != 1 || v.Data.Done != 1 || len(v.Data.Resolved) != 1 || v.Data.Resolved[0] != key {
		t.Fatalf("Molt can see the key now: %+v", v.Data)
	}

	for _, s := range v.Data.Steps {
		if s.ID == key && (s.State != "done" || s.Via != "verified") {
			t.Errorf("the key step should be verified: %+v", s)
		}
	}

	// Verifying again finds nothing new.
	if v = verify(t, bundle); len(v.Data.Resolved) != 0 {
		t.Errorf("nothing newly resolved: %+v", v.Data.Resolved)
	}
}

func TestDoneAndUndoForAStepMoltCannotSee(t *testing.T) {
	bundle, _ := manualBundle(t)

	var tool string

	for _, s := range verify(t, bundle).Data.Steps {
		if strings.Contains(s.Task, "winget") {
			tool = s.ID
		}
	}

	if tool == "" {
		t.Fatal("the unknown package step is missing")
	}

	// Plan, before: it asks for both steps.
	out, _, _ := run(t, "plan", "-bundle", bundle)
	if !strings.Contains(out, "2 need you") {
		t.Fatalf("plan before:\n%s", out)
	}

	out, _, code := run(t, "done", "-json", "-bundle", bundle, tool[:6])
	if code != ExitOK || !strings.Contains(out, `"schema": "molt.done.v1"`) || !strings.Contains(out, `"open": 1`) || !strings.Contains(out, `"via": "acknowledged"`) {
		t.Fatalf("done: %d\n%s", code, out)
	}

	// Plan, after: the step is not asked for again, but nothing is hidden.
	out, _, _ = run(t, "plan", "-bundle", bundle)
	if !strings.Contains(out, "1 need you") || !strings.Contains(out, "1 manual step done by you") {
		t.Fatalf("plan after:\n%s", out)
	}

	// plan --json is untouched: it still reports every manual step.
	out, _, _ = run(t, "plan", "-json", "-bundle", bundle)
	if !strings.Contains(out, `"manual": 2`) {
		t.Errorf("plan --json counts must not change:\n%s", out)
	}

	// Molt cannot see this step, so verify keeps the person's word.
	if v := verify(t, bundle); v.Data.Open != 1 || v.Data.Done != 1 {
		t.Errorf("verify must keep an acknowledgement: %+v", v.Data)
	}

	out, _, code = run(t, "done", "-json", "-undo", "-bundle", bundle, tool[:6])
	if code != ExitOK || !strings.Contains(out, `"undone": true`) || !strings.Contains(out, `"open": 2`) {
		t.Fatalf("undo: %d\n%s", code, out)
	}
}

func TestDoneRefusals(t *testing.T) {
	bundle, _ := manualBundle(t)

	out, _, code := run(t, "done", "-json", "-bundle", bundle, "all")
	e := errorOf(t, out)

	if code != ExitError || e.Reason != "no_manual_steps" || e.Next != "molt verify -bundle "+bundle {
		t.Errorf("before verify: %d %+v", code, e)
	}

	verify(t, bundle)

	for arg, reason := range map[string]string{"zz": "unknown_step", "ffffffff": "unknown_step"} {
		out, _, code = run(t, "done", "-json", "-bundle", bundle, arg)
		if e := errorOf(t, out); code != ExitError || e.Reason != reason || !strings.HasPrefix(e.Next, "molt verify") {
			t.Errorf("done %s: %d %+v", arg, code, e)
		}
	}

	if _, _, code = run(t, "done", "-bundle", bundle); code != ExitUsage {
		t.Errorf("done with no step is a usage error, got %d", code)
	}

	if out, _, code = run(t, "done", "-json", "-bundle", filepath.Join(t.TempDir(), "none"), "all"); code != ExitError || errorOf(t, out).Reason != "no_bundle" {
		t.Errorf("no bundle: %d %s", code, out)
	}
}

func TestApplyHandsManualStepsToAnAgent(t *testing.T) {
	bundle, _ := manualBundle(t)

	out, _, code := run(t, "apply", "-json-stream", "-yes", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("apply: %d\n%s", code, out)
	}

	ls := lines(t, out)

	started := ls[0]["data"].(map[string]any)
	if ls[0]["type"] != "apply.started" || started["manual"] != 2.0 {
		t.Fatalf("apply.started: %v", ls[0])
	}

	var required []map[string]any

	for _, l := range ls {
		if l["type"] == "manual.required" {
			required = append(required, l["data"].(map[string]any))
		}
	}

	if len(required) != 2 {
		t.Fatalf("one manual.required per open step: %s", out)
	}

	for _, r := range required {
		if r["how_to_verify"] != "molt verify -bundle "+bundle || !strings.HasPrefix(r["mark_done"].(string), "molt done -bundle "+bundle+" "+r["action_id"].(string)) {
			t.Errorf("handoff commands: %v", r)
		}
	}

	last := ls[len(ls)-1]
	if last["schema"] != "molt.apply.v1" || len(last["data"].(map[string]any)["manual"].([]any)) != 2 {
		t.Errorf("the closing envelope repeats the steps: %v", last)
	}

	// apply wrote the list down, so done works without verify first.
	out, _, code = run(t, "done", "-json", "-bundle", bundle, "all")
	if code != ExitOK || !strings.Contains(out, `"open": 0`) {
		t.Fatalf("done all after apply: %d\n%s", code, out)
	}

	// A second apply no longer asks for steps the person did.
	out, _, _ = run(t, "apply", "-json-stream", "-yes", "-bundle", bundle)
	ls = lines(t, out)

	if started = ls[0]["data"].(map[string]any); started["manual"] != 0.0 || started["manual_done"] != 2.0 {
		t.Errorf("apply.started after done: %v", started)
	}

	for _, l := range ls {
		if l["type"] == "manual.required" {
			t.Errorf("a step the person did must not be asked for again: %v", l)
		}
	}
}

func TestApplyJSONListsManualSteps(t *testing.T) {
	bundle, _ := manualBundle(t)

	out, _, code := run(t, "apply", "-json", "-yes", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("apply: %d\n%s", code, out)
	}

	var env struct {
		Data struct {
			Manual []struct {
				Task        string `json:"task"`
				State       string `json:"state"`
				HowToVerify string `json:"how_to_verify"`
			} `json:"manual"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || len(env.Data.Manual) != 2 || env.Data.Manual[0].State != "open" || env.Data.Manual[0].HowToVerify == "" {
		t.Fatalf("manual in apply.v1: %v\n%s", err, out)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	bundle, _ := manualBundle(t)

	if _, _, code := run(t, "apply", "-json", "-dry-run", "-bundle", bundle); code != ExitOK {
		t.Fatal("dry run failed")
	}

	out, _, code := run(t, "done", "-json", "-bundle", bundle, "all")
	if code != ExitError || errorOf(t, out).Reason != "no_manual_steps" {
		t.Errorf("a dry run must not record manual steps: %d\n%s", code, out)
	}
}

func TestVerifyHumanOutput(t *testing.T) {
	bundle, _ := manualBundle(t)

	out, _, code := run(t, "verify", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("verify: %d\n%s", code, out)
	}

	for _, want := range []string{"Manual steps   2 open\n", "Open (2)\n", "when done: molt done -bundle " + bundle + " ", "molt verify checks again."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	out, _, _ = run(t, "done", "-bundle", bundle, "all")
	if !strings.Contains(out, "marked done:") || !strings.Contains(out, "Nothing left for you.") {
		t.Errorf("done:\n%s", out)
	}

	out, _, _ = run(t, "verify", "-bundle", bundle)
	if !strings.Contains(out, "Manual steps   2 done\n") || !strings.Contains(out, "Done (2)") || !strings.Contains(out, "acknowledged") {
		t.Errorf("verify after done:\n%s", out)
	}
}

// --- the first screen, which reads files only ---

func homeApp() (*app, *bytes.Buffer) {
	var out bytes.Buffer

	return &app{stdout: &out, stderr: &out, sym: term.GlyphsFor(false)}, &out
}

func writeBundle(t *testing.T, host string, scanned time.Time) (dir string, data []byte) {
	t.Helper()

	dir = filepath.Join(t.TempDir(), "molt-bundle")
	m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64", Hostname: host, ScannedAt: scanned})
	m.Items = []manifest.Item{{ID: "package:winget:Git.Git", Kind: manifest.KindPackage, Name: "Git.Git", Plugin: "winget", Include: true}}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := m.Save(filepath.Join(dir, "molt.toml")); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "molt.toml"))
	if err != nil {
		t.Fatal(err)
	}

	return dir, data
}

func TestHomeScreen(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	scanned := now.Add(-50 * time.Hour)

	t.Run("no bundle", func(t *testing.T) {
		a, out := homeApp()
		a.printHome(home{bundle: filepath.Join(t.TempDir(), "none"), stateDir: t.TempDir(), host: "x", now: now})

		for _, want := range []string{"none in this folder yet", "on the old computer: molt scan", "on the new computer: molt pull"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("a bundle from another computer", func(t *testing.T) {
		dir, _ := writeBundle(t, "old-pc", scanned)
		a, out := homeApp()
		a.printHome(home{bundle: dir, stateDir: t.TempDir(), host: "new-pc", now: now})

		for _, want := range []string{"scanned on old-pc (windows) 2 days ago", "1 items", "not applied here yet", "Next   molt plan -save -bundle " + dir} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("the computer it was scanned on", func(t *testing.T) {
		dir, _ := writeBundle(t, "Old-PC", scanned)
		a, out := homeApp()
		a.printHome(home{bundle: dir, stateDir: t.TempDir(), host: "old-pc", now: now})

		if !strings.Contains(out.String(), "the computer it was scanned on") || !strings.Contains(out.String(), "Next   molt doctor -bundle "+dir) {
			t.Errorf("%s", out)
		}
	})

	t.Run("started here", func(t *testing.T) {
		dir, data := writeBundle(t, "old-pc", scanned)
		state := t.TempDir()

		if err := os.WriteFile(filepath.Join(state, "journal-"+engine.JournalKeyFor(data)+".jsonl"), nil, 0o600); err != nil {
			t.Fatal(err)
		}

		a, out := homeApp()
		a.printHome(home{bundle: dir, stateDir: state, host: "new-pc", now: now})

		if !strings.Contains(out.String(), "started here\n") || !strings.Contains(out.String(), "Next   molt apply -bundle "+dir) {
			t.Errorf("%s", out)
		}

		// With steps still open, the next thing is to check them.
		led := &manual.Ledger{}
		led.Record([]pluginapi.Action{{ID: "aaaa1111aaaa", Status: pluginapi.StatusManual, Description: "x"}}, now)

		if err := led.Save(manual.Path(state, engine.JournalKeyFor(data))); err != nil {
			t.Fatal(err)
		}

		a, out = homeApp()
		a.printHome(home{bundle: dir, stateDir: state, host: "new-pc", now: now})

		if !strings.Contains(out.String(), "started here  ·  1 manual step open") || !strings.Contains(out.String(), "Next   molt verify -bundle "+dir) {
			t.Errorf("%s", out)
		}
	})

	t.Run("a bundle that cannot be read", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "molt.toml"), []byte("not toml ["), 0o600); err != nil {
			t.Fatal(err)
		}

		a, out := homeApp()
		a.printHome(home{bundle: dir, stateDir: t.TempDir(), host: "x", now: now})

		if !strings.Contains(out.String(), "cannot be read") || !strings.Contains(out.String(), "molt doctor") {
			t.Errorf("%s", out)
		}
	})
}

func TestBareMoltWithoutATerminalPrintsHelp(t *testing.T) {
	out, _, code := run(t)
	if code != ExitOK || !strings.Contains(out, "Usage:") || !strings.Contains(out, "verify") || !strings.Contains(out, "done") {
		t.Errorf("%d\n%s", code, out)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	for in, want := range map[time.Duration]string{
		10 * time.Second: "just now",
		time.Minute:      "1 minute ago",
		5 * time.Minute:  "5 minutes ago",
		3 * time.Hour:    "3 hours ago",
		23 * time.Hour:   "23 hours ago",
		24 * time.Hour:   "1 day ago",
		50 * time.Hour:   "2 days ago",
	} {
		if got := ago(now, now.Add(-in)); got != want {
			t.Errorf("ago(-%v) = %q, want %q", in, got, want)
		}
	}

	if got := ago(now, now.AddDate(0, -6, 0)); got != "on 10 Jun 2026" {
		t.Errorf("old = %q", got)
	}

	if ago(now, time.Time{}) != "" {
		t.Error("an unknown time says nothing")
	}
}

func TestNilTrackerIsAnEmptyList(t *testing.T) {
	var m *manualTracker

	acts := []pluginapi.Action{{ID: "a", Status: pluginapi.StatusManual}, {ID: "b", Status: pluginapi.StatusPending}}
	open, done := m.split(acts)

	if len(open) != 1 || len(done) != 0 || m.done("a") || m.views(acts) != nil || m.flagsOrEmpty() != "" {
		t.Errorf("nil tracker: %v %v", open, done)
	}

	a, _ := homeApp()
	m.record(a, acts, true) // must not panic or write
}

func TestBundleFlag(t *testing.T) {
	for in, want := range map[string]string{
		defaultBundle:  "",
		"/mnt/usb/b":   " -bundle /mnt/usb/b",
		"/my folder/b": ` -bundle "/my folder/b"`,
	} {
		if got := bundleFlag(in); got != want {
			t.Errorf("bundleFlag(%q) = %q, want %q", in, got, want)
		}
	}
}
