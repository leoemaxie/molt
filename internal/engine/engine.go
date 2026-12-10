/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package engine implements Scan, Doctor, Plan and Apply. Every frontend (the
// CLI, the GUI and any program that embeds Molt) goes through it, so their
// behavior stays consistent.
package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/doctor"
	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/journal"
	"github.com/leoemaxie/molt/internal/peer"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/version"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// EventKind names a progress event.
type EventKind string

// Event kinds.
const (
	PluginStarted  EventKind = "plugin.started"
	PluginFinished EventKind = "plugin.finished"
	PluginFailed   EventKind = "plugin.failed"
	PluginSkipped  EventKind = "plugin.skipped"
	ActionStarted  EventKind = "action.started"
	ActionFinished EventKind = "action.finished"
)

// Event reports progress to a frontend.
type Event struct {
	Kind    EventKind              `json:"kind"`
	Plugin  string                 `json:"plugin,omitempty"`
	Items   int                    `json:"items,omitempty"`
	Error   string                 `json:"error,omitempty"`
	Index   int                    `json:"index,omitempty"`
	Total   int                    `json:"total,omitempty"`
	Action  *pluginapi.Action      `json:"action,omitempty"`
	Result  *executor.ActionResult `json:"result,omitempty"`
	Elapsed time.Duration          `json:"elapsed_ns,omitempty"`
}

// Engine ties plugins, the platform and the executor together.
type Engine struct {
	Registry *plugin.Registry
	Env      *plugin.Env
	// PluginTimeout bounds each plugin call during a scan. Default 2 minutes.
	PluginTimeout time.Duration
	// Observe receives progress events. Calls are serialized.
	Observe func(Event)

	mu sync.Mutex
}

func (e *Engine) emit(ev Event) {
	if e.Observe == nil {
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.Observe(ev)
}

func (e *Engine) log() *slog.Logger {
	if e.Env.Log != nil {
		return e.Env.Log
	}

	return slog.New(slog.DiscardHandler)
}

// ScanOptions control a scan.
type ScanOptions struct {
	Only []string // plugin names; empty means every relevant plugin
}

// ScanResult is a scan's manifest plus anything that went wrong.
type ScanResult struct {
	Manifest *manifest.Manifest `json:"manifest"`
	Warnings []string           `json:"warnings,omitempty"`
}

// Scan runs every relevant plugin in parallel and builds a manifest. Files
// are captured into Env.BundleDir when it is set. A failing plugin adds a
// warning; it never stops the scan.
func (e *Engine) Scan(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	pf := e.Env.Platform
	host, _ := os.Hostname()
	m := manifest.New(manifest.Machine{
		OS: pf.OS(), Arch: pf.Arch(), Hostname: host,
		ScannedAt: e.Env.Time().UTC().Truncate(time.Second), MoltVersion: version.String(),
	})
	timeout := cmp.Or(e.PluginTimeout, 2*time.Minute)

	type outcome struct {
		entry  plugin.Entry
		items  []manifest.Item
		shares []pluginapi.ShareSpec
		err    error
	}

	var (
		wg      sync.WaitGroup
		results = make(chan outcome)
		entries []plugin.Entry
	)

	for _, en := range e.Registry.For(pf.OS()) {
		if len(opts.Only) > 0 && !slices.Contains(opts.Only, en.Plugin.Info().Name) {
			continue
		}

		if _, ok := plugin.As[plugin.Collector](en.Plugin, pluginapi.CapCollect); ok {
			entries = append(entries, en)
		}
	}

	for _, en := range entries {
		wg.Add(1)
		go func(en plugin.Entry) {
			defer wg.Done()

			name := en.Plugin.Info().Name

			pctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			if d, ok := plugin.As[plugin.Detector](en.Plugin, pluginapi.CapDetect); ok {
				found, err := d.Detect(pctx, e.Env)
				if err != nil || !found {
					e.emit(Event{Kind: PluginSkipped, Plugin: name})

					results <- outcome{entry: en, err: err}

					return
				}
			}

			start := time.Now()

			e.emit(Event{Kind: PluginStarted, Plugin: name})
			c, _ := plugin.As[plugin.Collector](en.Plugin, pluginapi.CapCollect)

			items, err := c.Collect(pctx, e.Env)
			if errors.Is(pctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("timed out after %s", timeout)
			}

			ev := Event{Kind: PluginFinished, Plugin: name, Items: len(items), Elapsed: time.Since(start)}
			if err != nil {
				ev.Kind, ev.Error = PluginFailed, err.Error()
			}

			e.emit(ev)

			var shares []pluginapi.ShareSpec
			if sh, ok := plugin.As[plugin.Sharer](en.Plugin, pluginapi.CapShare); ok && ctx.Err() == nil {
				if shares, err = sh.Shares(pctx, e.Env); err != nil {
					results <- outcome{entry: en, items: items, err: fmt.Errorf("shares: %w", err)}

					return
				}
			}

			results <- outcome{entry: en, items: items, shares: shares, err: err}
		}(en)
	}

	go func() { wg.Wait(); close(results) }()

	res := &ScanResult{Manifest: m}
	seen := map[string]bool{}
	used := map[string]plugin.Entry{}

	for o := range results {
		info := o.entry.Plugin.Info()
		if o.err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("plugin %s: %v", info.Name, o.err))
			e.log().Warn("plugin failed", "plugin", info.Name, "err", o.err)
		}

		for _, sp := range o.shares {
			if sh, ok := e.measureShare(info.Name, sp); ok {
				if slices.ContainsFunc(m.Shares, func(x manifest.Share) bool { return x.Name == sh.Name }) {
					res.Warnings = append(res.Warnings, fmt.Sprintf("plugin %s: duplicate share %s dropped", info.Name, sh.Name))

					continue
				}

				m.Shares = append(m.Shares, sh)
			}
		}

		for _, it := range o.items {
			it.Plugin = info.Name // a plugin may only speak for itself
			if seen[it.ID] {
				res.Warnings = append(res.Warnings, fmt.Sprintf("plugin %s: duplicate item %s dropped", info.Name, it.ID))

				continue
			}

			seen[it.ID] = true
			m.Items = append(m.Items, it)
			used[info.Name] = o.entry
		}
	}

	for name, en := range used {
		m.Plugins = append(m.Plugins, manifest.PluginRef{Name: name, Version: en.Plugin.Info().Version, Source: string(en.Source)})
	}

	slices.Sort(res.Warnings)
	m.Normalize()

	if err := m.Validate(); err != nil {
		return res, err
	}

	return res, ctx.Err()
}

