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
