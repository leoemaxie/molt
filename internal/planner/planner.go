/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package planner turns a manifest into an ordered list of actions for this
// machine. Planning never changes the machine.
package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/catalog"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Plan is the ordered list of actions for one manifest on one machine.
type Plan struct {
	Actions  []pluginapi.Action `json:"actions"`
	Warnings []string           `json:"warnings,omitempty"`
}

// Counts tallies actions by status.
func (p *Plan) Counts() map[pluginapi.ActionStatus]int {
	c := map[pluginapi.ActionStatus]int{pluginapi.StatusPending: 0, pluginapi.StatusSatisfied: 0, pluginapi.StatusManual: 0}
	for _, a := range p.Actions {
		c[a.Status]++
	}

	return c
}

// Pending returns the actions apply will run.
func (p *Plan) Pending() []pluginapi.Action {
	var out []pluginapi.Action

	for _, a := range p.Actions {
		if a.Status == pluginapi.StatusPending {
			out = append(out, a)
		}
	}

	return out
}

// Options narrow a plan.
type Options struct {
	Only []string // plugin names; empty means all
	// Catalog maps packages between managers; nil means the bundled one.
	Catalog *catalog.Catalog
}

// Build asks each plugin to plan its included items, in plugin priority
// order, then adds bootstrap actions for missing prerequisites.
//
// Items move between operating systems in two ways before plugins see them.
// An item marked for one operating system (attrs.os) becomes a manual step
// elsewhere. A package whose manager cannot run here, or is missing and
// cannot be installed, is translated through the package catalog to the most
// preferred manager on this machine: winget "Git.Git" becomes apt "git".
func Build(ctx context.Context, reg *plugin.Registry, env *plugin.Env, m *manifest.Manifest, opts Options) (*Plan, error) {
	plan := &Plan{}
	goos := env.Platform.OS()

	cat := opts.Catalog
	if cat == nil {
		cat = catalog.Default()
	}

	var items []manifest.Item

	for _, it := range m.Included() {
		if len(opts.Only) == 0 || slices.Contains(opts.Only, it.Plugin) {
			items = append(items, it)
		}
	}

	items, early := localize(items, goos)
	plan.Actions = append(plan.Actions, early...)

	tr := newTranslator(ctx, reg, env, cat)
	items, early = tr.translate(items)
	plan.Actions = append(plan.Actions, early...)

	byPlugin := manifest.ByPlugin(items)
	handled := map[string]bool{}

	for _, e := range reg.List() {
		name := e.Plugin.Info().Name

		items := byPlugin[name]
		if len(items) == 0 {
			continue
		}

		handled[name] = true
		if !e.Plugin.Info().Supports(goos) {
			plan.Actions = append(plan.Actions, manualAll(name, items, fmt.Sprintf("plugin %s does not support %s", name, goos))...)

			continue
		}

		p, ok := plugin.As[plugin.Planner](e.Plugin, pluginapi.CapPlan)
		if !ok {
			plan.Actions = append(plan.Actions, manualAll(name, items, fmt.Sprintf("plugin %s cannot plan", name))...)

			continue
		}

		actions, err := p.Plan(ctx, env, items)
		if err != nil {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("plugin %s: %v", name, err))
		}

		for _, a := range actions {
			a.Plugin = name
			if err := validate(a); err != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("plugin %s: dropped invalid action %q: %v", name, a.Description, err))

				continue
			}

			if from := tr.from[a.ItemID]; from != "" {
				a.Description += " (was " + from + ")"
			}

			plan.Actions = append(plan.Actions, a)
		}
	}

	for name, items := range byPlugin {
		if !handled[name] {
			plan.Actions = append(plan.Actions, manualAll(name, items, fmt.Sprintf("plugin %s is not installed", name))...)
		}
	}

	bootstrap(ctx, env, tr, plan)
	assignIDs(plan)

	return plan, nil
}

