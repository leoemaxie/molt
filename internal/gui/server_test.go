/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/internal/runner"
)

const demoPlugin = `api = 1
name = "demo"
version = "1.0.0"
description = "Demo tool"
[detect]
any_command = ["demo"]
[[collect]]
kind = "runtime"
name = "demo"
command = ["demo", "--version"]
pattern = 'v(?P<version>\d+\.\d+)'
[install.runtime]
command = ["demo-install", "{name}"]
requires = ["demo-install"]
`

type harness struct {
	srv  *Server
	http *httptest.Server
	dir  string
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	factory := func(_ context.Context, bundleDir string) (*engine.Engine, error) {
		env, _, rn := plugintest.Env(t, "windows")
		rn.Set("demo --version", "v1.2")
		rn.Paths["demo-install"] = "/fake/bin/demo-install"
		rn.Handler = func(name string, _ []string) (runner.Result, error, bool) {
			if name == "demo-install" {
				return runner.Result{}, nil, true
			}

			return runner.Result{}, nil, false
		}
		env.BundleDir = bundleDir
		reg := plugin.NewRegistry()

		p, err := declarative.Parse([]byte(demoPlugin))
		if err != nil {
			return nil, err
		}

		if _, err := reg.Add(p, plugin.SourceDeclarative, "test"); err != nil {
			return nil, err
		}

		return &engine.Engine{Registry: reg, Env: env}, nil
	}
	dir := filepath.Join(t.TempDir(), "bundle")

	s, err := New(ctx, Config{Factory: factory, DefaultBundle: dir, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	return &harness{srv: s, http: ts, dir: dir}
}

func (h *harness) do(t *testing.T, method, path string, body any, token string) (int, map[string]any) {
	t.Helper()

	var rd *bytes.Reader

	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}

	req, _ := http.NewRequest(method, h.http.URL+path, rd)
	if token != "" {
		req.Header.Set("X-Molt-Token", token)
	}

	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var out map[string]any

	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

func (h *harness) call(t *testing.T, method, path string, body any) map[string]any {
	t.Helper()

	code, out := h.do(t, method, path, body, h.srv.Token())
	if code >= 300 {
		t.Fatalf("%s %s: %d %v", method, path, code, out)
	}

	return out
}

func (h *harness) waitJob(t *testing.T, id string) map[string]any {
	t.Helper()

	for i := 0; i < 200; i++ {
		out := h.call(t, "GET", "/api/jobs/"+id, nil)
		if out["status"] != "running" {
			return out
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("job did not finish")

	return nil
}

func TestAuthAndHost(t *testing.T) {
	h := newHarness(t)
	if code, _ := h.do(t, "GET", "/api/info", nil, ""); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}

	if code, _ := h.do(t, "GET", "/api/info", nil, "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", code)
	}
	// Writes need a JSON content type, which a plain HTML form cannot send.
	req, _ := http.NewRequest("POST", h.http.URL+"/api/scan", strings.NewReader("{}"))
	req.Header.Set("X-Molt-Token", h.srv.Token())
	req.Header.Set("Content-Type", "text/plain")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain write: %d", resp.StatusCode)
	}
	// DNS rebinding: a foreign Host header is refused even with the token.
	req, _ = http.NewRequest("GET", h.http.URL+"/api/info", nil)
	req.Host = "evil.example.com"
	req.Header.Set("X-Molt-Token", h.srv.Token())

	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host: %d", resp.StatusCode)
	}
	// The page itself needs no token and carries a strict policy.
	resp, err = http.Get(h.http.URL + "/")
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("page: %d %v", resp.StatusCode, resp.Header)
	}
}

