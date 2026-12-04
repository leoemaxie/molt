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
	"slices"

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Scoop collects and installs Scoop buckets and apps.
type Scoop struct{}

// Info implements plugin.Plugin.
func (Scoop) Info() pluginapi.Info {
	return info("scoop", "Buckets and apps installed with Scoop", 11, windowsO, append(capsAll, pluginapi.CapShare)...)
}

// Detect implements plugin.Detector.
func (Scoop) Detect(_ context.Context, env *plugin.Env) (bool, error) { return env.Has("scoop"), nil }

type scoopExport struct {
	Buckets []struct {
		Name   string `json:"Name"`
		Source string `json:"Source"`
	} `json:"buckets"`
	Apps []struct {
		Name    string `json:"Name"`
		Version string `json:"Version"`
		Source  string `json:"Source"`
	} `json:"apps"`
}

func runScoopExport(ctx context.Context, env *plugin.Env) (*scoopExport, error) {
	res, err := env.Runner.Run(ctx, "scoop", "export")
	if err != nil {
		return nil, err
	}

	var doc scoopExport
	if err := json.Unmarshal(bytes.TrimPrefix(res.Stdout, []byte("\xef\xbb\xbf")), &doc); err != nil {
		return nil, fmt.Errorf("parse scoop export (update Scoop with \"scoop update\"): %w", err)
	}

	return &doc, nil
}

// Collect implements plugin.Collector.
func (Scoop) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	doc, err := runScoopExport(ctx, env)
	if err != nil {
		return nil, err
	}

	var items []manifest.Item
	for _, b := range doc.Buckets {
		items = append(items, manifest.Item{
			ID: manifest.ItemID(manifest.KindConfig, "scoop", "bucket/"+b.Name), Kind: manifest.KindConfig,
			Name: "bucket " + b.Name, Plugin: "scoop", Include: true,
			Attrs: map[string]string{"bucket": b.Name, "url": b.Source},
		})
	}

	for _, a := range doc.Apps {
		items = append(items, manifest.Item{
			ID: manifest.ItemID(manifest.KindPackage, "scoop", a.Name), Kind: manifest.KindPackage,
			Name: a.Name, Version: a.Version, Source: a.Source, Plugin: "scoop", Include: true,
		})
	}

	return items, nil
}

// Plan implements plugin.Planner. Buckets are added before apps.
func (Scoop) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	buckets, apps := map[string]bool{}, map[string]bool{}

	if env.Has("scoop") {
		if doc, err := runScoopExport(ctx, env); err == nil {
			for _, b := range doc.Buckets {
				buckets[b.Name] = true
			}

			for _, a := range doc.Apps {
				apps[a.Name] = true
			}
		}
	}

	ordered := slices.Clone(items)
	slices.SortStableFunc(ordered, func(a, b manifest.Item) int {
		return boolOrder(a.Kind == manifest.KindConfig, b.Kind == manifest.KindConfig)
	})

	var out []pluginapi.Action

	for _, it := range ordered {
		a := pluginapi.Action{Plugin: "scoop", ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending, Requires: []string{"scoop"}}
		if it.Kind == manifest.KindConfig {
			name := it.Attrs["bucket"]
			a.Description = "Add Scoop bucket " + name

			a.Command = []string{"scoop", "bucket", "add", name}
			if u := it.Attrs["url"]; u != "" {
				a.Command = append(a.Command, u)
			}

			if buckets[name] {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "bucket already added"
			}
		} else {
			ref := it.Name
			if it.Source != "" {
				ref = it.Source + "/" + it.Name
			}

			a.Description = "Install " + it.Name + " with Scoop"

			a.Command = []string{"scoop", "install", ref}
			if env.ExactVersions && it.Version != "" {
				a.Fallback = a.Command
				a.Command = []string{"scoop", "install", ref + "@" + it.Version}
				a.Description = fmt.Sprintf("Install %s %s with Scoop (latest if that version is gone)", it.Name, it.Version)
			}

			if apps[it.Name] {
				a.Status, a.Reason = pluginapi.StatusSatisfied, "already installed"
			}
		}

		out = append(out, a)
	}

	return out, nil
}

// boolOrder sorts true before false.
func boolOrder(a, b bool) int {
	switch {
	case a && !b:
		return -1
	case b && !a:
		return 1
	}

	return 0
}

// Shares offers Scoop's download cache, which holds the installers it fetched,
// so the new machine can install the same apps without downloading them again.
func (Scoop) Shares(context.Context, *plugin.Env) ([]pluginapi.ShareSpec, error) {
	return []pluginapi.ShareSpec{{Name: "cache", Description: "Installers Scoop downloaded", Path: "~/scoop/cache"}}, nil
}
