/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package plugin

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
)

// Source says where a plugin came from.
type Source string

// Plugin sources.
const (
	SourceBuiltin     Source = "builtin"
	SourceDeclarative Source = "declarative"
	SourceExec        Source = "exec"
)

// Entry is a registered plugin.
type Entry struct {
	Plugin Plugin
	Source Source
	Path   string // file the plugin was loaded from; empty for built in
}

// Registry holds loaded plugins by name.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]Entry
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{entries: map[string]Entry{}} }

// Add registers a plugin. A plugin with the same name replaces the earlier
// one, so a user plugin directory can override a bundled plugin; the
// replaced entry is returned.
func (r *Registry) Add(p Plugin, src Source, path string) (replaced *Entry, err error) {
	info := p.Info()
	if err := ValidateInfo(info); err != nil {
		return nil, fmt.Errorf("plugin %q: %w", info.Name, err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if old, ok := r.entries[info.Name]; ok {
		replaced = &old
	}

	r.entries[info.Name] = Entry{Plugin: p, Source: src, Path: path}

	return replaced, nil
}

// MustAdd registers a built in plugin and panics on invalid metadata, which
// is a programming error.
func (r *Registry) MustAdd(p Plugin) {
	if _, err := r.Add(p, SourceBuiltin, ""); err != nil {
		panic(err)
	}
}

// Get returns a plugin by name.
func (r *Registry) Get(name string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	e, ok := r.entries[name]

	return e, ok
}

// List returns all plugins ordered by priority, then name.
func (r *Registry) List() []Entry {
	r.mu.RLock()

	out := make([]Entry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e)
	}

	r.mu.RUnlock()
	slices.SortFunc(out, func(a, b Entry) int {
		ia, ib := a.Plugin.Info(), b.Plugin.Info()

		return cmp.Or(cmp.Compare(Priority(ia.Priority), Priority(ib.Priority)), cmp.Compare(ia.Name, ib.Name))
	})

	return out
}

// For returns plugins that support an OS, in plan order.
func (r *Registry) For(goos string) []Entry {
	var out []Entry

	for _, e := range r.List() {
		if e.Plugin.Info().Supports(goos) {
			out = append(out, e)
		}
	}

	return out
}

// Priority returns p, or the default 50 when unset.
func Priority(p int) int {
	if p == 0 {
		return 50
	}

	return p
}
