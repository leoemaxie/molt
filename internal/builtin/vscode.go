/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// VSCode carries Visual Studio Code extensions, settings, keybindings and
// snippets.
type VSCode struct{}

// Info implements plugin.Plugin.
func (VSCode) Info() pluginapi.Info {
	return info("vscode", "Visual Studio Code extensions, settings, keybindings and snippets", 60, nil, capsAll...)
}

func vscodeUserDir(env *plugin.Env) string {
	return filepath.Join(env.Platform.ConfigDir(), "Code", "User")
}

// Detect implements plugin.Detector.
func (VSCode) Detect(_ context.Context, env *plugin.Env) (bool, error) {
	return env.Has("code") || fsutil.IsDir(vscodeUserDir(env)), nil
}

func listExtensions(ctx context.Context, env *plugin.Env, versions bool) (map[string]string, []string, error) {
	args := []string{"--list-extensions"}
	if versions {
		args = append(args, "--show-versions")
	}

	res, err := env.Runner.Run(ctx, "code", args...)
	if err != nil {
		return nil, nil, err
	}

	out := map[string]string{}

	var order []string

	for _, line := range strings.Split(strings.ReplaceAll(string(res.Stdout), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, ".") {
			continue
		}

		id, ver, _ := strings.Cut(line, "@")
		id = strings.ToLower(id)
		out[id] = ver
		order = append(order, id)
	}

	return out, order, nil
}

// Collect implements plugin.Collector.
func (VSCode) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	var (
		items []manifest.Item
		errs  []error
	)

	if env.Has("code") {
		exts, order, err := listExtensions(ctx, env, true)
		if err != nil {
			errs = append(errs, err)
		}

		for _, id := range order {
			items = append(items, manifest.Item{
				ID: manifest.ItemID(manifest.KindExtension, "vscode", id), Kind: manifest.KindExtension,
				Name: id, Version: exts[id], Source: "marketplace", Plugin: "vscode", Include: true,
			})
		}
	}

	dir := vscodeUserDir(env)
	for _, f := range []string{"settings.json", "keybindings.json"} {
		if p := filepath.Join(dir, f); fsutil.Exists(p) {
			it, err := captureItem(env, "vscode", "VS Code "+strings.TrimSuffix(f, ".json"), f, p)
			if err != nil {
				errs = append(errs, err)

				continue
			}

			items = append(items, withBase(it, baseConfig, "Code/User/"+f))
		}
	}

	snippets, _ := os.ReadDir(filepath.Join(dir, "snippets"))
	for _, s := range snippets {
		if s.IsDir() {
			continue
		}

		it, err := captureItem(env, "vscode", "VS Code snippets "+s.Name(), "snippets/"+s.Name(), filepath.Join(dir, "snippets", s.Name()))
		if err != nil {
			errs = append(errs, err)

			continue
		}

		items = append(items, withBase(it, baseConfig, "Code/User/snippets/"+s.Name()))
	}

	return items, errors.Join(errs...)
}

// Plan implements plugin.Planner. Extensions install at their latest
// version, as the marketplace serves them.
func (VSCode) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	installed := map[string]string{}

	if env.Has("code") {
		if exts, _, err := listExtensions(ctx, env, false); err == nil {
			installed = exts
		}
	}

	var out []pluginapi.Action

	for _, it := range items {
		if it.Kind != manifest.KindExtension {
			continue
		}

		a := pluginapi.Action{
			Plugin: "vscode", ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: fmt.Sprintf("Install VS Code extension %s", it.Name),
			Command:     []string{"code", "--install-extension", it.Name}, Requires: []string{"code"},
		}
		if env.ExactVersions && it.Version != "" {
			a.Fallback = a.Command
			a.Command = []string{"code", "--install-extension", it.Name + "@" + it.Version}
			a.Description = fmt.Sprintf("Install VS Code extension %s %s (latest if that version is gone)", it.Name, it.Version)
		}

		if _, ok := installed[strings.ToLower(it.Name)]; ok {
			a.Status, a.Reason = pluginapi.StatusSatisfied, "already installed"
		}

		out = append(out, a)
	}

	return append(out, fileActions(env, "vscode", items)...), nil
}
