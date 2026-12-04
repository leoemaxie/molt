/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package planner_test

import (
	"context"
	"testing"

	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type stub struct {
	name     string
	priority int
	requires []string
	provides []string
}

func (s stub) Info() pluginapi.Info {
	return pluginapi.Info{Name: s.name, Version: "1", API: pluginapi.APIVersion, Priority: s.priority, Capabilities: []pluginapi.Capability{pluginapi.CapPlan}}
}

func (s stub) Plan(_ context.Context, _ *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	var out []pluginapi.Action
	for _, it := range items {
		out = append(out, pluginapi.Action{
			ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: "install " + it.Name, Command: []string{"x", it.Name},
			Requires: s.requires, Provides: s.provides,
		})
	}

	return out, nil
}

func item(plugin, name string) manifest.Item {
	return manifest.Item{ID: manifest.ItemID(manifest.KindPackage, plugin, name), Kind: manifest.KindPackage, Name: name, Plugin: plugin, Include: true}
}

func TestBuild(t *testing.T) {
	env, pf, rn := plugintest.Env(t, "windows")
	rn.Paths["winget"] = "winget.exe"
	pf.Boot["mise"] = []pluginapi.Action{{Type: pluginapi.ActionExec, Description: "install mise", Command: []string{"winget", "install", "mise"}, Provides: []string{"mise"}}}

	reg := plugin.NewRegistry()
	reg.MustAdd(stub{name: "late", priority: 90, requires: []string{"npm"}})
	reg.MustAdd(stub{name: "runtime", priority: 30, requires: []string{"mise"}, provides: []string{"npm"}})
	reg.MustAdd(stub{name: "orphan", priority: 50, requires: []string{"cargo"}})

	m := manifest.New(manifest.Machine{})
	m.Items = []manifest.Item{item("late", "a"), item("runtime", "node"), item("orphan", "b"), item("gone", "c")}
	skipped := item("late", "skipped")
	skipped.Include = false
	m.Items = append(m.Items, skipped)

	plan, err := planner.Build(context.Background(), reg, env, m, planner.Options{})
	if err != nil {
		t.Fatal(err)
	}

	var order []string

	status := map[string]pluginapi.ActionStatus{}

	for _, a := range plan.Actions {
		order = append(order, a.Description)

		status[a.Description] = a.Status
		if a.ID == "" {
			t.Error("every action needs an id")
		}
	}

	want := []string{"install mise", "install node", "install b", "install a", "Recreate package c by hand"}
	if len(order) != len(want) {
		t.Fatalf("order %v, want %v", order, want)
	}

	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order %v, want %v", order, want)
		}
	}

	if status["install b"] != pluginapi.StatusManual {
		t.Error("cargo is missing and cannot be bootstrapped, so its action is manual")
	}

	if status["install a"] != pluginapi.StatusPending {
		t.Error("npm is provided by an earlier action")
	}

	again, _ := planner.Build(context.Background(), reg, env, m, planner.Options{})
	for i := range plan.Actions {
		if plan.Actions[i].ID != again.Actions[i].ID {
			t.Fatal("action ids must be stable between runs")
		}
	}
}

func TestOnly(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	reg := plugin.NewRegistry()
	reg.MustAdd(stub{name: "one"})
	reg.MustAdd(stub{name: "two"})

	m := manifest.New(manifest.Machine{})
	m.Items = []manifest.Item{item("one", "a"), item("two", "b")}

	plan, _ := planner.Build(context.Background(), reg, env, m, planner.Options{Only: []string{"two"}})
	if len(plan.Actions) != 1 || plan.Actions[0].Plugin != "two" {
		t.Fatalf("got %+v", plan.Actions)
	}
}
