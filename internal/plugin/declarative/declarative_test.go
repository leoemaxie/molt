/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package declarative_test

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
	"github.com/leoemaxie/molt/plugins"
)

func load(t *testing.T, name string) *declarative.Plugin {
	t.Helper()

	data, err := fs.ReadFile(plugins.Bundled, name)
	if err != nil {
		t.Fatal(err)
	}

	p, err := declarative.Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func TestBundledPluginsParse(t *testing.T) {
	entries, _ := fs.ReadDir(plugins.Bundled, ".")
	if len(entries) < 5 {
		t.Fatalf("expected bundled plugins, got %d", len(entries))
	}

	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".toml") {
			load(t, e.Name())
		}
	}
}

const npmTree = `C:\Users\leo\AppData\Roaming\npm
+-- corepack@0.29.4
+-- npm@10.8.2
+-- pnpm@9.12.0
` + "`-- @angular/cli@18.2.1\n"

func TestNodeCollectAndPlan(t *testing.T) {
	p := load(t, "node.toml")
	env, _, rn := plugintest.Env(t, "windows")
	rn.Set("node --version", "v18.19.0\n").Set("npm ls --global --depth=0", npmTree)

	ctx := context.Background()

	if ok, _ := p.Detect(ctx, env); !ok {
		t.Fatal("node should be detected")
	}

	items, err := p.Collect(ctx, env)
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, it := range items {
		got[it.ID] = it.Version
	}

	want := map[string]string{"runtime:node:node": "18.19.0", "package:node:pnpm": "9.12.0", "package:node:@angular/cli": "18.2.1"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	for id, v := range want {
		if got[id] != v {
			t.Errorf("%s: got %q, want %q", id, got[id], v)
		}
	}

	// On the new machine node 20 is installed and pnpm is present.
	rn.Set("node --version", "v20.1.0\n").Set("npm ls --global --depth=0", "+-- pnpm@9.0.0\n")

	actions, err := p.Plan(ctx, env, items)
	if err != nil {
		t.Fatal(err)
	}

	status := map[string]pluginapi.ActionStatus{}
	for _, a := range actions {
		status[a.ItemID] = a.Status
	}

	if actions[0].ItemID != "runtime:node:node" {
		t.Error("runtimes must be planned first")
	}

	if status["runtime:node:node"] != pluginapi.StatusPending {
		t.Error("node 18 is required exactly, so node 20 does not satisfy it")
	}

	if status["package:node:pnpm"] != pluginapi.StatusSatisfied || status["package:node:@angular/cli"] != pluginapi.StatusPending {
		t.Errorf("package statuses: %v", status)
	}

	if strings.Join(actions[0].Command, " ") != "mise use --global node@18.19.0" {
		t.Errorf("command: %v", actions[0].Command)
	}
}

func TestMissingVersionBecomesManual(t *testing.T) {
	p := load(t, "go.toml")
	env, _, _ := plugintest.Env(t, "linux")

	actions, _ := p.Plan(context.Background(), env, []manifest.Item{{ID: "runtime:go:go", Kind: manifest.KindRuntime, Name: "go", Plugin: "go", Include: true}})
	if actions[0].Status != pluginapi.StatusManual {
		t.Fatalf("got %+v", actions[0])
	}
}

func TestParseErrors(t *testing.T) {
	bad := `api = 1
name = "x"
version = "1"
[detect]
any_command = ["x"]
[[collect]]
kind = "secret"
command = ["x"]
pattern = "("
`

	_, err := declarative.Parse([]byte(bad))
	if err == nil || !strings.Contains(err.Error(), "secrets") || !strings.Contains(err.Error(), "pattern") {
		t.Fatalf("got %v", err)
	}
}
