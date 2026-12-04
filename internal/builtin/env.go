/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Env carries persistent user environment variables and user PATH entries.
// On Windows these live in the registry; on Unix the shell plugin carries
// the profile scripts that set them.
type Env struct{}

// Info implements plugin.Plugin.
func (Env) Info() pluginapi.Info {
	return info("env", "User environment variables and PATH entries", 5, windowsO, capsAll...)
}

// Detect implements plugin.Detector.
func (Env) Detect(context.Context, *plugin.Env) (bool, error) { return true, nil }

// Variables that belong to the machine, not the developer.
var skipVars = []string{"TEMP", "TMP", "ONEDRIVE", "ONEDRIVECONSUMER", "ONEDRIVECOMMERCIAL"}

// Collect implements plugin.Collector. Variables that look like credentials
// become secret items without their values.
func (Env) Collect(_ context.Context, env *plugin.Env) ([]manifest.Item, error) {
	vars, err := env.Platform.UserEnv()
	if err != nil {
		return nil, err
	}

	home := env.Home()

	var items []manifest.Item

	for _, v := range vars {
		if slices.Contains(skipVars, strings.ToUpper(v.Name)) {
			continue
		}

		if secrets.LooksSecret(v.Name, v.Value) {
			it := secretItem("env", "variable "+v.Name, "", "Looks like a credential, so Molt did not record its value. Set it yourself.")
			it.ID = manifest.ItemID(manifest.KindSecret, "env", v.Name)
			it.Attrs = map[string]string{"variable": v.Name}
			items = append(items, it)

			continue
		}

		value, expand := v.Value, v.Expand
		if pv, changed := portableWindowsValue(value, home); changed {
			value, expand = pv, true
		}

		attrs := map[string]string{"value": value}
		if expand {
			attrs["expand"] = "true"
		}

		items = append(items, manifest.Item{
			ID: manifest.ItemID(manifest.KindEnv, "env", v.Name), Kind: manifest.KindEnv,
			Name: v.Name, Plugin: "env", Include: true, Attrs: attrs,
		})
	}

	entries, err := env.Platform.PathEntries()
	if err != nil {
		return items, err
	}

	for _, e := range entries {
		if e.Scope != "user" {
			continue
		}

		dir, _ := portableWindowsValue(e.Dir, home)
		items = append(items, manifest.Item{
			ID: manifest.ItemID(manifest.KindEnv, "env", "PATH="+strings.ToLower(dir)), Kind: manifest.KindEnv,
			Name: "PATH " + dir, Plugin: "env", Include: true,
			Attrs: map[string]string{"path": dir},
		})
	}

	return items, nil
}

// Plan implements plugin.Planner.
func (Env) Plan(_ context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	current := map[string]string{}

	if vars, err := env.Platform.UserEnv(); err == nil {
		for _, v := range vars {
			current[strings.ToUpper(v.Name)] = v.Value
		}
	}

	paths, _ := env.Platform.PathEntries()
	goos := env.Platform.OS()

	var out []pluginapi.Action

	for _, it := range items {
		switch {
		case it.Kind == manifest.KindSecret:
			a := secretAction(env, "env", it)
			if name := it.Attrs["variable"]; name != "" {
				a.Description = fmt.Sprintf("Set the variable %s yourself", name)
				if _, ok := current[strings.ToUpper(name)]; ok {
					a.Status, a.Reason = pluginapi.StatusSatisfied, "already set"
				}
			}

			out = append(out, a)
		case it.Attrs["path"] != "":
			dir := it.Attrs["path"]

			a := pluginapi.Action{
				Plugin: "env", ItemID: it.ID, Type: pluginapi.ActionPath, Status: pluginapi.StatusPending,
				Description: "Add " + dir + " to your PATH", Value: dir,
			}
			if hasPath(goos, paths, env.Platform.ExpandVars(dir)) {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already on PATH"
			}

			out = append(out, a)
		default:
			value := it.Attrs["value"]

			a := pluginapi.Action{
				Plugin: "env", ItemID: it.ID, Type: pluginapi.ActionEnv, Status: pluginapi.StatusPending,
				Description: fmt.Sprintf("Set %s=%s", it.Name, value),
				Name:        it.Name, Value: value, Expand: it.Attrs["expand"] == "true",
			}
			if cur, ok := current[strings.ToUpper(it.Name)]; ok && cur == value {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already set"
			}

			out = append(out, a)
		}
	}

	return out, nil
}

func hasPath(goos string, entries []platform.PathEntry, dir string) bool {
	return slices.ContainsFunc(entries, func(e platform.PathEntry) bool { return platform.SamePath(goos, e.Expanded, dir) })
}