// localize turns items made for another operating system into manual steps.
// A plugin marks such an item with attrs.os, for example a PowerShell
// profile or a Git setting that names a Windows program.
func localize(items []manifest.Item, goos string) ([]manifest.Item, []pluginapi.Action) {
	var (
		keep  []manifest.Item
		early []pluginapi.Action
	)

	for _, it := range items {
		only := it.Attrs["os"]
		if only == "" || only == goos {
			keep = append(keep, it)

			continue
		}

		early = append(early, pluginapi.Action{
			Plugin: it.Plugin, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
			Description: fmt.Sprintf("Recreate %s %s by hand if you need it here", it.Kind, it.Name),
			Reason:      fmt.Sprintf("it was made for %s", osName(only)),
		})
	}

	return keep, early
}

// osName is the name people use for a GOOS value.
func osName(goos string) string {
	switch goos {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	}

	return goos
}

// translator moves packages to the managers available on this machine.
type translator struct {
	ctx  context.Context
	reg  *plugin.Registry
	env  *plugin.Env
	cat  *catalog.Catalog
	goos string

	present map[string]bool   // manager name -> detected here
	from    map[string]string // translated item ID -> "winget Git.Git"
}

func newTranslator(ctx context.Context, reg *plugin.Registry, env *plugin.Env, cat *catalog.Catalog) *translator {
	return &translator{ctx: ctx, reg: reg, env: env, cat: cat, goos: env.Platform.OS(), present: map[string]bool{}, from: map[string]string{}}
}

// runs reports whether the named plugin is loaded and supports this OS.
func (t *translator) runs(name string) bool {
	e, ok := t.reg.Get(name)

	return ok && e.Plugin.Info().Supports(t.goos)
}

// detected reports whether a manager's plugin runs here and finds its tool.
func (t *translator) detected(name string) bool {
	if v, ok := t.present[name]; ok {
		return v
	}

	ok := false

	if e, found := t.reg.Get(name); found && e.Plugin.Info().Supports(t.goos) {
		if d, isDet := plugin.As[plugin.Detector](e.Plugin, pluginapi.CapDetect); isDet {
			ok, _ = d.Detect(t.ctx, t.env)
		} else {
			ok = true
		}
	}

	t.present[name] = ok

	return ok
}

// installable reports whether a missing manager can be set up by the
// platform, for example Homebrew through a reminder on macOS. Only the
// system's main manager counts (its first preference, and managers that
// run the same program, as brew-cask runs brew): Molt suggests installing
// Homebrew on a Mac, not on Linux where the distribution has its own.
func (t *translator) installable(name string) bool {
	m, ok := t.cat.Manager(name)
	if !ok || !t.runs(name) {
		return false
	}

	prefer := t.cat.Preferred(t.goos)
	if len(prefer) == 0 {
		return false
	}

	if first, _ := t.cat.Manager(prefer[0]); first.Command != m.Command {
		return false
	}

	_, ok = t.env.Platform.Bootstrap(m.Command)

	return ok
}

// onPath reports whether the package's commands are all available here. A
// package with no known commands is never taken to be installed.
func (t *translator) onPath(commands []string) bool {
	if len(commands) == 0 {
		return false
	}

	for _, c := range commands {
		if !t.env.Has(c) {
			return false
		}
	}

	return true
}

func (t *translator) choose(p catalog.Package) (catalog.Choice, bool) {
	if c, ok := t.cat.Choose(p, t.goos, t.detected); ok {
		return c, true
	}

	return t.cat.Choose(p, t.goos, t.installable)
}