// Doctor reviews a manifest. Live checks (PATH, uncommitted work, key
// passphrases) run only when the manifest was scanned on this machine.
func (e *Engine) Doctor(ctx context.Context, m *manifest.Manifest, live bool) *doctor.Report {
	in := &doctor.Input{Manifest: m, Env: e.Env, Live: live}

	return doctor.Run(ctx, in, doctor.DefaultRules(), e.Registry.For(e.Env.Platform.OS()))
}

// Plan builds the plan for a manifest on this machine.
func (e *Engine) Plan(ctx context.Context, m *manifest.Manifest, opts planner.Options) (*planner.Plan, error) {
	return planner.Build(ctx, e.Registry, e.Env, m, opts)
}

// ApplyOptions control Apply.
type ApplyOptions struct {
	DryRun bool
	// JournalKey identifies the manifest, so each manifest resumes from its
	// own journal. Use JournalKeyFor.
	JournalKey string
	// Output, when set, receives each line a step's commands print while
	// they run. It may be called from several goroutines at once.
	Output func(actionID, stream, line string)
}

// JournalKeyFor derives a journal key from manifest bytes.
func JournalKeyFor(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])[:16]
}

// Apply runs a plan's pending actions.
func (e *Engine) Apply(ctx context.Context, plan *planner.Plan, opts ApplyOptions) (*executor.Result, error) {
	var j *journal.Journal

	if !opts.DryRun {
		key := cmp.Or(opts.JournalKey, "default")

		var err error

		j, err = journal.Open(filepath.Join(e.Env.Platform.StateDir(), "journal-"+key+".jsonl"))
		if err != nil {
			return nil, fmt.Errorf("open journal: %w", err)
		}
	}

	return executor.Run(ctx, e.Env, plan.Actions, executor.Options{
		DryRun:  opts.DryRun,
		Journal: j,
		Output:  opts.Output,
		Observe: func(ev executor.Event) {
			a := ev.Action

			out := Event{Kind: ActionStarted, Index: ev.Index, Total: ev.Total, Action: &a, Plugin: a.Plugin}
			if ev.Result != nil {
				out.Kind, out.Result = ActionFinished, ev.Result
			}

			e.emit(out)
		},
	})
}

// measureShare turns a plugin's offer into a manifest share. A folder that is
// missing, empty, or outside the home folder is not offered.
func (e *Engine) measureShare(pluginName string, sp pluginapi.ShareSpec) (manifest.Share, bool) {
	rest, ok := strings.CutPrefix(sp.Path, "~/")
	if !ok || rest == "" || !filepath.IsLocal(filepath.FromSlash(rest)) || sp.Name == "" {
		e.log().Warn("share ignored: path must be a folder under ~/", "plugin", pluginName, "path", sp.Path)

		return manifest.Share{}, false
	}

	dir := filepath.Join(e.Env.Home(), filepath.FromSlash(rest))

	files, size, err := peer.Measure(dir)
	if err != nil || files == 0 {
		return manifest.Share{}, false
	}

	return manifest.Share{Name: pluginName + "-" + sp.Name, Plugin: pluginName, Description: sp.Description, Path: sp.Path, Files: files, Bytes: size}, true
}

// LocalShares returns where each share would live on this machine, keyed by
// its manifest name ("node-npm-cache"). A pull from a computer with another
// operating system uses it to put a cache where this machine's tools look,
// since the same cache sits in a different folder on each system.
func (e *Engine) LocalShares(ctx context.Context) map[string]string {
	out := map[string]string{}

	for _, en := range e.Registry.For(e.Env.Platform.OS()) {
		sh, ok := plugin.As[plugin.Sharer](en.Plugin, pluginapi.CapShare)
		if !ok {
			continue
		}

		specs, err := sh.Shares(ctx, e.Env)
		if err != nil {
			continue
		}

		name := en.Plugin.Info().Name
		for _, sp := range specs {
			out[name+"-"+sp.Name] = sp.Path
		}
	}

	return out
}
