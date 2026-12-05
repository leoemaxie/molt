/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/pkg/manifest"
)

func TestShareAndPull(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a fake Unix home")
	}

	oldHome := t.TempDir()
	t.Setenv("HOME", oldHome)
	cache := filepath.Join(oldHome, ".npm")
	_ = os.MkdirAll(cache, 0o750)
	_ = os.WriteFile(filepath.Join(cache, "pkg"), []byte(strings.Repeat("p", 3000)), 0o600)

	oldH := newHarness(t)
	m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64"})

	m.Shares = []manifest.Share{{Name: "node-npm-cache", Plugin: "node", Path: "~/.npm", Files: 1, Bytes: 3000}}
	if err := m.Save(filepath.Join(oldH.dir, manifest.FileName)); err != nil {
		t.Fatal(err)
	}

	st := oldH.call(t, "POST", "/api/share/start", map[string]any{"bundle": oldH.dir})
	if st["running"] != true || st["code"] == "" {
		t.Fatalf("share start: %v", st)
	}

	port := int(st["port"].(float64))
	addr := "127.0.0.1:" + strconv.Itoa(port)
	code := st["code"].(string)

	newHome := t.TempDir()
	t.Setenv("HOME", newHome)
	newH := newHarness(t)

	// Wrong code is explained, not a crash.
	bad := code[:len(code)-4] + "AAAA"
	if c, out := newH.do(t, "POST", "/api/pull/list", map[string]any{"address": addr, "code": bad}, newH.srv.Token()); c < 400 || out["error"] == nil {
		t.Fatalf("wrong code: %d %v", c, out)
	}

	list := newH.call(t, "POST", "/api/pull/list", map[string]any{"address": addr, "code": code})

	shares := list["shares"].([]any)
	if len(shares) != 2 || shares[0].(map[string]any)["dest"] != filepath.Join(newHome, ".npm") {
		t.Fatalf("list: %v", list)
	}

	j := newH.call(t, "POST", "/api/pull", map[string]any{"address": addr, "code": code})

	end := newH.waitJob(t, j["id"].(string))
	if end["status"] != "done" {
		t.Fatalf("pull job: %v", end)
	}

	if _, err := os.Stat(filepath.Join(newH.dir, manifest.FileName)); err != nil {
		t.Fatalf("bundle not fetched: %v", err)
	}

	if got, err := os.ReadFile(filepath.Join(newHome, ".npm", "pkg")); err != nil || len(got) != 3000 {
		t.Fatalf("not fetched: %v", err)
	}

	t.Setenv("HOME", oldHome)
	oldH.call(t, "POST", "/api/share/stop", nil)

	if s := oldH.call(t, "GET", "/api/share", nil); s["running"] == true {
		t.Fatalf("still running: %v", s)
	}
}
