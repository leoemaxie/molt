/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package doctor reviews a machine and its manifest and reports what should
// be fixed before or during a move: outdated runtimes, broken PATH entries,
// conflicting tools, stale items and work that exists only on this machine.
package doctor

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Rule is one built in check.
type Rule interface {
	ID() string
	Check(ctx context.Context, in *Input) []pluginapi.Finding
}

// Input is what rules look at.
type Input struct {
	Manifest *manifest.Manifest
	Env      *plugin.Env
	Live     bool // the manifest describes this machine, so live checks apply
}

// Report is the result of a doctor run.
type Report struct {
	Findings []pluginapi.Finding `json:"findings"`
	Counts   map[string]int      `json:"counts"`
	Warnings []string            `json:"warnings,omitempty"`
}

// Max returns the highest severity found, or "" when there are none.
func (r *Report) Max() pluginapi.Severity {
	var top pluginapi.Severity
	for _, f := range r.Findings {
		if f.Severity.Rank() > top.Rank() {
			top = f.Severity
		}
	}

	return top
}

// DefaultRules returns the built in rules.
func DefaultRules() []Rule {
	return []Rule{EOLRule{}, PathRule{}, ShadowRule{}, StaleRule{MaxAge: 365 * 24 * time.Hour}, SecretsRule{}}
}

// Run executes rules and every plugin that can check, in parallel. A plugin
// that fails adds a warning to the report instead of failing the run.
func Run(ctx context.Context, in *Input, rules []Rule, plugins []plugin.Entry) *Report {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		findings []pluginapi.Finding
		warnings []string
	)

	add := func(fs []pluginapi.Finding) {
		mu.Lock()

		findings = append(findings, fs...)
		mu.Unlock()
	}

	for _, r := range rules {
		wg.Add(1)
		go func(r Rule) {
			defer wg.Done()

			fs := r.Check(ctx, in)
			for i := range fs {
				fs[i].Rule = cmp.Or(fs[i].Rule, r.ID())
			}

			add(fs)
		}(r)
	}

	if in.Live {
		for _, e := range plugins {
			c, ok := plugin.As[plugin.Checker](e.Plugin, pluginapi.CapDoctor)
			if !ok {
				continue
			}

			wg.Add(1)
			go func(name string, c plugin.Checker) {
				defer wg.Done()

				fs, err := c.Doctor(ctx, in.Env, in.Manifest)
				if err != nil {
					mu.Lock()

					warnings = append(warnings, fmt.Sprintf("plugin %s: %v", name, err))
					mu.Unlock()

					if in.Env.Log != nil {
						in.Env.Log.Warn("doctor plugin failed", slog.String("plugin", name), slog.Any("err", err))
					}

					return
				}

				for i := range fs {
					fs[i].Plugin = name
				}

				add(fs)
			}(e.Plugin.Info().Name, c)
		}
	}

	wg.Wait()
	slices.SortStableFunc(findings, func(a, b pluginapi.Finding) int {
		return cmp.Or(
			cmp.Compare(b.Severity.Rank(), a.Severity.Rank()),
			cmp.Compare(a.Rule, b.Rule),
			cmp.Compare(a.Location, b.Location),
			cmp.Compare(a.Title, b.Title),
		)
	})
	slices.Sort(warnings)

	counts := map[string]int{"error": 0, "warning": 0, "info": 0}
	for _, f := range findings {
		counts[string(f.Severity)]++
	}

	return &Report{Findings: findings, Counts: counts, Warnings: warnings}
}
