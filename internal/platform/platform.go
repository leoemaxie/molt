/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package platform is the operating system adapter layer. The core never
// asks "is this Windows?"; it asks the Platform. Adding an operating system
// means adding one implementation of this interface.
package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// ErrUnsupported is returned by operations a platform cannot perform.
var ErrUnsupported = errors.ErrUnsupported

// EnvVar is a persistent user environment variable.
type EnvVar struct {
	Name   string
	Value  string // raw value; may hold %VARS% on Windows
	Expand bool   // Windows REG_EXPAND_SZ: expand %VARS% when read
}

// PathEntry is one directory on PATH.
type PathEntry struct {
	Dir      string // as stored, possibly with %VARS%
	Expanded string // with variables expanded
	Scope    string // "user", "system" or "process"
}

// Platform answers operating system specific questions.
type Platform interface {
	OS() string   // GOOS value
	Arch() string // GOARCH value
	Home() string
	// ConfigDir is where applications keep roaming settings:
	// %APPDATA%, ~/.config or ~/Library/Application Support.
	ConfigDir() string
	// LocalDataDir is where applications keep machine local data:
	// %LOCALAPPDATA% or ~/.local/share.
	LocalDataDir() string
	// StateDir is where Molt keeps journals and caches.
	StateDir() string
	// PluginDirs are searched for user installed plugins.
	PluginDirs() []string

	// UserEnv returns persistent user environment variables, excluding PATH.
	UserEnv() ([]EnvVar, error)
	// SetUserEnv sets a persistent user environment variable.
	SetUserEnv(v EnvVar) error
	// PathEntries returns PATH directories in lookup order.
	PathEntries() ([]PathEntry, error)
	// AddUserPath appends dir to the persistent user PATH if missing.
	AddUserPath(dir string) error
	// RefreshPath reloads PATH for the current process, so tools installed
	// by an earlier action are found by later ones.
	RefreshPath() error
	// ExpandVars expands environment variable references in s.
	ExpandVars(s string) string
	// Executables returns the file names a command may have on disk
	// (git, git.exe, git.cmd).
	Executables(name string) []string

	// Bootstrap returns the actions that install a prerequisite command
	// (mise, git, code) when a plan needs it and it is missing.
	Bootstrap(command string) ([]pluginapi.Action, bool)
	// IsElevated reports whether Molt runs with administrator rights.
	IsElevated() bool
	// ElevateCommand returns the command line that runs cmd with
	// administrator rights: sudo on Unix, unchanged on Windows, where
	// installers ask for elevation themselves.
	ElevateCommand(cmd []string) []string
}

// Finisher is implemented by platforms with work to do once an apply ends,
// such as making sure shell profiles still load the variables Molt set.
type Finisher interface {
	FinishApply() error
}

// Current returns the adapter for the running operating system.
func Current() Platform { return current() }

// base holds the parts every platform shares.
type base struct{}

func (base) OS() string   { return runtime.GOOS }
func (base) Arch() string { return runtime.GOARCH }

func (base) Home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}

	return h
}

func (b base) ConfigDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(b.Home(), ".config")
	}

	return d
}

// SplitPath splits a PATH value with the OS list separator and drops empty
// entries.
func SplitPath(v string) []string {
	var out []string

	for _, p := range filepath.SplitList(v) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}

// SamePath compares two directories the way the OS would: case insensitive
// on Windows and macOS, ignoring trailing separators.
func SamePath(goos, a, b string) bool {
	a = strings.TrimRight(filepath.Clean(a), `\/`)

	b = strings.TrimRight(filepath.Clean(b), `\/`)
	if goos == "windows" || goos == "darwin" {
		return strings.EqualFold(a, b)
	}

	return a == b
}
