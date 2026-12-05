//go:build darwin

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"path/filepath"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// current returns the macOS adapter. Applications keep data in
// ~/Library/Application Support; Homebrew installs almost everything else.
func current() Platform {
	appSupport := func(home string) string { return filepath.Join(home, "Library", "Application Support") }

	return posix{
		localData: appSupport,
		state:     func(home string) string { return filepath.Join(appSupport(home), "molt") },
		bootstrap: darwinBootstrap,
		installDirs: []string{
			"/opt/homebrew/bin", "/usr/local/bin", "$HOME/.local/bin", miseShims, "$HOME/.cargo/bin",
		},
	}
}

func darwinBootstrap(_ posix, command string) ([]pluginapi.Action, bool) {
	switch command {
	case "brew":
		return manualBrew(), true
	case "mise":
		return []pluginapi.Action{
			{
				Type:        pluginapi.ActionExec,
				Description: "Install mise with Homebrew (needed by later steps)",
				Command:     []string{"brew", "install", "mise"},
				Requires:    []string{"brew"},
				Provides:    []string{"mise"},
			},
			{Type: pluginapi.ActionPath, Description: "Add the mise shims folder to your PATH", Value: miseShims},
		}, true
	}

	return nil, false
}
