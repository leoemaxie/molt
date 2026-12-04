/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package conformance is the plugin test kit. A fixture describes a fake
// machine (files, command output, operating system) and what a plugin must
// do on it. The same fixtures run in "go test" for the bundled plugins and
// from "molt plugins test" for a contributor's own plugin, on any computer,
// without the tools being installed.
package conformance

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Fixture is one fake machine and the expectations for one plugin.
type Fixture struct {
	Plugin   string            `toml:"plugin"`
	Name     string            `toml:"name"`
	OS       string            `toml:"os"` // default "windows"
	Files    map[string]string `toml:"files"`
	Commands []Command         `toml:"command"`
	Expect   Expect            `toml:"expect"`
	Plans    []PlanCase        `toml:"plan"`
}

// Command is what a command prints on the fake machine. Commands not listed
// are not installed.
type Command struct {
	Line   string `toml:"line"` // full command line, e.g. "node --version"
	Stdout string `toml:"stdout"`
	Stderr string `toml:"stderr"`
	Exit   int    `toml:"exit"`
}

// Expect lists what detect and collect must produce.
type Expect struct {
	Detected *bool         `toml:"detected"`
	Exact    bool          `toml:"exact"` // the item list must match exactly, not just contain these
	Items    []ExpectItem  `toml:"item"`
	Shares   []ExpectShare `toml:"share"`
}

// ExpectShare is a folder the plugin must offer on the fixture's OS.
type ExpectShare struct {
	Name string `toml:"name"`
	Path string `toml:"path"`
}

// ExpectItem is one item a plugin must collect.
type ExpectItem struct {
	ID      string `toml:"id"`
	Version string `toml:"version"`
	Source  string `toml:"source"`
}

// PlanCase says which action an item must produce when it is not installed.
type PlanCase struct {
	Kind    manifest.Kind `toml:"kind"`
	Name    string        `toml:"name"`
	Version string        `toml:"version"`
	Type    string        `toml:"type"`    // default "exec"
	Command []string      `toml:"command"` // exact argv for exec actions
}

// Parse decodes a fixture and rejects unknown keys.
func Parse(data []byte) (Fixture, error) {
	var f Fixture

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&f); err != nil {
		return f, err
	}

	if f.Plugin == "" {
		return f, fmt.Errorf("fixture has no plugin name")
	}

	if f.OS == "" {
		f.OS = "windows"
	}

	return f, nil
}

// LoadDir reads every *.toml fixture in dir of fsys.
func LoadDir(fsys fs.FS, dir string) ([]Fixture, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}

	var out []Fixture

	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}

		data, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}

		f, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}

		if f.Name == "" {
			f.Name = strings.TrimSuffix(e.Name(), ".toml")
		}

		out = append(out, f)
	}

	return out, nil
}

// For returns the fixtures written for a plugin.
func For(all []Fixture, name string) []Fixture {
	return slices.DeleteFunc(slices.Clone(all), func(f Fixture) bool { return f.Plugin != name })
}

// Result is the outcome of one fixture.
type Result struct {
	Fixture  string   `json:"fixture"`
	Problems []string `json:"problems"`
}

// Passed reports whether the fixture produced no problems.
func (r Result) Passed() bool { return len(r.Problems) == 0 }

// Run executes one fixture against a plugin. It also applies the rules every
// plugin must follow, whatever the fixture says.
func Run(ctx context.Context, p plugin.Plugin, f Fixture) Result {
	res := Result{Fixture: f.Name}
	add := func(format string, a ...any) { res.Problems = append(res.Problems, fmt.Sprintf(format, a...)) }

	info := p.Info()
	if err := plugin.ValidateInfo(info); err != nil {
		add("%v", err)

		return res
	}

	if f.Plugin != info.Name {
		add("fixture is for plugin %q, not %q", f.Plugin, info.Name)

		return res
	}

	env, cleanup, err := buildEnv(f)
	if err != nil {
		add("fixture setup: %v", err)

		return res
	}
	defer cleanup()

	detected := true
	if d, ok := plugin.As[plugin.Detector](p, pluginapi.CapDetect); ok {
		detected, err = d.Detect(ctx, env)
		if err != nil {
			add("detect: %v", err)
		}
	}

	if f.Expect.Detected != nil && *f.Expect.Detected != detected {
		add("detected = %v, want %v", detected, *f.Expect.Detected)
	}

	var items []manifest.Item
	if c, ok := plugin.As[plugin.Collector](p, pluginapi.CapCollect); ok && detected {
		items, err = c.Collect(ctx, env)
		if err != nil {
			add("collect: %v", err)
		}

		checkItems(info.Name, items, add)
	}

	checkExpected(f.Expect, items, add)

	if len(f.Expect.Shares) > 0 {
		sh, ok := plugin.As[plugin.Sharer](p, pluginapi.CapShare)
		if !ok {
			add("fixture expects shares but the plugin has no share capability")
		} else {
			specs, err := sh.Shares(ctx, env)
			if err != nil {
				add("shares: %v", err)
			}

			for _, w := range f.Expect.Shares {
				i := slices.IndexFunc(specs, func(s pluginapi.ShareSpec) bool { return s.Name == w.Name })
				switch {
				case i < 0:
					add("missing share %s", w.Name)
				case w.Path != "" && specs[i].Path != w.Path:
					add("share %s path = %q, want %q", w.Name, specs[i].Path, w.Path)
				}
			}
		}
	}

	if len(f.Plans) > 0 {
		pl, ok := plugin.As[plugin.Planner](p, pluginapi.CapPlan)
		if !ok {
			add("fixture has plan cases but the plugin has no plan capability")
		} else {
			checkPlans(ctx, pl, f, info.Name, add)
		}
	}

	return res
}