func TestScanChooseDoctorPlanApply(t *testing.T) {
	h := newHarness(t)

	info := h.call(t, "GET", "/api/info", nil)
	if info["os"] != "windows" || len(info["plugins"].([]any)) != 1 {
		t.Fatalf("%v", info)
	}

	// Scan runs as a job; a second job is refused while one runs is covered below.
	start := h.call(t, "POST", "/api/scan", map[string]any{"bundle": h.dir})

	done := h.waitJob(t, start["id"].(string))
	if done["status"] != "done" {
		t.Fatalf("scan: %v", done)
	}

	if got := done["result"].(map[string]any)["items"].(float64); got != 1 {
		t.Fatalf("items = %v", got)
	}

	if evs := done["events"].([]any); len(evs) == 0 {
		t.Fatal("no progress events")
	}

	b := h.call(t, "GET", "/api/bundle?path="+h.dir, nil)
	items := b["items"].([]any)

	id := items[0].(map[string]any)["id"].(string)
	if b["exists"] != true || id != "runtime:demo:demo" {
		t.Fatalf("%v", b)
	}

	// Unticking an item is saved to the bundle on disk.
	sel := h.call(t, "PUT", "/api/bundle/selection?path="+h.dir, map[string]any{"include": map[string]bool{id: false}})
	if sel["changed"].(float64) != 1 {
		t.Fatalf("%v", sel)
	}

	b = h.call(t, "GET", "/api/bundle?path="+h.dir, nil)
	if b["items"].([]any)[0].(map[string]any)["include"] != false {
		t.Fatal("selection not saved")
	}

	h.call(t, "PUT", "/api/bundle/selection?path="+h.dir, map[string]any{"include": map[string]bool{id: true}})

	doc := h.call(t, "GET", "/api/doctor?path="+h.dir, nil)
	if _, ok := doc["report"].(map[string]any)["findings"]; !ok {
		t.Fatalf("%v", doc)
	}

	// On this fake machine the tool is already present, so the plan has nothing pending.
	plan := h.call(t, "GET", "/api/plan?path="+h.dir, nil)
	if plan["counts"].(map[string]any)["satisfied"].(float64) != 1 {
		t.Fatalf("%v", plan)
	}

	// A bundle for a tool this machine lacks produces a pending action that apply runs.
	manifest := "schema = 1\n[machine]\nos = \"windows\"\narch = \"amd64\"\nhostname = \"old-pc\"\nscanned_at = 2026-11-29T10:00:00Z\n[[items]]\nid = \"runtime:demo:other\"\nkind = \"runtime\"\nname = \"other\"\nversion = \"3.0\"\nplugin = \"demo\"\ninclude = true\n"
	other := filepath.Join(t.TempDir(), "b2")
	_ = os.MkdirAll(other, 0o750)
	_ = os.WriteFile(filepath.Join(other, "molt.toml"), []byte(manifest), 0o600)

	plan = h.call(t, "GET", "/api/plan?path="+other, nil)
	if plan["counts"].(map[string]any)["pending"].(float64) != 1 {
		t.Fatalf("%v", plan)
	}

	ap := h.call(t, "POST", "/api/apply", map[string]any{"bundle": other, "dry_run": true})

	end := h.waitJob(t, ap["id"].(string))
	if end["status"] != "done" || end["result"].(map[string]any)["dry_run"] != true {
		t.Fatalf("dry run: %v", end)
	}

	ap = h.call(t, "POST", "/api/apply", map[string]any{"bundle": other})
	end = h.waitJob(t, ap["id"].(string))

	res := end["result"].(map[string]any)["result"].(map[string]any)
	if end["status"] != "done" || res["done"].(float64) != 1 || res["failed"].(float64) != 0 {
		t.Fatalf("apply: %v", end)
	}
}

func TestOneJobAtATimeAndCancel(t *testing.T) {
	h := newHarness(t)
	release := make(chan struct{})

	j, ok := h.srv.start("scan", func(ctx context.Context, _ *job) (any, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}

		return nil, ctx.Err()
	})
	if !ok {
		t.Fatal("first job refused")
	}

	if code, _ := h.do(t, "POST", "/api/scan", map[string]any{}, h.srv.Token()); code != http.StatusConflict {
		t.Fatalf("second job: %d", code)
	}

	if code, _ := h.do(t, "PUT", "/api/bundle/selection", map[string]any{"include": map[string]bool{}}, h.srv.Token()); code != http.StatusConflict {
		t.Fatalf("selection while busy: %d", code)
	}

	h.call(t, "POST", "/api/jobs/"+j.id+"/cancel", map[string]any{})

	if got := h.waitJob(t, j.id)["status"]; got != "canceled" {
		t.Fatalf("status = %v", got)
	}
	// The slot is free again.
	if _, ok := h.srv.start("scan", func(context.Context, *job) (any, error) { return nil, nil }); !ok {
		t.Fatal("slot not released")
	}
}

