//go:build linux

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import "github.com/leoemaxie/molt/pkg/pluginapi"

// current returns the Linux adapter: XDG folders, and installers for the
// tools a plan may need that no distribution packages reliably.
func current() Platform {
	return posix{
		bootstrap: linuxBootstrap,
		installDirs: []string{
			"$HOME/.local/bin", miseShims, "$HOME/.cargo/bin",
			"/home/linuxbrew/.linuxbrew/bin", "$HOME/.linuxbrew/bin",
			"/var/lib/flatpak/exports/bin", "$HOME/.local/share/flatpak/exports/bin", "/snap/bin",
		},
	}
}

func linuxBootstrap(_ posix, command string) ([]pluginapi.Action, bool) {
	switch command {
	case "mise":
		// The official installer puts mise in ~/.local/bin for this user.
		return []pluginapi.Action{
			{
				Type:        pluginapi.ActionExec,
				Description: "Install mise for your user from https://mise.run (needed by later steps)",
				Command:     []string{"sh", "-c", "curl -fsSL https://mise.run | sh"},
				Requires:    []string{"curl"},
				Provides:    []string{"mise"},
			},
			{Type: pluginapi.ActionPath, Description: "Add ~/.local/bin to your PATH", Value: "$HOME/.local/bin"},
			{Type: pluginapi.ActionPath, Description: "Add the mise shims folder to your PATH", Value: miseShims},
		}, true
	case "brew":
		return manualBrew(), true
	}

	return nil, false
}
