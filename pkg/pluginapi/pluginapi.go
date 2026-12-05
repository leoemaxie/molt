/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package pluginapi defines the contract between the Molt core and its
// plugins: plugin metadata, the actions a plugin proposes, the findings it
// reports, and the JSON protocol spoken by executable plugins.
//
// Plugins propose; the core executes. A plugin never changes the machine
// itself. It returns Actions, and the core shows them in a plan, asks for
// approval, runs them and records them in a journal.
package pluginapi

import (
	"slices"

	"github.com/leoemaxie/molt/pkg/manifest"
)

// APIVersion is the plugin API version this build of Molt speaks.
const APIVersion = 1

// Capability is something a plugin can do.
type Capability string

// Capabilities.
const (
	CapDetect  Capability = "detect"  // report whether the plugin is relevant on this machine
	CapCollect Capability = "collect" // return items found on this machine
	CapPlan    Capability = "plan"    // propose actions that recreate items on this machine
	CapDoctor  Capability = "doctor"  // report findings about this machine or a manifest
	CapShare   Capability = "share"   // offer folders, such as caches, for transfer over the local network
)

// Info describes a plugin.
type Info struct {
	Name         string       `json:"name" toml:"name"`
	Version      string       `json:"version" toml:"version"`
	API          int          `json:"api" toml:"api"`
	Description  string       `json:"description" toml:"description"`
	Homepage     string       `json:"homepage,omitempty" toml:"homepage,omitempty"`
	Platforms    []string     `json:"platforms,omitempty" toml:"platforms,omitempty"` // empty means every OS
	Capabilities []Capability `json:"capabilities" toml:"capabilities"`
	// Priority orders plugins in a plan: lower runs first. Package managers
	// and runtimes run before the tools that depend on them. Default 50.
	Priority int `json:"priority,omitempty" toml:"priority,omitempty"`
}

// Supports reports whether the plugin runs on the given OS (GOOS value).
func (i Info) Supports(goos string) bool {
	return len(i.Platforms) == 0 || slices.Contains(i.Platforms, goos)
}

// Has reports whether the plugin declares a capability.
func (i Info) Has(c Capability) bool { return slices.Contains(i.Capabilities, c) }

// ActionType says how the core carries out an action.
type ActionType string

// Action types.
const (
	ActionExec   ActionType = "exec"   // run Command
	ActionCopy   ActionType = "copy"   // copy Source (inside the bundle) to Target
	ActionEnv    ActionType = "env"    // set user environment variable Name to Value
	ActionPath   ActionType = "path"   // append Value to the user PATH
	ActionManual ActionType = "manual" // the user must do this; Molt only reminds
)

// ActionStatus is the planner's view of an action.
type ActionStatus string

// Action statuses.
const (
	StatusPending   ActionStatus = "pending"   // will run on apply
	StatusSatisfied ActionStatus = "satisfied" // already true on this machine
	StatusManual    ActionStatus = "manual"    // needs the user
)

// Action is one proposed change.
type Action struct {
	ID          string       `json:"id"`
	Plugin      string       `json:"plugin"`
	ItemID      string       `json:"item_id,omitempty"`
	Type        ActionType   `json:"type"`
	Status      ActionStatus `json:"status"`
	Description string       `json:"description"`
	Reason      string       `json:"reason,omitempty"`

	Command  []string `json:"command,omitempty"`  // exec
	Fallback []string `json:"fallback,omitempty"` // exec: run instead if Command fails, for example the latest version when an exact one is gone
	Source   string   `json:"source,omitempty"`   // copy: bundle-relative path, forward slashes
	Target   string   `json:"target,omitempty"`   // copy: destination; "~/" means the home directory
	Name     string   `json:"name,omitempty"`     // env: variable name
	Value    string   `json:"value,omitempty"`    // env, path
	Expand   bool     `json:"expand,omitempty"`   // env: value holds %VARS% to expand at use (Windows REG_EXPAND_SZ)

	Requires []string `json:"requires,omitempty"` // commands that must be on PATH first
	Provides []string `json:"provides,omitempty"` // commands this action makes available
	Elevated bool     `json:"elevated,omitempty"` // needs administrator rights
}

// Severity of a finding.
type Severity string

// Severities, from least to most serious.
const (
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// Rank orders severities: info 1, warning 2, error 3, unknown 0.
func (s Severity) Rank() int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityWarning:
		return 2
	case SeverityError:
		return 3
	}

	return 0
}

// Finding is one problem or observation reported by doctor.
type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail,omitempty"`
	Fix      string   `json:"fix,omitempty"`
	Plugin   string   `json:"plugin,omitempty"`
	ItemID   string   `json:"item_id,omitempty"`
	Location string   `json:"location,omitempty"`
}

// ShareSpec is a folder a plugin offers for transfer to a new machine. Path
// must be under the home folder and start with "~/". The core measures the
// folder and drops it when it is missing or empty.
type ShareSpec struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
}

// Platform tells an executable plugin where it is running.
type Platform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	Home string `json:"home"`
}

// Capture asks the core to copy a configuration file into the bundle for one
// collected item. The core refuses files that hold secrets (the item then
// becomes a secret reminder) and files over 1 MiB. Executable plugins return
// captures beside their items, because only the core writes to a bundle.
type Capture struct {
	ItemID string `json:"item_id"`        // the collected item the file belongs to
	Path   string `json:"path"`           // the file on this machine; must start with "~/"
	Name   string `json:"name,omitempty"` // name inside the bundle; defaults to Path without "~/"
}

// Method names of the executable plugin protocol.
const (
	MethodDescribe = "describe"
	MethodDetect   = "detect"
	MethodCollect  = "collect"
	MethodPlan     = "plan"
	MethodDoctor   = "doctor"
	MethodShares   = "shares"
)

// Request is sent as JSON on an executable plugin's standard input. The
// plugin is started once per request with the method as its only argument.
type Request struct {
	API      int                `json:"api"`
	Method   string             `json:"method"`
	Platform Platform           `json:"platform"`
	Items    []manifest.Item    `json:"items,omitempty"`    // plan: the items to recreate
	Manifest *manifest.Manifest `json:"manifest,omitempty"` // doctor: the manifest under review
}

// Response is written as JSON to an executable plugin's standard output.
type Response struct {
	API      int             `json:"api"`
	Info     *Info           `json:"info,omitempty"`     // describe
	Detected *bool           `json:"detected,omitempty"` // detect
	Items    []manifest.Item `json:"items,omitempty"`    // collect
	Captures []Capture       `json:"captures,omitempty"` // collect: files to copy into the bundle
	Actions  []Action        `json:"actions,omitempty"`  // plan
	Findings []Finding       `json:"findings,omitempty"` // doctor
	Shares   []ShareSpec     `json:"shares,omitempty"`   // shares
	Error    string          `json:"error,omitempty"`
}
