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
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// posix is the shared adapter for Linux, macOS and other Unix systems. A
// new Unix system is a posix value with its own directories and bootstrap
// rules; see linux.go and darwin.go.
//
// Unix keeps persistent variables in shell profiles. Molt writes the ones it
// sets to one file it owns, env.sh (see EnvFile), and adds one line that
// sources it to each shell profile, so a change never edits a profile the
// person wrote beyond that line.
type posix struct {
	base

	// localData and state override the XDG defaults, for macOS.
	localData func(home string) string
	state     func(home string) string
	// bootstrap installs commands a plan needs. Returning false lets the
	// planner find the command in the package catalog instead.
	bootstrap func(p posix, command string) ([]pluginapi.Action, bool)
	// installDirs are folders package managers and installers put commands
	// in. RefreshPath adds the ones that exist, so a tool installed by an
	// earlier action is found by later ones in the same run.
	installDirs []string
}

func (p posix) LocalDataDir() string {
	if p.localData != nil {
		return p.localData(p.Home())
	}

	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}

	return filepath.Join(p.Home(), ".local", "share")
}

func (p posix) StateDir() string {
	if p.state != nil {
		return p.state(p.Home())
	}

	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "molt")
	}

	return filepath.Join(p.Home(), ".local", "state", "molt")
}

// xdgConfig is ~/.config or $XDG_CONFIG_HOME on every Unix, including
// macOS, where command line tools follow it too.
func (p posix) xdgConfig() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return d
	}

	return filepath.Join(p.Home(), ".config")
}

func (p posix) PluginDirs() []string {
	dirs := []string{filepath.Join(p.ConfigDir(), "molt", "plugins")}
	if x := filepath.Join(p.xdgConfig(), "molt", "plugins"); x != dirs[0] {
		dirs = append(dirs, x)
	}

	return dirs
}

// EnvFile is the file Molt keeps persistent variables and PATH entries in.
func (p posix) EnvFile() string { return filepath.Join(p.xdgConfig(), "molt", "env.sh") }

func (p posix) Executables(n string) []string { return []string{n} }
func (posix) IsElevated() bool                { return os.Geteuid() == 0 }

// ElevateCommand runs cmd through sudo (or doas) unless Molt already runs as
// root. Without either, the command runs as is and fails with the package
// manager's own message.
func (p posix) ElevateCommand(cmd []string) []string {
	if p.IsElevated() || len(cmd) == 0 {
		return cmd
	}

	// Without a terminal nobody can type a password, so fail at once
	// instead of waiting; "molt apply" asks for it before it starts.
	if _, err := exec.LookPath("sudo"); err == nil {
		if interactive() {
			return append([]string{"sudo"}, cmd...)
		}

		return append([]string{"sudo", "-n"}, cmd...)
	}

	if _, err := exec.LookPath("doas"); err == nil {
		if interactive() {
			return append([]string{"doas"}, cmd...)
		}

		return append([]string{"doas", "-n"}, cmd...)
	}

	return cmd
}

