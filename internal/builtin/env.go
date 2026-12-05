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
	"regexp"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Env carries persistent user environment variables and user PATH entries.
// On Windows these live in the registry. On Unix they live in the env file
// Molt manages (see platform.posix); variables a person set in their own
// profiles travel with those files through the shell plugin.
//
// Values move between operating systems when they can: %USERPROFILE%\go
// becomes $HOME/go and back. A value that names a place only one system has,
// such as C:\Tools, becomes a manual step.
type Env struct{}

// Info implements plugin.Plugin.
func (Env) Info() pluginapi.Info {
	return info("env", "User environment variables and PATH entries", 5, nil, capsAll...)
}

// Detect implements plugin.Detector.
func (Env) Detect(context.Context, *plugin.Env) (bool, error) { return true, nil }

// Variables that belong to the machine, not the developer.
var skipVars = []string{"TEMP", "TMP", "ONEDRIVE", "ONEDRIVECONSUMER", "ONEDRIVECOMMERCIAL"}

// windowsOnlyVars name Windows tools' own bookkeeping; they travel between
// Windows machines but mean nothing elsewhere.
var windowsOnlyVars = []string{"CHOCOLATEYINSTALL", "CHOCOLATEYLASTPATHUPDATE", "CHOCOLATEYTOOLSLOCATION", "PSMODULEPATH", "POWERSHELL_DISTRIBUTION_CHANNEL"}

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
		if env.Platform.OS() == "windows" {
			if pv, changed := portableWindowsValue(value, home); changed {
				value, expand = pv, true
			}
		}

		attrs := map[string]string{"value": value}
		if expand {
			attrs["expand"] = "true"
		}

		if slices.Contains(windowsOnlyVars, strings.ToUpper(v.Name)) {
			attrs["os"] = "windows"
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

		dir := e.Dir
		if env.Platform.OS() == "windows" {
			dir, _ = portableWindowsValue(e.Dir, home)
		}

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
			dir, ok := portableEnvValue(it.Attrs["path"], goos)
			if !ok {
				out = append(out, otherOSAction(it, "folder "+it.Attrs["path"]))

				continue
			}

			a := pluginapi.Action{
				Plugin: "env", ItemID: it.ID, Type: pluginapi.ActionPath, Status: pluginapi.StatusPending,
				Description: "Add " + dir + " to your PATH", Value: dir,
			}
			if hasPath(goos, paths, env.Platform.ExpandVars(dir)) {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already on PATH"
			}

			out = append(out, a)
		default:
			value, ok := portableEnvValue(it.Attrs["value"], goos)
			if goos != "windows" && slices.Contains(windowsOnlyVars, strings.ToUpper(it.Name)) {
				ok = false // bundles scanned before the os mark existed
			}

			if !ok {
				out = append(out, otherOSAction(it, "value "+it.Attrs["value"]))

				continue
			}

			a := pluginapi.Action{
				Plugin: "env", ItemID: it.ID, Type: pluginapi.ActionEnv, Status: pluginapi.StatusPending,
				Description: fmt.Sprintf("Set %s=%s", it.Name, value),
				Name:        it.Name, Value: value, Expand: it.Attrs["expand"] == "true" || value != it.Attrs["value"],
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

var (
	windowsDrive = regexp.MustCompile(`(?i)(^|[;=\s"])[a-z]:[\\/]`)
	windowsVar   = regexp.MustCompile(`%[^%;\\/]+%`)
	// windowsPlaces are parts of a path that exist only on Windows, even
	// under the home folder.
	windowsPlaces = regexp.MustCompile(`(?i)(^|[\\/])(AppData|Documents[\\/]WindowsPowerShell)([\\/]|$)|\.(exe|cmd|bat|ps1|dll)$`)
	posixVar      = regexp.MustCompile(`\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)
	posixAbsolute = regexp.MustCompile(`(^|[:=\s"])/[A-Za-z]`)
)

// portableEnvValue rewrites a value recorded on one operating system for
// goos. The home folder translates both ways (%USERPROFILE% and $HOME);
// anything else that only one system has makes the value unportable.
func portableEnvValue(v, goos string) (string, bool) {
	fromWindows := windowsVar.MatchString(v) || windowsDrive.MatchString(v)
	fromPosix := posixVar.MatchString(v) || posixAbsolute.MatchString(v) || strings.HasPrefix(v, "~/")

	switch {
	case goos == "windows" && fromPosix && !fromWindows:
		out := strings.NewReplacer("${HOME}", homeVar, "$HOME", homeVar, "~/", homeVar+"/").Replace(v)
		if posixVar.MatchString(out) || posixAbsolute.MatchString(out) {
			return v, false
		}

		return strings.ReplaceAll(out, "/", `\`), true
	case goos != "windows" && fromWindows:
		out := strings.ReplaceAll(v, homeVar, "$HOME")
		if windowsVar.MatchString(out) || windowsDrive.MatchString(out) || windowsPlaces.MatchString(out) {
			return v, false
		}

		return strings.ReplaceAll(out, `\`, "/"), true
	}

	return v, true
}

// otherOSAction asks the person to set up a value that names a place on
// another operating system.
func otherOSAction(it manifest.Item, what string) pluginapi.Action {
	return pluginapi.Action{
		Plugin: "env", ItemID: it.ID, Type: pluginapi.ActionManual, Status: pluginapi.StatusManual,
		Description: fmt.Sprintf("Set up %s yourself if you need it here", it.Name),
		Reason:      what + " belongs to the old computer's operating system",
	}
}
