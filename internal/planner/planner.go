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
}

// Build asks each plugin to plan its included items, in plugin priority
// order, then adds bootstrap actions for missing prerequisites.
func Build(ctx context.Context, reg *plugin.Registry, env *plugin.Env, m *manifest.Manifest, opts Options) (*Plan, error) {
	plan := &Plan{}
	byPlugin := manifest.ByPlugin(m.Included())
	goos := env.Platform.OS()

	handled := map[string]bool{}

	for _, e := range reg.List() {
		name := e.Plugin.Info().Name

		items := byPlugin[name]
		if len(items) == 0 || (len(opts.Only) > 0 && !slices.Contains(opts.Only, name)) {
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

			plan.Actions = append(plan.Actions, a)
		}
	}

	for name, items := range byPlugin {
		if !handled[name] && (len(opts.Only) == 0 || slices.Contains(opts.Only, name)) {
			plan.Actions = append(plan.Actions, manualAll(name, items, fmt.Sprintf("plugin %s is not installed", name))...)
		}
	}

	bootstrap(env, plan)
	assignIDs(plan)

	return plan, nil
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
// or provided by an earlier action. Missing commands are installed by
// platform bootstrap actions placed at the front of the plan; if the
// platform cannot install one, the actions that need it become manual.
func bootstrap(env *plugin.Env, plan *Plan) {
	provided := map[string]bool{}

	var (
		front   []pluginapi.Action
		missing = map[string]bool{}
	)

	for i := range plan.Actions {
		a := &plan.Actions[i]
		if a.Status != pluginapi.StatusPending {
			continue
		}

		for _, req := range a.Requires {
			if provided[req] || env.Has(req) {
				continue
			}

			if missing[req] {
				a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, req+" is not installed"

				continue
			}

			boot, ok := env.Platform.Bootstrap(req)
			if !ok {
				missing[req] = true
				a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, req+" is not installed"

				continue
			}

			for _, b := range boot {
				b.Plugin = "molt"
				if b.Status == "" {
					b.Status = pluginapi.StatusPending
				}

				if b.Type == pluginapi.ActionManual {
					b.Status = pluginapi.StatusManual
				}

				front = append(front, b)
				for _, p := range b.Provides {
					provided[p] = true
				}
			}

			provided[req] = true
		}

		for _, p := range a.Provides {
			provided[p] = true
		}
	}

	plan.Actions = append(front, plan.Actions...)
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
