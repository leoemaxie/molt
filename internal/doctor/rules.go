/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/eol"
	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// EOLRule flags runtimes, and runtimes pinned by repositories, whose
// support has ended or ends within 90 days.
type EOLRule struct{}

// ID implements Rule.
func (EOLRule) ID() string { return "eol" }

// Check implements Rule.
func (EOLRule) Check(_ context.Context, in *Input) []pluginapi.Finding {
	now := in.Env.Time()

	var out []pluginapi.Finding

	check := func(product, version, subject, itemID, location string) {
		st := eol.Lookup(product, version)
		if !st.Known {
			return
		}

		date := st.EOL.Format(time.DateOnly)
		switch {
		case st.Ended(now):
			out = append(out, pluginapi.Finding{
				Severity: pluginapi.SeverityWarning, ItemID: itemID, Location: location,
				Title:  fmt.Sprintf("%s: %s %s reached end of life on %s", subject, st.Product, st.Cycle, date),
				Detail: "It no longer receives security fixes. A move is a good moment to upgrade.",
				Fix:    "Upgrade to a supported release, then update the version in the manifest or the repository's version file.",
			})
		case st.EndsWithin(now, 90*24*time.Hour):
			out = append(out, pluginapi.Finding{
				Severity: pluginapi.SeverityInfo, ItemID: itemID, Location: location,
				Title: fmt.Sprintf("%s: %s %s reaches end of life on %s", subject, st.Product, st.Cycle, date),
				Fix:   "Plan an upgrade soon.",
			})
		}
	}

	for _, it := range in.Manifest.Items {
		switch it.Kind {
		case manifest.KindRuntime:
			product := it.Attrs["eol_product"]
			if product == "" {
				product = it.Name
			}

			check(product, it.Version, it.Name+" "+it.Version, it.ID, "")
		case manifest.KindRepo:
			for k, v := range it.Attrs {
				if tool, ok := strings.CutPrefix(k, "needs."); ok {
					check(tool, v, it.Name+" pins "+tool+" "+v, it.ID, it.Attrs["path"])
				}
			}
		}
	}

	return out
}

// PathRule flags PATH entries that point nowhere, and duplicates.
type PathRule struct{}

// ID implements Rule.
func (PathRule) ID() string { return "path" }

// Check implements Rule.
func (PathRule) Check(_ context.Context, in *Input) []pluginapi.Finding {
	if !in.Live {
		return nil
	}

	entries, err := in.Env.Platform.PathEntries()
	if err != nil {
		return nil
	}

	goos := in.Env.Platform.OS()

	var (
		out  []pluginapi.Finding
		seen []string
	)

	for _, e := range entries {
		dir := e.Expanded
		if slices.ContainsFunc(seen, func(s string) bool { return platform.SamePath(goos, s, dir) }) {
			out = append(out, pluginapi.Finding{
				Rule: "path-duplicate", Severity: pluginapi.SeverityInfo, Location: e.Dir,
				Title: fmt.Sprintf("%s appears on PATH more than once (%s)", e.Dir, e.Scope),
				Fix:   "Remove the duplicate entry.",
			})

			continue
		}

		seen = append(seen, dir)
		if !fsutil.IsDir(dir) {
			out = append(out, pluginapi.Finding{
				Rule: "path-missing", Severity: pluginapi.SeverityWarning, Location: e.Dir,
				Title:  fmt.Sprintf("PATH entry %s does not exist (%s)", e.Dir, e.Scope),
				Detail: "Usually left behind by an uninstalled tool. Molt will not carry it over if you set include = false.",
				Fix:    "Remove it from PATH.",
			})
		}
	}

	return out
}

// ShadowRule flags common tools that exist more than once on PATH, where
// the first copy silently wins.
type ShadowRule struct{}

// ID implements Rule.
func (ShadowRule) ID() string { return "path-shadow" }

var shadowTools = []string{"python", "python3", "pip", "node", "npm", "go", "java", "git", "ruby", "php"}

