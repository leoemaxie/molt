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
	"path/filepath"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Shell carries shell profiles and terminal settings.
type Shell struct{}

// Info implements plugin.Plugin.
func (Shell) Info() pluginapi.Info {
	return info("shell", "Shell profiles and terminal settings", 45, nil, capsAll...)
}

type shellFile struct {
	display string
	path    string // absolute
	only    string // GOOS the file means something on; empty for any
}

func shellFiles(env *plugin.Env) []shellFile {
	home := env.Home()
	at := func(rel ...string) string { return filepath.Join(append([]string{home}, rel...)...) }

	common := []shellFile{
		{"Starship prompt", at(".config", "starship.toml"), ""},
	}
	if env.Platform.OS() == "windows" {
		return append(common,
			shellFile{"PowerShell profile", at("Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"), "windows"},
			shellFile{"Windows PowerShell profile", at("Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"), "windows"},
			shellFile{"Windows Terminal settings", filepath.Join(env.Platform.LocalDataDir(), "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json"), "windows"},
			shellFile{"WSL settings", at(".wslconfig"), "windows"},
		)
	}

	return append(common,
		shellFile{"bash profile", at(".bashrc"), ""},
		shellFile{"bash login profile", at(".bash_profile"), ""},
		shellFile{"login profile", at(".profile"), ""},
		shellFile{"zsh profile", at(".zshrc"), ""},
		shellFile{"zsh login profile", at(".zprofile"), ""},
		shellFile{"fish config", at(".config", "fish", "config.fish"), ""},
		shellFile{"tmux config", at(".tmux.conf"), ""},
		shellFile{"Vim config", at(".vimrc"), ""},
		shellFile{"readline config", at(".inputrc"), ""},
	)
}

// Detect implements plugin.Detector.
func (Shell) Detect(_ context.Context, env *plugin.Env) (bool, error) {
	for _, f := range shellFiles(env) {
		if fsutil.Exists(f.path) {
			return true, nil
		}
	}

	return false, nil
}

// Collect implements plugin.Collector.
func (Shell) Collect(_ context.Context, env *plugin.Env) ([]manifest.Item, error) {
	var (
		items []manifest.Item
		errs  []error
	)

	for _, f := range shellFiles(env) {
		if !fsutil.Exists(f.path) {
			continue
		}

		rel, err := filepath.Rel(env.Home(), f.path)
		if err != nil || !filepath.IsLocal(rel) {
			rel = filepath.Base(f.path)
		}

		it, err := captureItem(env, "shell", f.display, rel, f.path)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		if f.only != "" {
			it = onlyOn(it, f.only)
		}

		items = append(items, it)
	}

	return items, errors.Join(errs...)
}

// Plan implements plugin.Planner.
func (Shell) Plan(_ context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	return fileActions(env, "shell", items), nil
}
