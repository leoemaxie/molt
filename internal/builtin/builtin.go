/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package builtin holds the core pack: plugins compiled into the Molt binary
// because a fresh machine needs them before anything can be downloaded.
// Everything language specific lives in declarative or executable plugins.
package builtin

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Version is the version of every core pack plugin; they ship with Molt.
const Version = "0.1.0"

// Register adds the core pack to a registry.
func Register(r *plugin.Registry) {
	r.MustAdd(Winget{})
	r.MustAdd(Scoop{})
	r.MustAdd(Env{})
	r.MustAdd(Git{})
	r.MustAdd(SSH{})
	r.MustAdd(VSCode{})
	r.MustAdd(Shell{})
	r.MustAdd(Repos{})
}

func info(name, desc string, priority int, platforms []string, caps ...pluginapi.Capability) pluginapi.Info {
	return pluginapi.Info{
		Name:         name,
		Version:      Version,
		API:          pluginapi.APIVersion,
		Description:  desc,
		Platforms:    platforms,
		Priority:     priority,
		Capabilities: caps,
	}
}

var (
	capsAll  = []pluginapi.Capability{pluginapi.CapDetect, pluginapi.CapCollect, pluginapi.CapPlan}
	windowsO = []string{"windows"}
)

// captureItem captures a config file into the bundle. A file holding
// secrets becomes a secret item that only records its location.
func captureItem(env *plugin.Env, pluginName, display, captureName, src string) (manifest.Item, error) {
	target := fsutil.ContractHome(src, env.Home())
	a, err := env.Capture(pluginName, captureName, src)

	var se *plugin.SecretsError
	switch {
	case errors.As(err, &se):
		return secretItem(pluginName, display, target, fmt.Sprintf("Holds %d suspected secret(s), so Molt did not copy it. Move it yourself.", len(se.Matches))), nil
	case errors.Is(err, plugin.ErrTooLarge):
		return manifest.Item{}, fmt.Errorf("%s: %w", src, err)
	case err != nil:
		return manifest.Item{}, err
	}

	return manifest.Item{
		ID:       manifest.ItemID(manifest.KindConfig, pluginName, target),
		Kind:     manifest.KindConfig,
		Name:     display,
		Plugin:   pluginName,
		Include:  true,
		Attrs:    map[string]string{"target": target},
		Artifact: a,
	}, nil
}

func secretItem(pluginName, display, location, note string) manifest.Item {
	return manifest.Item{
		ID:      manifest.ItemID(manifest.KindSecret, pluginName, location),
		Kind:    manifest.KindSecret,
		Name:    display,
		Plugin:  pluginName,
		Include: true,
		Note:    note,
		Attrs:   map[string]string{"location": location},
	}
}

// fileActions plans the config and secret items shared by plugins that
// capture files: config items become copies, secrets become reminders.
func fileActions(env *plugin.Env, pluginName string, items []manifest.Item) []pluginapi.Action {
	var out []pluginapi.Action

	for _, it := range items {
		switch {
		case it.Kind == manifest.KindConfig && it.Artifact != nil && it.Attrs["target"] != "":
			src := env.BundlePath(it.Artifact.Path)
			target := localTarget(env, it)
			dst := fsutil.ExpandHome(target, env.Home())
			a := pluginapi.Action{
				Plugin: pluginName, ItemID: it.ID, Type: pluginapi.ActionCopy, Status: pluginapi.StatusPending,
				Description: fmt.Sprintf("Copy %s to %s", it.Name, target),
				Source:      it.Artifact.Path, Target: target,
			}

			switch {
			case !fsutil.Exists(src):
				a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, "captured file is missing from the bundle"
			case fsutil.SameContent(src, dst):
				a.Status, a.Reason = pluginapi.StatusSatisfied, "identical file already in place"
			}

			out = append(out, a)
		case it.Kind == manifest.KindSecret:
			out = append(out, secretAction(env, pluginName, it))
		}
	}

	return out
}

// Places a captured file can be relative to, so it lands where the new
// machine's operating system keeps it.
const (
	baseConfig = "config" // Platform.ConfigDir: %APPDATA%, ~/.config, ~/Library/Application Support
)

// withBase records that a captured file lives at rel under base, so a move
// to another operating system puts it in that system's folder.
func withBase(it manifest.Item, base, rel string) manifest.Item {
	if it.Kind == manifest.KindConfig {
		it.Attrs["base"], it.Attrs["rel"] = base, rel
	}

	return it
}

// onlyOn marks an item as meaningful on one operating system only. The
// planner turns it into a manual step elsewhere.
func onlyOn(it manifest.Item, goos string) manifest.Item {
	if it.Attrs == nil {
		it.Attrs = map[string]string{}
	}

	it.Attrs["os"] = goos

	return it
}

// localTarget is where a captured file goes on this machine: its recorded
// "~/" target, or base/rel resolved for this operating system.
func localTarget(env *plugin.Env, it manifest.Item) string {
	if it.Attrs["base"] == baseConfig && it.Attrs["rel"] != "" {
		return fsutil.ContractHome(filepath.Join(env.Platform.ConfigDir(), filepath.FromSlash(it.Attrs["rel"])), env.Home())
	}

	return it.Attrs["target"]
}

func secretAction(env *plugin.Env, pluginName string, it manifest.Item) pluginapi.Action {
	loc := it.Attrs["location"]

	a := pluginapi.Action{
		Plugin: pluginName, ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
		Description: fmt.Sprintf("Move %s yourself", it.Name),
		Reason:      "Molt never copies secrets",
	}
	if loc != "" {
		a.Description = fmt.Sprintf("Move %s (%s) yourself", it.Name, loc)
		if strings.HasPrefix(loc, "~/") && fsutil.Exists(fsutil.ExpandHome(loc, env.Home())) {
			a.Status, a.Reason = pluginapi.StatusSatisfied, "already present"
		}
	}

	return a
}

// homeVar is the Windows variable that points at the home directory.
const homeVar = "%USERPROFILE%"

// portableWindowsValue rewrites a value that starts with the home directory
// to use %USERPROFILE%, so it works for a different user name.
func portableWindowsValue(v, home string) (string, bool) {
	if home == "" {
		return v, false
	}

	h := filepath.Clean(home)
	if len(v) >= len(h) && strings.EqualFold(v[:len(h)], h) && (len(v) == len(h) || v[len(h)] == '\\' || v[len(h)] == '/') {
		return homeVar + v[len(h):], true
	}

	return v, false
}