func (t *translator) translate(items []manifest.Item) ([]manifest.Item, []pluginapi.Action) {
	var (
		out   []manifest.Item
		early []pluginapi.Action
	)

	seen := map[string]bool{}
	for _, it := range items {
		seen[it.ID] = true
	}

	// Packages the catalog does not know are grouped per manager into one
	// step, so a distribution's hundreds of base packages do not become
	// hundreds of steps.
	unknown := map[string][]string{}

	for _, it := range items {
		if !t.cat.IsManager(it.Plugin) || t.detected(it.Plugin) || (t.runs(it.Plugin) && t.installable(it.Plugin)) {
			out = append(out, it)

			continue
		}

		if it.Kind != manifest.KindPackage {
			// Scoop buckets and similar belong to a manager that is not used here.
			early = append(early, pluginapi.Action{
				Plugin: it.Plugin, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusSatisfied,
				Description: fmt.Sprintf("Skip %s", it.Name),
				Reason:      fmt.Sprintf("%s is not used on %s", it.Plugin, osName(t.goos)),
			})

			continue
		}

		from := it.Plugin + " " + it.Name

		p, ok := t.cat.Lookup(it.Plugin, it.Name)
		if only, isOnly := t.cat.OnlyOn(it.Plugin, it.Name); !ok && isOnly {
			early = append(early, pluginapi.Action{
				Plugin: it.Plugin, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusSatisfied,
				Description: fmt.Sprintf("Skip %s", it.Name),
				Reason:      fmt.Sprintf("it is part of %s and not needed on %s", osName(only), osName(t.goos)),
			})

			continue
		}

		if !ok {
			unknown[it.Plugin] = append(unknown[it.Plugin], it.Name)

			continue
		}

		c, ok := t.choose(p)
		if !ok && t.onPath(p.Commands) {
			// Nothing here offers it, but the person installed it by hand.
			early = append(early, pluginapi.Action{
				Plugin: it.Plugin, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusSatisfied,
				Description: fmt.Sprintf("%s is already installed", p.Name),
				Reason:      fmt.Sprintf("found %s on PATH (was %s)", p.Commands[0], from),
			})

			continue
		}

		if !ok {
			early = append(early, pluginapi.Action{
				Plugin: it.Plugin, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
				Description: fmt.Sprintf("Install %s yourself", p.Name),
				Reason:      fmt.Sprintf("no package manager on this machine offers it (was %s)", from),
			})

			continue
		}

		id := manifest.ItemID(manifest.KindPackage, c.Manager, c.Name)
		if seen[id] {
			continue // another item already asked for the same package
		}

		seen[id] = true
		t.from[id] = from
		out = append(out, manifest.Item{
			ID: id, Kind: manifest.KindPackage, Name: c.Name, Plugin: c.Manager, Include: true,
			Note: fmt.Sprintf("%s, translated from %s", p.Name, from),
		})
	}

	managers := make([]string, 0, len(unknown))
	for m := range unknown {
		managers = append(managers, m)
	}

	slices.Sort(managers)

	for _, m := range managers {
		names := unknown[m]
		early = append(early, pluginapi.Action{
			Plugin: m, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
			Description: fmt.Sprintf("Find and install yourself what you still need of %d %s package(s): %s", len(names), m, listNames(names, 30)),
			Reason:      fmt.Sprintf("the package catalog has no %s equivalent for them", osName(t.goos)),
		})
	}

	return out, early
}

// listNames joins up to limit names and says how many more there are.
func listNames(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}

	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}

func manualAll(pluginName string, items []manifest.Item, reason string) []pluginapi.Action {
	out := make([]pluginapi.Action, 0, len(items))
	for _, it := range items {
		out = append(out, pluginapi.Action{
			Plugin: pluginName, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
			Description: fmt.Sprintf("Recreate %s %s by hand", it.Kind, it.Name), Reason: reason,
		})
	}

	return out
}

func validate(a pluginapi.Action) error {
	switch a.Type {
	case pluginapi.ActionExec:
		if len(a.Command) == 0 && a.Status == pluginapi.StatusPending {
			return fmt.Errorf("exec action without a command")
		}
	case pluginapi.ActionCopy:
		if a.Source == "" || a.Target == "" {
			return fmt.Errorf("copy action needs source and target")
		}
	case pluginapi.ActionEnv:
		if a.Name == "" {
			return fmt.Errorf("env action without a name")
		}
	case pluginapi.ActionPath:
		if a.Value == "" {
			return fmt.Errorf("path action without a value")
		}
	case pluginapi.ActionManual:
	default:
		return fmt.Errorf("unknown action type %q", a.Type)
	}

	switch a.Status {
	case pluginapi.StatusPending, pluginapi.StatusSatisfied, pluginapi.StatusManual:
	default:
		return fmt.Errorf("unknown status %q", a.Status)
	}

	if a.Description == "" {
		return fmt.Errorf("description is empty")
	}

	return nil
}

