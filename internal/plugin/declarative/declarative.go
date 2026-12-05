/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package declarative implements plugins written as a single TOML file with
// no code. A spec declares how to detect a tool, how to read its versions and
// package lists, and how to install an item.
package declarative

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Spec is the TOML format of a declarative plugin.
type Spec struct {
	API         int      `toml:"api"`
	Name        string   `toml:"name"`
	Version     string   `toml:"version"`
	Description string   `toml:"description"`
	Homepage    string   `toml:"homepage"`
	Platforms   []string `toml:"platforms"`
	Priority    int      `toml:"priority"`

	Detect  Detect             `toml:"detect"`
	Collect []CollectRule      `toml:"collect"`
	Install map[string]Install `toml:"install"` // keyed by item kind
	Prepare *Prepare           `toml:"prepare"`
	Share   []ShareRule        `toml:"share"`
}

// Prepare is one command that runs before the plugin's first install in a
// plan, such as refreshing package lists or adding a package source. It is
// planned only when at least one install is pending.
type Prepare struct {
	Description string   `toml:"description"`
	Command     []string `toml:"command"`
	Requires    []string `toml:"requires"`
	Elevated    bool     `toml:"elevated"`
}

// ShareRule offers a folder, usually a package cache, for transfer over the
// local network. Paths start with "~/". WindowsPath, when set, replaces Path
// on Windows, where tools keep caches elsewhere.
type ShareRule struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	Path        string `toml:"path"`
	WindowsPath string `toml:"windows_path"`
}

// Detect says when the plugin is relevant. Any listed command on PATH or any
// listed file present is enough.
type Detect struct {
	AnyCommand []string `toml:"any_command"`
	AnyFile    []string `toml:"any_file"` // "~/" means the home directory
}

// CollectRule turns one command's output into items.
type CollectRule struct {
	Kind       manifest.Kind `toml:"kind"`
	Name       string        `toml:"name"`    // fixed item name; otherwise the "name" group
	Command    []string      `toml:"command"` // skipped when Command[0] is not on PATH
	Pattern    string        `toml:"pattern"` // named groups: name, version
	PerLine    bool          `toml:"per_line"`
	Source     string        `toml:"source"`
	Exclude    []string      `toml:"exclude"`
	EOLProduct string        `toml:"eol_product"` // endoflife.date product for runtimes
	Include    *bool         `toml:"include"`     // default true

	re *regexp.Regexp
}

// Install says how to recreate an item of one kind. Placeholders: {name},
// {version}, {major}, {minor}.
type Install struct {
	Command  []string `toml:"command"`
	Requires []string `toml:"requires"`
	Provides []string `toml:"provides"`
	Elevated bool     `toml:"elevated"`
	// ExactVersion marks the item satisfied only when the installed version
	// equals the manifest version. Otherwise presence is enough.
	ExactVersion bool `toml:"exact_version"`
}

// Plugin is a loaded declarative plugin.
type Plugin struct {
	spec Spec
}

// Parse decodes and validates a spec.
func Parse(data []byte) (*Plugin, error) {
	var s Spec

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&s); err != nil {
		return nil, err
	}

	if err := s.compile(); err != nil {
		return nil, err
	}

	return &Plugin{spec: s}, nil
}

// Load reads a spec file.
func Load(path string) (*Plugin, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	p, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return p, nil
}

