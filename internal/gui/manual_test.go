/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/plugin/loader"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
)

// A bundle from Windows with two steps only the person can do: an SSH key,
// which Molt can see arrive, and a package nothing here offers, which it cannot.
const manualBundle = `schema = 1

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

// manualHarness is a server on a "new Linux machine" whose home folder is the
// same for every request, as it is for the real app, so state persists.
func manualHarness(t *testing.T) (h *harness, bundle, home string) {
	t.Helper()

	home = filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o750); err != nil {
		t.Fatal(err)
	}

	factory := func(ctx context.Context, bundleDir string) (*engine.Engine, error) {
		env, pf, _ := plugintest.Env(t, "linux")
		pf.HomeDir = home
		env.BundleDir = bundleDir

		reg, warns := loader.Load(ctx, loader.Options{})
		if len(warns) > 0 {
			t.Log(warns)
		}

		return &engine.Engine{Registry: reg, Env: env}, nil
	}

	bundle = filepath.Join(t.TempDir(), "bundle")
	if err := os.MkdirAll(bundle, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bundle, "molt.toml"), []byte(manualBundle), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	s, err := New(ctx, Config{Factory: factory, DefaultBundle: bundle, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	return &harness{srv: s, http: ts, dir: bundle}, bundle, home
}

func counts(t *testing.T, st map[string]any) (open, done int) {
	t.Helper()

	return int(st["open"].(float64)), int(st["done"].(float64))
}

func findStep(t *testing.T, st map[string]any, contains string) map[string]any {
	t.Helper()

	for _, s := range st["steps"].([]any) {
		if m := s.(map[string]any); strings.Contains(m["task"].(string), contains) {
			return m
		}
	}

	t.Fatalf("no step with %q in %v", contains, st["steps"])

	return nil
}

func TestManualChecklistThroughTheGUI(t *testing.T) {
	h, bundle, home := manualHarness(t)

	st := h.call(t, "GET", "/api/manual?path="+bundle, nil)
	if open, done := counts(t, st); open != 2 || done != 0 {
		t.Fatalf("two open steps to begin with: %v", st)
	}

	key := findStep(t, st, "id_ed25519")
	if key["state"] != "open" || key["why"] == "" || key["how_to_verify"] == "" || key["mark_done"] == "" {
		t.Errorf("a step is a task with a reason: %v", key)
	}

	// Looking does not write: the list is only started by an install or a check.
	if entries, _ := os.ReadDir(filepath.Join(home, ".local", "state", "molt")); len(entries) != 0 {
		t.Errorf("GET /api/manual wrote %d files", len(entries))
	}

	// Check again before anything changed: nothing is found.
	st = h.call(t, "POST", "/api/manual/verify", map[string]any{"bundle": bundle})
	if open, _ := counts(t, st); open != 2 || st["resolved"] != nil {
		t.Fatalf("nothing to find yet: %v", st)
	}

	// The person copies the key over; Molt sees it.
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), []byte("not a real key"), 0o600); err != nil {
		t.Fatal(err)
	}

	st = h.call(t, "POST", "/api/manual/verify", map[string]any{"bundle": bundle})
	if open, done := counts(t, st); open != 1 || done != 1 || len(st["resolved"].([]any)) != 1 {
		t.Fatalf("the key should be found: %v", st)
	}

	if k := findStep(t, st, "id_ed25519"); k["state"] != "done" || k["via"] != "verified" {
		t.Errorf("key step: %v", k)
	}

	// The package cannot be seen, so the person says they did it.
	tool := findStep(t, st, "winget")["id"].(string)

	st = h.call(t, "POST", "/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{tool}})
	if open, done := counts(t, st); open != 0 || done != 2 {
		t.Fatalf("both done: %v", st)
	}

	if s := findStep(t, st, "winget"); s["via"] != "acknowledged" {
		t.Errorf("tool step: %v", s)
	}

	// State lives in a file, so a later request sees it.
	if open, done := counts(t, h.call(t, "GET", "/api/manual?path="+bundle, nil)); open != 0 || done != 2 {
		t.Errorf("not persisted: open %d done %d", open, done)
	}

	st = h.call(t, "POST", "/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{tool}, "undo": true})
	if open, _ := counts(t, st); open != 1 {
		t.Errorf("undo: %v", st)
	}
}

func TestManualRefusals(t *testing.T) {
	h, bundle, _ := manualHarness(t)

	for name, tt := range map[string]struct {
		path string
		body any
		want string
	}{
		"no ids":        {"/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{}}, "ids is empty"},
		"before verify": {"/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{"all"}}, "molt verify"},
		"no bundle":     {"/api/manual/verify", map[string]any{"bundle": filepath.Join(t.TempDir(), "none")}, "molt.toml"},
		"unknown field": {"/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{"x"}, "surprise": 1}, "unknown field"},
	} {
		code, out := h.do(t, "POST", tt.path, tt.body, h.srv.Token())
		if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), tt.want) {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}

	h.call(t, "POST", "/api/manual/verify", map[string]any{"bundle": bundle})

	code, out := h.do(t, "POST", "/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{"ffffffff"}}, h.srv.Token())
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "no step to change") {
		t.Errorf("unknown step: %d %v", code, out)
	}

	for _, path := range []string{"/api/manual?path=" + bundle} {
		if code, _ := h.do(t, "GET", path, nil, ""); code != http.StatusUnauthorized {
			t.Errorf("%s without the token: %d", path, code)
		}
	}
}

func TestInstallWritesTheChecklistDown(t *testing.T) {
	h, bundle, _ := manualHarness(t)

	ap := h.call(t, "POST", "/api/apply", map[string]any{"bundle": bundle, "dry_run": true})
	if end := h.waitJob(t, ap["id"].(string)); end["status"] != "done" {
		t.Fatalf("dry run: %v", end)
	}

	// A practice run writes nothing.
	code, _ := h.do(t, "POST", "/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{"all"}}, h.srv.Token())
	if code != http.StatusBadRequest {
		t.Fatalf("a dry run must not record manual steps, got %d", code)
	}

	ap = h.call(t, "POST", "/api/apply", map[string]any{"bundle": bundle})
	if end := h.waitJob(t, ap["id"].(string)); end["status"] != "done" {
		t.Fatalf("apply: %v", end)
	}

	st := h.call(t, "POST", "/api/manual/done", map[string]any{"bundle": bundle, "ids": []string{"all"}})
	if open, done := counts(t, st); open != 0 || done != 2 {
		t.Errorf("an install records the steps, so they can be ticked off without checking first: %v", st)
	}
}