// bootstrap makes sure every command a pending action requires is on PATH
// or provided by an earlier action. A missing command is installed first:
// by the platform's own rule (mise, Homebrew), or else by the package in the
// catalog that provides it, through the most preferred manager here. The
// steps that install a command may need commands of their own, which are
// resolved the same way. If nothing can install a command, the actions that
// need it become manual.
func bootstrap(ctx context.Context, env *plugin.Env, tr *translator, plan *Plan) {
	b := &booter{ctx: ctx, env: env, tr: tr, provided: map[string]bool{}, missing: map[string]bool{}}

	for i := range plan.Actions {
		a := &plan.Actions[i]
		if a.Status != pluginapi.StatusPending {
			continue
		}

		for _, req := range a.Requires {
			if !b.ensure(req, 0) {
				a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, req+" is not installed"
			}
		}

		for _, p := range a.Provides {
			b.provided[p] = true
		}
	}

	plan.Actions = append(b.front, plan.Actions...)
}

type booter struct {
	ctx      context.Context
	env      *plugin.Env
	tr       *translator
	front    []pluginapi.Action
	provided map[string]bool
	missing  map[string]bool
}

// maxBootDepth bounds chains such as mise needing curl needing apt.
const maxBootDepth = 4

// ensure makes command available before the plan's own actions and reports
// whether it will be.
func (b *booter) ensure(command string, depth int) bool {
	switch {
	case b.provided[command] || b.env.Has(command):
		return true
	case b.missing[command] || depth > maxBootDepth:
		return false
	}

	boot, ok := b.env.Platform.Bootstrap(command)
	if !ok {
		boot, ok = b.fromCatalog(command)
	}

	if !ok {
		b.missing[command] = true

		return false
	}

	// Mark it first so a cycle stops here.
	b.provided[command] = true

	for _, a := range boot {
		if a.Plugin == "" {
			a.Plugin = "molt"
		}

		if a.Status == "" {
			a.Status = pluginapi.StatusPending
		}

		if a.Type == pluginapi.ActionManual {
			a.Status = pluginapi.StatusManual
		}

		if a.Status == pluginapi.StatusPending {
			for _, req := range a.Requires {
				if !b.ensure(req, depth+1) {
					a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, req+" is not installed"
				}
			}
		}

		b.front = append(b.front, a)
		for _, p := range a.Provides {
			b.provided[p] = true
		}
	}

	return true
}

// fromCatalog plans the package that provides command with the best
// manager present on this machine.
func (b *booter) fromCatalog(command string) ([]pluginapi.Action, bool) {
	p, ok := b.tr.cat.ForCommand(command)
	if !ok {
		return nil, false
	}

	c, ok := b.tr.cat.Choose(p, b.tr.goos, b.tr.detected)
	if !ok {
		return nil, false
	}

	e, ok := b.tr.reg.Get(c.Manager)
	if !ok {
		return nil, false
	}

	pl, ok := plugin.As[plugin.Planner](e.Plugin, pluginapi.CapPlan)
	if !ok {
		return nil, false
	}

	it := manifest.Item{ID: manifest.ItemID(manifest.KindPackage, c.Manager, c.Name), Kind: manifest.KindPackage, Name: c.Name, Plugin: c.Manager, Include: true}

	actions, err := pl.Plan(b.ctx, b.env, []manifest.Item{it})
	if err != nil || len(actions) == 0 {
		return nil, false
	}

	for i := range actions {
		actions[i].Plugin = c.Manager
		if actions[i].ItemID == it.ID {
			actions[i].ItemID = ""
			actions[i].Description += fmt.Sprintf(" (needed by later steps for %s)", command)
			actions[i].Provides = append(actions[i].Provides, p.Commands...)
		}
	}

	return actions, true
}

// assignIDs gives every action a stable ID derived from what it does, so a
// journal can recognize the same action in a later run.
func assignIDs(plan *Plan) {
	seen := map[string]int{}

	for i := range plan.Actions {
		a := &plan.Actions[i]
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s", a.Plugin, a.ItemID, a.Type,
			strings.Join(a.Command, "\x01"), a.Source, a.Target, a.Name, a.Value)

		id := hex.EncodeToString(h.Sum(nil))[:12]
		if n := seen[id]; n > 0 {
			id = fmt.Sprintf("%s-%d", id, n)
		}

		seen[id[:12]]++
		a.ID = id
	}
}