func buildEnv(f Fixture) (*plugin.Env, func(), error) {
	root, err := os.MkdirTemp("", "molt-fixture-")
	if err != nil {
		return nil, nil, err
	}

	cleanup := func() { _ = os.RemoveAll(root) }
	home := filepath.Join(root, "home")

	for rel, content := range f.Files {
		rel = strings.TrimPrefix(strings.TrimPrefix(rel, "~/"), "~\\")

		path := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			cleanup()

			return nil, nil, err
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			cleanup()

			return nil, nil, err
		}
	}

	if err := os.MkdirAll(home, 0o755); err != nil {
		cleanup()

		return nil, nil, err
	}

	rn := runner.NewFake()

	for _, c := range f.Commands {
		name, _, _ := strings.Cut(c.Line, " ")
		rn.Paths[name] = "/fake/bin/" + name
		rn.Commands[c.Line] = runner.Result{Stdout: []byte(c.Stdout), Stderr: []byte(c.Stderr), ExitCode: c.Exit}
	}

	return &plugin.Env{
		Platform:  platform.NewFake(f.OS, home),
		Runner:    rn,
		Log:       slog.New(slog.DiscardHandler),
		BundleDir: filepath.Join(root, "bundle"),
		Now:       func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
	}, cleanup, nil
}

// checkItems applies the rules every plugin's items must follow.
func checkItems(name string, items []manifest.Item, add func(string, ...any)) {
	for _, it := range items {
		if it.Plugin != name {
			add("item %s names plugin %q, want %q", it.ID, it.Plugin, name)
		}

		if !strings.HasPrefix(it.ID, string(it.Kind)+":"+name+":") {
			add("item id %s should start with %s:%s:", it.ID, it.Kind, name)
		}
	}

	m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64"})

	m.Items = items
	if err := m.Validate(); err != nil {
		add("items do not form a valid manifest: %v", err)
	}
}

func checkExpected(e Expect, items []manifest.Item, add func(string, ...any)) {
	got := map[string]manifest.Item{}
	for _, it := range items {
		got[it.ID] = it
	}

	want := map[string]bool{}
	for _, w := range e.Items {
		want[w.ID] = true

		it, ok := got[w.ID]
		switch {
		case !ok:
			add("missing item %s", w.ID)
		case w.Version != "" && it.Version != w.Version:
			add("item %s version = %q, want %q", w.ID, it.Version, w.Version)
		case w.Source != "" && it.Source != w.Source:
			add("item %s source = %q, want %q", w.ID, it.Source, w.Source)
		}
	}

	if e.Exact {
		for id := range got {
			if !want[id] {
				add("unexpected item %s", id)
			}
		}
	}
}

func checkPlans(ctx context.Context, pl plugin.Planner, f Fixture, name string, add func(string, ...any)) {
	for _, pc := range f.Plans {
		// Plan against an empty machine so the item is never "already installed".
		empty := Fixture{Plugin: f.Plugin, OS: f.OS}

		env, cleanup, err := buildEnv(empty)
		if err != nil {
			add("plan %s: %v", pc.Name, err)

			continue
		}

		it := manifest.Item{ID: manifest.ItemID(pc.Kind, name, pc.Name), Kind: pc.Kind, Name: pc.Name, Version: pc.Version, Plugin: name, Include: true}
		actions, err := pl.Plan(ctx, env, []manifest.Item{it})

		cleanup()

		if err != nil {
			add("plan %s: %v", pc.Name, err)

			continue
		}

		// A plugin may put one preparing step, such as refreshing package
		// lists, before its installs; it belongs to no item.
		var own []pluginapi.Action

		for _, a := range actions {
			switch {
			case a.ItemID == it.ID:
				own = append(own, a)
			case a.ItemID != "" || a.Type != pluginapi.ActionExec:
				add("plan %s: unexpected action %q", pc.Name, a.Description)
			}
		}

		if len(own) != 1 {
			add("plan %s: got %d actions for the item, want 1", pc.Name, len(own))

			continue
		}

		a := own[0]

		wantType := pc.Type
		if wantType == "" {
			wantType = string(pluginapi.ActionExec)
		}

		switch {
		case a.Plugin != name:
			add("plan %s: action names plugin %q", pc.Name, a.Plugin)
		case a.ItemID != it.ID:
			add("plan %s: action item is %q, want %q", pc.Name, a.ItemID, it.ID)
		case string(a.Type) != wantType:
			add("plan %s: action type %s, want %s", pc.Name, a.Type, wantType)
		case a.Status != pluginapi.StatusPending && a.Status != pluginapi.StatusManual:
			add("plan %s: item on an empty machine has status %s", pc.Name, a.Status)
		case wantType == string(pluginapi.ActionExec) && len(pc.Command) > 0 && !slices.Equal(a.Command, pc.Command):
			add("plan %s: command %v, want %v", pc.Name, a.Command, pc.Command)
		}
	}
}