func TestFolderPicker(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "plain"), 0o750)
	_ = os.MkdirAll(filepath.Join(root, "mine"), 0o750)
	_ = os.MkdirAll(filepath.Join(root, ".hidden"), 0o750)
	_ = os.WriteFile(filepath.Join(root, "mine", "molt.toml"), []byte("x"), 0o600)
	out := h.call(t, "GET", "/api/fs?path="+root, nil)

	dirs := out["dirs"].([]any)
	if len(dirs) != 2 {
		t.Fatalf("hidden folders must not be listed: %v", dirs)
	}

	var bundles int

	for _, d := range dirs {
		if d.(map[string]any)["bundle"] == true {
			bundles++
		}
	}

	if bundles != 1 {
		t.Fatalf("bundle flag: %v", dirs)
	}

	if code, _ := h.do(t, "GET", "/api/fs?path="+filepath.Join(root, "missing"), nil, h.srv.Token()); code != http.StatusBadRequest {
		t.Fatalf("missing folder: %d", code)
	}

	// With resolve=1, a non-existent path falls back to its nearest existing parent.
	resolved := h.call(t, "GET", "/api/fs?resolve=1&path="+filepath.Join(root, "missing", "nested"), nil)
	if resolved["path"] != filepath.Clean(root) {
		t.Fatalf("resolved path = %v, want %v", resolved["path"], filepath.Clean(root))
	}
}

func TestBundleMissingAndInvalid(t *testing.T) {
	h := newHarness(t)

	out := h.call(t, "GET", "/api/bundle?path="+filepath.Join(t.TempDir(), "none"), nil)
	if out["exists"] != false {
		t.Fatalf("%v", out)
	}

	bad := t.TempDir()

	_ = os.WriteFile(filepath.Join(bad, "molt.toml"), []byte("not = valid"), 0o600)
	if code, _ := h.do(t, "GET", "/api/bundle?path="+bad, nil, h.srv.Token()); code != http.StatusBadRequest {
		t.Fatalf("invalid manifest: %d", code)
	}
}

// A poll with nothing new must return an empty list, not null, because the
// page reads its length.
func TestJobSnapshotEventsNeverNull(t *testing.T) {
	j := &job{id: "x", status: "running"}

	b, _ := json.Marshal(j.snapshot(0))
	if !strings.Contains(string(b), `"events":[]`) {
		t.Fatalf("%s", b)
	}
}

func TestNativeHandlerInjectsTokenAndKeepsHostCheck(t *testing.T) {
	h := newHarness(t)

	ts := httptest.NewServer(h.srv.NativeHandler())
	defer ts.Close()

	get := func(host, path string) (int, string) {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Host = host
		req.Header.Set("X-Molt-Token", h.srv.Token())

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		var b bytes.Buffer

		_, _ = b.ReadFrom(resp.Body)

		return resp.StatusCode, b.String()
	}

	code, body := get("wails.localhost", "/")
	if code != 200 || !strings.Contains(body, `name="molt-token" content="`+h.srv.Token()+`"`) {
		t.Fatalf("native page: %d %.200s", code, body)
	}

	if code, _ := get("wails.localhost", "/api/info"); code != 200 {
		t.Fatalf("native api: %d", code)
	}

	if code, _ := get("evil.example.com", "/"); code != http.StatusForbidden {
		t.Fatalf("foreign host in native mode: %d", code)
	}
	// The browser handler never embeds the token and refuses the native host.
	if code, _ := h.do(t, "GET", "/", nil, ""); code != 200 {
		t.Fatal("browser page")
	}

	resp, _ := http.Get(h.http.URL + "/")

	var b bytes.Buffer

	_, _ = b.ReadFrom(resp.Body)
	_ = resp.Body.Close()

	if strings.Contains(b.String(), h.srv.Token()) {
		t.Fatal("browser page must not contain the token")
	}

	req, _ := http.NewRequest("GET", h.http.URL+"/", nil)
	req.Host = "wails.localhost"

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("browser handler accepted a native host: %d", resp.StatusCode)
	}
}
