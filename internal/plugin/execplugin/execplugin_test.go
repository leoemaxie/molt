/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package execplugin_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// The test binary doubles as an executable plugin: when MOLT_TEST_PLUGIN is
// set it serves the protocol instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("MOLT_TEST_PLUGIN") == "1" {
		pluginapi.Serve(fixture{})
	}

	os.Exit(m.Run())
}

type fixture struct{}

func (fixture) Info() pluginapi.Info {
	return pluginapi.Info{Name: "fixture", Version: "0.0.1", Description: "test plugin"}
}

func (fixture) Detect(context.Context, pluginapi.Request) (bool, error) { return true, nil }

func (fixture) Collect(_ context.Context, req pluginapi.Request) ([]manifest.Item, error) {
	return []manifest.Item{{
		ID: "tool:fixture:" + req.Platform.OS, Kind: manifest.KindTool, Name: req.Platform.OS,
		Plugin: "someone-else", Include: true, Artifact: &manifest.Artifact{Path: "files/x"},
	}}, nil
}

func (fixture) Plan(_ context.Context, req pluginapi.Request) ([]pluginapi.Action, error) {
	var out []pluginapi.Action
	for _, it := range req.Items {
		out = append(out,
			pluginapi.Action{ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Description: "install", Command: []string{"echo", it.Name}},
			pluginapi.Action{ItemID: it.ID, Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "copy", Source: "files/x", Target: "~/x"},
		)
	}

	return out, nil
}

func TestExecPluginProtocol(t *testing.T) {
	t.Setenv("MOLT_TEST_PLUGIN", "1")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	p, err := execplugin.Load(ctx, exe)
	if err != nil {
		t.Fatal(err)
	}

	if p.Info().Name != "fixture" || !p.Info().Has(pluginapi.CapPlan) || p.Info().Has(pluginapi.CapDoctor) {
		t.Fatalf("info: %+v", p.Info())
	}

	env, _, _ := plugintest.Env(t, "windows")
	if ok, err := p.Detect(ctx, env); !ok || err != nil {
		t.Fatalf("detect: %v %v", ok, err)
	}

	items, err := p.Collect(ctx, env)
	if err != nil || len(items) != 1 {
		t.Fatalf("collect: %v %v", items, err)
	}

	if items[0].Plugin != "fixture" || items[0].Artifact != nil || items[0].Name != "windows" {
		t.Errorf("collect must attribute items to the plugin and drop artifacts: %+v", items[0])
	}

	actions, err := p.Plan(ctx, env, items)
	if err != nil || len(actions) != 2 {
		t.Fatalf("plan: %v %v", actions, err)
	}

	if actions[1].Type != pluginapi.ActionManual {
		t.Error("executable plugins must not get copy actions")
	}
}

// capturer is served when MOLT_TEST_PLUGIN=capture. It asks the core to
// capture two files: a plain config and one holding a credential.
type capturer struct{}

func (capturer) Info() pluginapi.Info {
	return pluginapi.Info{Name: "capturer", Version: "0.0.1", Description: "capture test plugin"}
}

func (capturer) CollectWithCaptures(context.Context, pluginapi.Request) ([]manifest.Item, []pluginapi.Capture, error) {
	items := []manifest.Item{
		{ID: "config:capturer:tool.conf", Kind: manifest.KindConfig, Name: "tool config", Include: true},
		{ID: "config:capturer:creds", Kind: manifest.KindConfig, Name: "tool credentials", Include: true},
	}
	captures := []pluginapi.Capture{
		{ItemID: "config:capturer:tool.conf", Path: "~/.tool/tool.conf"},
		{ItemID: "config:capturer:creds", Path: "~/.tool/creds"},
	}

	return items, captures, nil
}

func (capturer) Plan(_ context.Context, req pluginapi.Request) ([]pluginapi.Action, error) {
	var out []pluginapi.Action

	for _, it := range req.Items {
		if it.Artifact == nil {
			continue
		}

		out = append(out,
			pluginapi.Action{ItemID: it.ID, Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "copy", Source: it.Artifact.Path, Target: it.Attrs["target"]},
			pluginapi.Action{ItemID: it.ID, Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "escape", Source: it.Artifact.Path, Target: "/etc/passwd"},
			pluginapi.Action{ItemID: it.ID, Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending, Description: "steal", Source: "files/other/x", Target: "~/x"},
		)
	}

	return out, nil
}

func (capturer) Shares(context.Context, pluginapi.Request) ([]pluginapi.ShareSpec, error) {
	return []pluginapi.ShareSpec{{Name: "cache", Path: "~/.tool/cache"}}, nil
}

func init() {
	if os.Getenv("MOLT_TEST_PLUGIN") == "capture" {
		pluginapi.Serve(capturer{})
	}
}

func TestExecPluginCapturesFilesThroughTheCore(t *testing.T) {
	t.Setenv("MOLT_TEST_PLUGIN", "capture")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	p, err := execplugin.Load(ctx, exe)
	if err != nil {
		t.Fatal(err)
	}

	if !p.Info().Has(pluginapi.CapCollect) || !p.Info().Has(pluginapi.CapShare) {
		t.Fatalf("capabilities: %v", p.Info().Capabilities)
	}

	env, _, _ := plugintest.Env(t, "linux")
	plugintest.Write(t, env.Home(), ".tool/tool.conf", "colour = blue\n")
	plugintest.Write(t, env.Home(), ".tool/creds", "export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789AB\n")

	items, err := p.Collect(ctx, env)
	if err != nil || len(items) != 2 {
		t.Fatalf("collect: %+v %v", items, err)
	}

	conf, creds := items[0], items[1]
	if conf.Artifact == nil || conf.Artifact.Path != "files/capturer/.tool/tool.conf" || conf.Attrs["target"] != "~/.tool/tool.conf" {
		t.Fatalf("config item: %+v", conf)
	}

	if _, err := os.Stat(env.BundlePath(conf.Artifact.Path)); err != nil {
		t.Fatalf("captured file not in bundle: %v", err)
	}

	if creds.Kind != manifest.KindSecret || creds.Artifact != nil || creds.Attrs["location"] != "~/.tool/creds" {
		t.Fatalf("a file with a credential must become a secret reminder: %+v", creds)
	}

	if _, err := os.Stat(env.BundlePath("files/capturer/.tool/creds")); err == nil {
		t.Fatal("a file with a credential reached the bundle")
	}

	// Plan as a new machine would: the file is not there yet.
	if err := os.Remove(filepath.Join(env.Home(), ".tool", "tool.conf")); err != nil {
		t.Fatal(err)
	}

	actions, err := p.Plan(ctx, env, items)
	if err != nil || len(actions) != 3 {
		t.Fatalf("plan: %+v %v", actions, err)
	}

	if actions[0].Type != pluginapi.ActionCopy || actions[0].Status != pluginapi.StatusPending {
		t.Errorf("copy of its own capture must stay: %+v", actions[0])
	}

	for _, a := range actions[1:] {
		if a.Type != pluginapi.ActionManual {
			t.Errorf("%s must become manual: %+v", a.Description, a)
		}
	}

	shares, err := p.Shares(ctx, env)
	if err != nil || len(shares) != 1 || shares[0].Path != "~/.tool/cache" {
		t.Fatalf("shares: %+v %v", shares, err)
	}
}
