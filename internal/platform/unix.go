//go:build !windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"os"
	"path/filepath"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// unix is the Linux and macOS adapter. It supports scanning only; it cannot
// yet set persistent environment variables or PATH entries.
type unix struct{ base }

func current() Platform { return unix{} }

func (u unix) LocalDataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	return filepath.Join(u.Home(), ".local", "share")
}

func (u unix) StateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "molt")
	}
	return filepath.Join(u.Home(), ".local", "state", "molt")
}

func (u unix) PluginDirs() []string {
	return []string{filepath.Join(u.ConfigDir(), "molt", "plugins")}
}

// UserEnv returns nothing: Unix shells keep variables in profile scripts,
// which the shell plugin captures as files.
func (unix) UserEnv() ([]EnvVar, error)    { return nil, nil }
func (unix) SetUserEnv(EnvVar) error       { return ErrUnsupported }
func (unix) AddUserPath(string) error      { return ErrUnsupported }
func (unix) RefreshPath() error            { return nil }
func (unix) ExpandVars(s string) string    { return os.ExpandEnv(s) }
func (unix) Executables(n string) []string { return []string{n} }
func (unix) IsElevated() bool              { return os.Geteuid() == 0 }

func (unix) PathEntries() ([]PathEntry, error) {
	var out []PathEntry
	for _, d := range SplitPath(os.Getenv("PATH")) {
		out = append(out, PathEntry{Dir: d, Expanded: os.ExpandEnv(d), Scope: "process"})
	}
	return out, nil
}

func (unix) Bootstrap(command string) ([]pluginapi.Action, bool) {
	switch command {
	case "mise":
		return []pluginapi.Action{{
			Type:        pluginapi.ActionManual,
			Description: "Install mise (https://mise.jdx.dev/getting-started.html), then run molt apply again",
			Provides:    []string{"mise"},
		}}, true
	}
	return nil, false
}