// interactive reports whether standard input is a terminal.
func interactive() bool {
	fi, err := os.Stdin.Stat()

	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// ExpandVars expands $VAR, ${VAR} and a leading "~/".
func (p posix) ExpandVars(s string) string {
	if rest, ok := strings.CutPrefix(s, "~/"); ok {
		s = filepath.Join(p.Home(), rest)
	}

	return os.ExpandEnv(s)
}

// UserEnv returns the variables in the Molt env file. Variables set in
// profiles the person wrote travel with those files (the shell plugin).
func (p posix) UserEnv() ([]EnvVar, error) {
	f, err := readEnvFile(p.EnvFile())
	if err != nil {
		return nil, err
	}

	return f.vars, nil
}

func (p posix) SetUserEnv(v EnvVar) error {
	f, err := readEnvFile(p.EnvFile())
	if err != nil {
		return err
	}

	f.set(v)

	if err := f.write(p.EnvFile()); err != nil {
		return err
	}

	_ = os.Setenv(v.Name, p.ExpandVars(v.Value))

	return p.ensureSourced()
}

func (p posix) AddUserPath(dir string) error {
	f, err := readEnvFile(p.EnvFile())
	if err != nil {
		return err
	}

	if !f.addPath(dir) {
		return nil
	}

	if err := f.write(p.EnvFile()); err != nil {
		return err
	}

	return p.ensureSourced()
}

// PathEntries lists the Molt env file's PATH entries (scope "user") and
// then the rest of the process PATH (scope "process").
func (p posix) PathEntries() ([]PathEntry, error) {
	f, err := readEnvFile(p.EnvFile())
	if err != nil {
		return nil, err
	}

	var out []PathEntry
	for _, d := range f.paths {
		out = append(out, PathEntry{Dir: d, Expanded: p.ExpandVars(d), Scope: "user"})
	}

	for _, d := range SplitPath(os.Getenv("PATH")) {
		if !slices.ContainsFunc(out, func(e PathEntry) bool { return e.Expanded == d }) {
			out = append(out, PathEntry{Dir: d, Expanded: d, Scope: "process"})
		}
	}

	return out, nil
}

// RefreshPath puts the env file's entries and existing install folders in
// front of the process PATH.
func (p posix) RefreshPath() error {
	f, err := readEnvFile(p.EnvFile())
	if err != nil {
		return err
	}

	var front []string
	for _, d := range f.paths {
		front = append(front, p.ExpandVars(d))
	}

	for _, d := range p.installDirs {
		if d = p.ExpandVars(d); isDir(d) {
			front = append(front, d)
		}
	}

	current := SplitPath(os.Getenv("PATH"))
	merged := make([]string, 0, len(front)+len(current))

	for _, d := range append(front, current...) {
		if !slices.Contains(merged, d) {
			merged = append(merged, d)
		}
	}

	return os.Setenv("PATH", strings.Join(merged, string(os.PathListSeparator)))
}

// FinishApply makes sure the env file is still sourced after an apply, in
// case a profile copied from the old machine replaced one Molt had edited.
func (p posix) FinishApply() error {
	if _, err := os.Stat(p.EnvFile()); err != nil {
		return nil //nolint:nilerr // no env file means nothing to source
	}

	return p.ensureSourced()
}

func (p posix) Bootstrap(command string) ([]pluginapi.Action, bool) {
	if p.bootstrap == nil {
		return nil, false
	}

	return p.bootstrap(p, command)
}

// sourceMarker ends the one line Molt adds to a shell profile.
const sourceMarker = "# added by molt"

// ensureSourced adds a line that sources the env file to ~/.profile, which
// login shells read, and to the interactive profiles of bash and zsh when
// they exist or are the person's shell.
func (p posix) ensureSourced() error {
	home := p.Home()

	ref := p.EnvFile()
	if rel, err := filepath.Rel(home, ref); err == nil && filepath.IsLocal(rel) {
		ref = "$HOME/" + filepath.ToSlash(rel)
	}

	line := `[ -f "` + ref + `" ] && . "` + ref + `" ` + sourceMarker

	shell := filepath.Base(os.Getenv("SHELL"))
	targets := []string{".profile"}

	for _, t := range []struct{ file, shell string }{{".bashrc", "bash"}, {".zshrc", "zsh"}} {
		if shell == t.shell || isFile(filepath.Join(home, t.file)) {
			targets = append(targets, t.file)
		}
	}

	for _, t := range targets {
		if err := appendLineOnce(filepath.Join(home, t), line); err != nil {
			return err
		}
	}

	return nil
}

func appendLineOnce(path, line string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	if strings.Contains(string(data), sourceMarker) {
		return nil
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	prefix := ""
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		prefix = "\n"
	}

	_, err = f.WriteString(prefix + "\n" + line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}

func isDir(p string) bool {
	fi, err := os.Stat(p)

	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)

	return err == nil && fi.Mode().IsRegular()
}

// miseShims is where mise puts the commands of the runtimes it installs.
const miseShims = "$HOME/.local/share/mise/shims"

// manualBrew asks the person to install Homebrew, whose installer needs
// their password and confirmation.
func manualBrew() []pluginapi.Action {
	return []pluginapi.Action{{
		Type:        pluginapi.ActionManual,
		Description: "Install Homebrew from https://brew.sh (one command in a terminal), then run molt apply again",
		Provides:    []string{"brew"},
	}}
}
