/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Winget collects and installs packages from the Windows Package Manager.
type Winget struct{}

// Info implements plugin.Plugin.
func (Winget) Info() pluginapi.Info {
	return info("winget", "Packages installed with the Windows Package Manager", 10, windowsO, capsAll...)
}

// Detect implements plugin.Detector.
func (Winget) Detect(_ context.Context, env *plugin.Env) (bool, error) { return env.Has("winget"), nil }

type wingetPackage struct{ ID, Version, Source string }

// wingetExport runs "winget export", which lists every package winget can
// reinstall, with its source.
func wingetExport(ctx context.Context, env *plugin.Env) ([]wingetPackage, error) {
	dir, err := os.MkdirTemp("", "molt-winget-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	out := filepath.Join(dir, "export.json")
	_, runErr := env.Runner.Run(ctx, "winget", "export", "--output", out, "--include-versions", "--accept-source-agreements", "--disable-interactivity")

	data, err := os.ReadFile(out)
	if err != nil {
		// winget exits non-zero when some packages cannot be exported but
		// still writes the file, so only a missing file is fatal.
		if runErr != nil {
			return nil, runErr
		}

		return nil, err
	}

	return parseWingetExport(data)
}

func parseWingetExport(data []byte) ([]wingetPackage, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	var doc struct {
		Sources []struct {
			Packages []struct {
				PackageIdentifier string `json:"PackageIdentifier"`
				Version           string `json:"Version"`
			} `json:"Packages"`
			SourceDetails struct {
				Name string `json:"Name"`
			} `json:"SourceDetails"`
		} `json:"Sources"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse winget export: %w", err)
	}

	var out []wingetPackage

	for _, s := range doc.Sources {
		for _, p := range s.Packages {
			if p.PackageIdentifier != "" {
				out = append(out, wingetPackage{ID: p.PackageIdentifier, Version: p.Version, Source: s.SourceDetails.Name})
			}
		}
	}

	return out, nil
}

// Collect implements plugin.Collector.
func (Winget) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	pkgs, err := wingetExport(ctx, env)
	if err != nil {
		return nil, err
	}

	items := make([]manifest.Item, 0, len(pkgs))
	for _, p := range pkgs {
		items = append(items, manifest.Item{
			ID:      manifest.ItemID(manifest.KindPackage, "winget", p.ID),
			Kind:    manifest.KindPackage,
			Name:    p.ID,
			Version: p.Version,
			Source:  p.Source,
			Plugin:  "winget",
			Include: true,
		})
	}

	return items, nil
}

// Plan implements plugin.Planner. winget installs the latest version, which
// is how Molt upgrades packages during a move.
func (Winget) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	installed := map[string]string{}

	if env.Has("winget") {
		if pkgs, err := wingetExport(ctx, env); err == nil {
			for _, p := range pkgs {
				installed[p.ID] = p.Version
			}
		}
	}

	out := make([]pluginapi.Action, 0, len(items))
	for _, it := range items {
		source := it.Source
		if source == "" {
			source = "winget"
		}

		a := pluginapi.Action{
			Plugin: "winget", ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: fmt.Sprintf("Install %s with winget (latest version)", it.Name),
			Command:     []string{"winget", "install", "--id", it.Name, "--exact", "--source", source, "--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"},
			Requires:    []string{"winget"},
		}
		if env.ExactVersions && it.Version != "" {
			a.Fallback = a.Command
			a.Command = append(slices.Clone(a.Command), "--version", it.Version)
			a.Description = fmt.Sprintf("Install %s %s with winget (latest if that version is gone)", it.Name, it.Version)
		}

		if v, ok := installed[it.Name]; ok {
			a.Status, a.Reason = pluginapi.StatusSatisfied, "already installed"
			if v != "" {
				a.Reason += " (" + v + ")"
			}
		}

		out = append(out, a)
	}

	return out, nil
}
