/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"path/filepath"
	"strings"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Fake is an in-memory Platform for tests.
type Fake struct {
	GOOS     string
	HomeDir  string
	Env      []EnvVar
	Path     []PathEntry
	Elevated bool
	Boot     map[string][]pluginapi.Action
	// Sudo, when set, prefixes elevated commands the way a Unix adapter does.
	Sudo     string
	Finished int // FinishApply calls
}

// NewFake returns a Fake rooted at home.
func NewFake(goos, home string) *Fake {
	return &Fake{GOOS: goos, HomeDir: home, Boot: map[string][]pluginapi.Action{}}
}

func (f *Fake) OS() string           { return f.GOOS }
func (f *Fake) Arch() string         { return "amd64" }
func (f *Fake) Home() string         { return f.HomeDir }
func (f *Fake) ConfigDir() string    { return filepath.Join(f.HomeDir, ".config") }
func (f *Fake) LocalDataDir() string { return filepath.Join(f.HomeDir, ".local", "share") }
func (f *Fake) StateDir() string     { return filepath.Join(f.HomeDir, ".local", "state", "molt") }
func (f *Fake) PluginDirs() []string {
	return []string{filepath.Join(f.ConfigDir(), "molt", "plugins")}
}
func (f *Fake) UserEnv() ([]EnvVar, error) {
	return append([]EnvVar(nil), f.Env...), nil
}
func (f *Fake) PathEntries() ([]PathEntry, error) {
	return append([]PathEntry(nil), f.Path...), nil
}
func (f *Fake) RefreshPath() error               { return nil }
func (f *Fake) ExpandVars(s string) string       { return s }
func (f *Fake) Executables(name string) []string { return []string{name} }
func (f *Fake) IsElevated() bool                 { return f.Elevated }

// FinishApply counts calls.
func (f *Fake) FinishApply() error {
	f.Finished++

	return nil
}

// ElevateCommand prefixes Sudo, when set, unless the fake is elevated.
func (f *Fake) ElevateCommand(cmd []string) []string {
	if f.Sudo == "" || f.Elevated {
		return cmd
	}

	return append([]string{f.Sudo}, cmd...)
}

func (f *Fake) SetUserEnv(v EnvVar) error {
	for i := range f.Env {
		if strings.EqualFold(f.Env[i].Name, v.Name) {
			f.Env[i] = v

			return nil
		}
	}

	f.Env = append(f.Env, v)

	return nil
}

func (f *Fake) AddUserPath(dir string) error {
	for _, p := range f.Path {
		if SamePath(f.GOOS, p.Dir, dir) {
			return nil
		}
	}

	f.Path = append(f.Path, PathEntry{Dir: dir, Expanded: dir, Scope: "user"})

	return nil
}

func (f *Fake) Bootstrap(command string) ([]pluginapi.Action, bool) {
	a, ok := f.Boot[command]

	return a, ok
}
