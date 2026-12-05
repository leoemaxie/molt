/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/pkg/manifest"
)

// TestServeAndPullBetweenProcesses moves a bundle and a cache between two
// separate molt processes with separate home folders, the closest one
// machine gets to two computers: nothing is shared but the network.
func TestServeAndPullBetweenProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds molt")
	}

	bin := filepath.Join(t.TempDir(), "molt")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}

	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	oldHome, newHome := t.TempDir(), t.TempDir()

	// The old computer: an npm cache and a bundle that offers it.
	cache := map[string]string{
		".npm/_cacache/index-v5/aa/entry":         "index entry",
		".npm/_cacache/content-v2/sha512/ab/blob": strings.Repeat("package bytes ", 50000),
	}
	for rel, body := range cache {
		write(t, filepath.Join(oldHome, filepath.FromSlash(rel)), body)
	}

	bundle := filepath.Join(oldHome, "molt-bundle")
	m := manifest.New(manifest.Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, Hostname: "old"})
	m.Shares = []manifest.Share{{Name: "node-npm-cache", Plugin: "node", Path: "~/.npm", Files: 2, Bytes: 1}}
	m.Items = []manifest.Item{{ID: "config:git:user.name", Kind: manifest.KindConfig, Name: "user.name", Plugin: "git", Include: true, Attrs: map[string]string{"key": "user.name", "value": "Ada"}}}

	if err := os.MkdirAll(bundle, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := m.Save(filepath.Join(bundle, manifest.FileName)); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	serve := exec.CommandContext(ctx, bin, "serve", "--json", "-bundle", bundle, "-listen", "127.0.0.1")
	serve.Env = homeEnv(oldHome)

	stdout, err := serve.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	var serveErr bytes.Buffer

	serve.Stderr = &serveErr
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = serve.Process.Kill()
		_ = serve.Wait()
	})

	var offer struct {
		Data struct {
			Addresses []string `json:"addresses"`
			Code      string   `json:"code"`
		} `json:"data"`
	}

	if err := json.NewDecoder(bufio.NewReader(stdout)).Decode(&offer); err != nil {
		t.Fatalf("read serve output: %v\n%s", err, serveErr.String())
	}

	if len(offer.Data.Addresses) != 1 || offer.Data.Code == "" {
		t.Fatalf("serve offered %+v", offer.Data)
	}

	pull := func() map[string]any {
		t.Helper()

		cmd := exec.CommandContext(ctx, bin, "pull", "--json", "-bundle", filepath.Join(newHome, "molt-bundle"), offer.Data.Addresses[0], offer.Data.Code)
		cmd.Env = homeEnv(newHome)

		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("pull: %v\n%s\nserve: %s", err, out, serveErr.String())
		}

		var res map[string]any
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatalf("pull output: %v\n%s", err, out)
		}

		return res
	}

	if res := pull(); res["ok"] != true {
		t.Fatalf("pull: %v", res)
	}

	for rel, body := range cache {
		got, err := os.ReadFile(filepath.Join(newHome, filepath.FromSlash(rel)))
		if err != nil || string(got) != body {
			t.Errorf("%s did not arrive intact: %v", rel, err)
		}
	}

	got, err := manifest.Load(filepath.Join(newHome, "molt-bundle", manifest.FileName))
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("bundle did not arrive: %v", err)
	}

	// A second pull finds everything in place and fetches nothing.
	raw, _ := json.Marshal(pull()["data"])

	var again struct {
		Results []struct {
			Share   string `json:"share"`
			Fetched int    `json:"fetched"`
			Skipped int    `json:"skipped"`
		} `json:"results"`
	}

	if err := json.Unmarshal(raw, &again); err != nil || len(again.Results) == 0 {
		t.Fatalf("second pull: %v %s", err, raw)
	}

	for _, r := range again.Results {
		if r.Fetched != 0 || r.Skipped == 0 {
			t.Errorf("second pull of %s fetched %d and skipped %d; want 0 fetched", r.Share, r.Fetched, r.Skipped)
		}
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// homeEnv points every way a program finds its home folder at home.
func homeEnv(home string) []string {
	var env []string

	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME":
			continue
		}

		env = append(env, kv)
	}

	return append(env,
		"HOME="+home, "USERPROFILE="+home,
		"APPDATA="+filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
	)
}
