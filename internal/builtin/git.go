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

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Git carries global Git configuration, one item per key, so each setting
// can be reviewed and left behind on its own.
type Git struct{}

// Info implements plugin.Plugin.
func (Git) Info() pluginapi.Info {
	return info("git", "Global Git configuration", 40, nil, capsAll...)
}

// Detect implements plugin.Detector.
func (Git) Detect(_ context.Context, env *plugin.Env) (bool, error) { return env.Has("git"), nil }

// readGitConfig returns key to values, keys in first seen order.
func readGitConfig(ctx context.Context, env *plugin.Env) (map[string][]string, []string, error) {
	res, err := env.Runner.Run(ctx, "git", "config", "--global", "--list")
	if err != nil {
		// Exit code 1 with no output means there is no global config yet.
		if len(res.Stdout) == 0 {
			return map[string][]string{}, nil, nil
		}

		return nil, nil, err
	}

	values := map[string][]string{}

	var order []string

	for _, line := range strings.Split(strings.ReplaceAll(string(res.Stdout), "\r\n", "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			continue
		}

		if _, seen := values[key]; !seen {
			order = append(order, key)
		}

		values[key] = append(values[key], value)
	}

	return values, order, nil
}

// Collect implements plugin.Collector.
func (Git) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	values, order, err := readGitConfig(ctx, env)
	if err != nil {
		return nil, err
	}

	home := env.Home()

	var items []manifest.Item

	for _, key := range order {
		vals := values[key]
		if slices.ContainsFunc(vals, func(v string) bool { return secrets.LooksSecret(key, v) }) {
			items = append(items, secretItem("git", "git config "+key, "", "Looks like a credential, so Molt did not record it. Set it yourself."))
			items[len(items)-1].ID = manifest.ItemID(manifest.KindSecret, "git", key)

			continue
		}

		for i, v := range vals {
			vals[i] = portableGitValue(v, home)
		}

		attrs := map[string]string{"key": key, "value": strings.Join(vals, "\n")}
		if len(vals) > 1 {
			attrs["multi"] = "true"
		}

		if gitOSSpecific(key, vals) {
			attrs["os"] = env.Platform.OS()
		}

		items = append(items, manifest.Item{
			ID: manifest.ItemID(manifest.KindConfig, "git", key), Kind: manifest.KindConfig,
			Name: key, Plugin: "git", Include: true, Attrs: attrs,
		})
	}

	return items, nil
}

// portableGitValue rewrites paths under the home directory to "~/...",
// which Git expands for path settings such as core.excludesFile.
func portableGitValue(v, home string) string {
	h := strings.ReplaceAll(home, `\`, "/")

	nv := strings.ReplaceAll(v, `\`, "/")
	if h != "" && len(nv) > len(h) && strings.EqualFold(nv[:len(h)], h) && nv[len(h)] == '/' {
		return "~" + nv[len(h):]
	}

	return v
}

// Plan implements plugin.Planner. Multi-valued keys are added value by value
// with --add, so existing values on the new machine are kept.
func (Git) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	current := map[string][]string{}

	if env.Has("git") {
		if v, _, err := readGitConfig(ctx, env); err == nil {
			current = v
		}
	}

	var out []pluginapi.Action

	for _, it := range items {
		if it.Kind == manifest.KindSecret {
			out = append(out, secretAction(env, "git", it))

			continue
		}

		key := it.Attrs["key"]

		vals := strings.Split(it.Attrs["value"], "\n")
		if it.Attrs["multi"] != "true" {
			a := gitAction(it, key, vals[0], false)
			if cur := current[key]; len(cur) == 1 && cur[0] == vals[0] {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already set"
			}

			out = append(out, a)

			continue
		}

		for _, v := range vals {
			a := gitAction(it, key, v, true)
			if slices.Contains(current[key], v) {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already set"
			}

			out = append(out, a)
		}
	}

	return out, nil
}

func gitAction(it manifest.Item, key, value string, add bool) pluginapi.Action {
	cmd := []string{"git", "config", "--global"}
	if add {
		cmd = append(cmd, "--add")
	}

	cmd = append(cmd, key, value)

	return pluginapi.Action{
		Plugin: "git", ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
		Description: fmt.Sprintf("Set git %s = %s", key, value),
		Command:     cmd, Requires: []string{"git"},
	}
}

// osSpecificGitKeys hold values that depend on the operating system: line
// ending conversion, the credential store, and file mode tracking.
var osSpecificGitKeys = []string{"core.autocrlf", "core.filemode", "core.symlinks", "credential.helper", "core.fscache", "core.longpaths"}

// gitOSSpecific reports whether a setting belongs to this operating system:
// a key that differs by system, or a value naming an absolute program path
// such as C:/Program Files/... or /usr/bin/... A move to another operating
// system turns such settings into manual steps.
func gitOSSpecific(key string, vals []string) bool {
	if slices.Contains(osSpecificGitKeys, strings.ToLower(key)) {
		return true
	}

	return slices.ContainsFunc(vals, func(v string) bool {
		v = strings.Trim(v, `"' `)

		return windowsDrive.MatchString(v) || strings.HasPrefix(v, "/")
	})
}