// Check implements Rule.
func (ShadowRule) Check(_ context.Context, in *Input) []pluginapi.Finding {
	if !in.Live {
		return nil
	}

	entries, err := in.Env.Platform.PathEntries()
	if err != nil {
		return nil
	}

	var out []pluginapi.Finding

	for _, tool := range shadowTools {
		var hits []string

		for _, e := range entries {
			for _, name := range in.Env.Platform.Executables(tool) {
				p := filepath.Join(e.Expanded, name)

				fi, err := os.Stat(p)
				if err != nil || fi.IsDir() || isWindowsAppAlias(p) {
					continue
				}

				if resolved, err := filepath.EvalSymlinks(p); err == nil {
					p = resolved
				}

				if !slices.Contains(hits, p) {
					hits = append(hits, p)
				}

				break
			}
		}

		if len(hits) > 1 {
			out = append(out, pluginapi.Finding{
				Severity: pluginapi.SeverityInfo, Location: hits[0],
				Title:  fmt.Sprintf("%d copies of %s on PATH; %s wins", len(hits), tool, hits[0]),
				Detail: "Other copies: " + strings.Join(hits[1:], ", "),
				Fix:    "Keep one copy, or let a version manager such as mise choose per project.",
			})
		}
	}

	return out
}

// isWindowsAppAlias skips the Microsoft Store "python.exe" stubs.
func isWindowsAppAlias(p string) bool {
	return strings.Contains(strings.ToLower(p), `\microsoft\windowsapps\`)
}

// StaleRule flags included items unused for longer than MaxAge.
type StaleRule struct{ MaxAge time.Duration }

// ID implements Rule.
func (StaleRule) ID() string { return "stale" }

// Check implements Rule.
func (r StaleRule) Check(_ context.Context, in *Input) []pluginapi.Finding {
	now := in.Env.Time()

	var out []pluginapi.Finding

	for _, it := range in.Manifest.Items {
		if !it.Include || it.LastUsed == nil || now.Sub(*it.LastUsed) < r.MaxAge {
			continue
		}

		months := int(now.Sub(*it.LastUsed).Hours() / 24 / 30)
		out = append(out, pluginapi.Finding{
			Severity: pluginapi.SeverityInfo, ItemID: it.ID, Location: it.Attrs["path"],
			Title: fmt.Sprintf("%s has not been touched in %d months", it.Name, months),
			Fix:   "Set include = false in the manifest to leave it behind.",
		})
	}

	return out
}

// SecretsRule lists secrets the user must move by hand, and rescans
// captured files in the bundle in case they were edited after the scan.
type SecretsRule struct{}

// ID implements Rule.
func (SecretsRule) ID() string { return "secrets" }

// Check implements Rule.
func (SecretsRule) Check(_ context.Context, in *Input) []pluginapi.Finding {
	var out []pluginapi.Finding

	for _, it := range in.Manifest.Items {
		if it.Kind == manifest.KindSecret && it.Include {
			out = append(out, pluginapi.Finding{
				Severity: pluginapi.SeverityInfo, ItemID: it.ID, Location: it.Attrs["location"],
				Title: "Move by hand: " + it.Name,
				Fix:   "Copy it over a secure channel, or better, regenerate it on the new machine.",
			})
		}

		if it.Artifact == nil || it.Artifact.Path == "" || in.Env.BundleDir == "" {
			continue
		}

		data, err := os.ReadFile(in.Env.BundlePath(it.Artifact.Path))
		if err != nil {
			continue
		}

		if ms := secrets.Scan(data); len(ms) > 0 {
			out = append(out, pluginapi.Finding{
				Severity: pluginapi.SeverityError, ItemID: it.ID, Location: it.Artifact.Path,
				Title:  fmt.Sprintf("%s in the bundle now holds %d suspected secret(s)", it.Name, len(ms)),
				Detail: ms[0].String(),
				Fix:    "Remove the secret from the file, or delete the file from the bundle and set include = false.",
			})
		}
	}

	return out
}