func (s *Spec) compile() error {
	var errs []error
	if len(s.Detect.AnyCommand) == 0 && len(s.Detect.AnyFile) == 0 {
		errs = append(errs, errors.New("detect needs any_command or any_file"))
	}

	for i := range s.Collect {
		r := &s.Collect[i]

		where := fmt.Sprintf("collect[%d]", i)
		if !r.Kind.Valid() {
			errs = append(errs, fmt.Errorf("%s: unknown kind %q", where, r.Kind))
		}

		if r.Kind == manifest.KindSecret {
			errs = append(errs, fmt.Errorf("%s: declarative plugins cannot collect secrets", where))
		}

		if len(r.Command) == 0 {
			errs = append(errs, fmt.Errorf("%s: command is empty", where))
		}

		re, err := regexp.Compile(r.Pattern)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: pattern: %w", where, err))

			continue
		}

		if r.Name == "" && re.SubexpIndex("name") < 0 {
			errs = append(errs, fmt.Errorf("%s: set name or use a (?P<name>...) group", where))
		}

		r.re = re
	}

	seenShare := map[string]bool{}

	for i, r := range s.Share {
		where := fmt.Sprintf("share[%d]", i)
		if r.Name == "" || strings.ContainsAny(r.Name, " /\\") || seenShare[r.Name] {
			errs = append(errs, fmt.Errorf("%s: name must be set, unique, with no spaces or slashes", where))
		}

		seenShare[r.Name] = true
		for _, path := range []string{r.Path, r.WindowsPath} {
			if path == "" {
				continue
			}

			if rest, ok := strings.CutPrefix(path, "~/"); !ok || rest == "" || !filepath.IsLocal(filepath.FromSlash(rest)) {
				errs = append(errs, fmt.Errorf("%s: path %q must be a folder under ~/", where, path))
			}
		}

		if r.Path == "" && r.WindowsPath == "" {
			errs = append(errs, fmt.Errorf("%s: set path", where))
		}
	}

	for kind, in := range s.Install {
		if !manifest.Kind(kind).Valid() {
			errs = append(errs, fmt.Errorf("install.%s: unknown kind", kind))
		}

		if len(in.Command) == 0 {
			errs = append(errs, fmt.Errorf("install.%s: command is empty", kind))
		}
	}

	if s.Prepare != nil {
		if len(s.Prepare.Command) == 0 {
			errs = append(errs, errors.New("prepare: command is empty"))
		}

		if s.Prepare.Description == "" {
			errs = append(errs, errors.New("prepare: description is empty"))
		}
	}

	return errors.Join(errs...)
}

// Info implements plugin.Plugin.
func (p *Plugin) Info() pluginapi.Info {
	caps := []pluginapi.Capability{pluginapi.CapDetect, pluginapi.CapCollect}
	if len(p.spec.Install) > 0 {
		caps = append(caps, pluginapi.CapPlan)
	}

	if len(p.spec.Share) > 0 {
		caps = append(caps, pluginapi.CapShare)
	}

	return pluginapi.Info{
		Name:         p.spec.Name,
		Version:      p.spec.Version,
		API:          p.spec.API,
		Description:  p.spec.Description,
		Homepage:     p.spec.Homepage,
		Platforms:    p.spec.Platforms,
		Priority:     p.spec.Priority,
		Capabilities: caps,
	}
}

// Detect implements plugin.Detector.
func (p *Plugin) Detect(_ context.Context, env *plugin.Env) (bool, error) {
	for _, c := range p.spec.Detect.AnyCommand {
		if env.Has(c) {
			return true, nil
		}
	}

	for _, f := range p.spec.Detect.AnyFile {
		if fsutil.Exists(fsutil.ExpandHome(f, env.Home())) {
			return true, nil
		}
	}

	return false, nil
}

// Collect implements plugin.Collector. A rule whose command is missing is
// skipped; a rule whose command fails is reported but does not stop others.
func (p *Plugin) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	var (
		items []manifest.Item
		errs  []error
	)

	seen := map[string]bool{}

	for _, r := range p.spec.Collect {
		if !env.Has(r.Command[0]) {
			continue
		}

		res, err := env.Runner.Run(ctx, r.Command[0], r.Command[1:]...)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		text := res.Combined()

		var chunks []string
		if r.PerLine {
			chunks = strings.Split(text, "\n")
		} else {
			chunks = []string{text}
		}

		for _, chunk := range chunks {
			m := r.re.FindStringSubmatch(chunk)
			if m == nil {
				continue
			}

			name := r.Name
			if i := r.re.SubexpIndex("name"); i >= 0 && m[i] != "" {
				name = m[i]
			}

			version := ""
			if i := r.re.SubexpIndex("version"); i >= 0 {
				version = m[i]
			}

			if name == "" || slices.Contains(r.Exclude, name) {
				continue
			}

			it := manifest.Item{
				ID:      manifest.ItemID(r.Kind, p.spec.Name, name),
				Kind:    r.Kind,
				Name:    name,
				Version: version,
				Source:  r.Source,
				Plugin:  p.spec.Name,
				Include: r.Include == nil || *r.Include,
			}
			if r.EOLProduct != "" {
				it.Attrs = map[string]string{"eol_product": r.EOLProduct}
			}

			if seen[it.ID] {
				continue
			}

			seen[it.ID] = true
			items = append(items, it)

			if !r.PerLine {
				break
			}
		}
	}

	return items, errors.Join(errs...)
}

// Plan implements plugin.Planner. It collects again on this machine and
// marks items that are already present as satisfied.
func (p *Plugin) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	current, _ := p.Collect(ctx, env) // a failed listing only means fewer satisfied actions

	have := make(map[string]manifest.Item, len(current))
	for _, it := range current {
		have[it.ID] = it
	}

	var out []pluginapi.Action

	for _, it := range orderForInstall(items) {
		a := pluginapi.Action{Plugin: p.spec.Name, ItemID: it.ID, Status: pluginapi.StatusPending}

		in, ok := p.spec.Install[string(it.Kind)]
		if !ok {
			a.Type, a.Status = pluginapi.ActionManual, pluginapi.StatusManual
			a.Description = fmt.Sprintf("Recreate %s %s by hand", it.Kind, describe(it))
			a.Reason = fmt.Sprintf("plugin %s has no install rule for %s items", p.spec.Name, it.Kind)
			out = append(out, a)

			continue
		}

		a.Type = pluginapi.ActionExec
		a.Description = fmt.Sprintf("Install %s", describe(it))
		a.Requires, a.Provides, a.Elevated = in.Requires, in.Provides, in.Elevated

		cmd, err := expand(in.Command, it)
		if err != nil {
			a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, err.Error()
			out = append(out, a)

			continue
		}

		a.Command = cmd
		if cur, ok := have[it.ID]; ok && (!in.ExactVersion || cur.Version == it.Version) {
			a.Status, a.Reason = pluginapi.StatusSatisfied, "already installed"
			if cur.Version != "" {
				a.Reason = "already installed (" + cur.Version + ")"
			}
		}

		out = append(out, a)
	}

	if pr := p.spec.Prepare; pr != nil && slices.ContainsFunc(out, func(a pluginapi.Action) bool {
		return a.Type == pluginapi.ActionExec && a.Status == pluginapi.StatusPending
	}) {
		out = append([]pluginapi.Action{{
			Plugin: p.spec.Name, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: pr.Description, Command: pr.Command, Requires: pr.Requires, Elevated: pr.Elevated,
		}}, out...)
	}

	return out, nil
}

func describe(it manifest.Item) string {
	if it.Version != "" {
		return it.Name + " " + it.Version
	}

	return it.Name
}

// orderForInstall puts runtimes first, so packages that need them can run.
func orderForInstall(items []manifest.Item) []manifest.Item {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b manifest.Item) int {
		ra, rb := a.Kind == manifest.KindRuntime, b.Kind == manifest.KindRuntime
		switch {
		case ra && !rb:
			return -1
		case rb && !ra:
			return 1
		}

		return 0
	})

	return out
}

func expand(tmpl []string, it manifest.Item) ([]string, error) {
	major, minor, _ := strings.Cut(strings.TrimPrefix(it.Version, "v"), ".")
	minor, _, _ = strings.Cut(minor, ".")
	repl := strings.NewReplacer("{name}", it.Name, "{version}", it.Version, "{major}", major, "{minor}", minor)

	out := make([]string, len(tmpl))
	for i, t := range tmpl {
		if it.Version == "" && (strings.Contains(t, "{version}") || strings.Contains(t, "{major}") || strings.Contains(t, "{minor}")) {
			return nil, fmt.Errorf("%s has no version, which the install command needs", it.Name)
		}

		out[i] = repl.Replace(t)
	}

	return out, nil
}

// Shares implements plugin.Sharer.
func (p *Plugin) Shares(_ context.Context, env *plugin.Env) ([]pluginapi.ShareSpec, error) {
	var out []pluginapi.ShareSpec

	for _, r := range p.spec.Share {
		path := r.Path
		if env.Platform.OS() == "windows" && r.WindowsPath != "" {
			path = r.WindowsPath
		}

		out = append(out, pluginapi.ShareSpec{Name: r.Name, Description: r.Description, Path: path})
	}

	return out, nil
}
