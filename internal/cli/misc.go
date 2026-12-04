/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/leoemaxie/molt/internal/conformance"
	"github.com/leoemaxie/molt/internal/eol"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/internal/version"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type pluginRow struct {
	pluginapi.Info
	Source string `json:"source"`
	Path   string `json:"path,omitempty"`
}

func (a *app) pluginsList(ctx context.Context) error {
	eng, err := a.engine(ctx, "")
	if err != nil {
		return err
	}

	var rows []pluginRow
	for _, e := range eng.Registry.List() {
		rows = append(rows, pluginRow{Info: e.Plugin.Info(), Source: string(e.Source), Path: e.Path})
	}

	if a.g.json {
		a.emitJSON("molt.plugins.v1", rows, nil)

		return nil
	}

	goos := eng.Env.Platform.OS()

	for _, r := range rows {
		line := fmt.Sprintf("%-12s %-8s %-12s %s", r.Name, r.Version, r.Source, r.Description)
		if !r.Supports(goos) {
			line = a.style.Dim(line + " (not for " + goos + ")")
		}

		fmt.Fprintln(a.stdout, line)
	}

	return nil
}

type testReport struct {
	Info     pluginapi.Info  `json:"info"`
	Detected bool            `json:"detected"`
	Items    []manifest.Item `json:"items"`
	Problems []string        `json:"problems"`
	Passed   bool            `json:"passed"`
}

// pluginsTest is the conformance check: load the plugin, then run detect
// and collect on this machine and validate what comes back.
func (a *app) pluginsTest(ctx context.Context, path, fixtureDir string) error {
	var (
		p   plugin.Plugin
		err error
	)
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		p, err = declarative.Load(path)
	} else {
		p, err = execplugin.Load(ctx, path)
	}

	if err != nil {
		return err
	}

	if fixtureDir != "" {
		return a.pluginsFixtures(ctx, p, fixtureDir)
	}

	rep := testReport{Info: p.Info()}
	if err := plugin.ValidateInfo(rep.Info); err != nil {
		rep.Problems = append(rep.Problems, err.Error())
	}

	eng, err := a.engine(ctx, "")
	if err != nil {
		return err
	}

	if d, ok := plugin.As[plugin.Detector](p, pluginapi.CapDetect); ok {
		rep.Detected, err = d.Detect(ctx, eng.Env)
		if err != nil {
			rep.Problems = append(rep.Problems, "detect: "+err.Error())
		}
	}

	if c, ok := plugin.As[plugin.Collector](p, pluginapi.CapCollect); ok && rep.Detected {
		rep.Items, err = c.Collect(ctx, eng.Env)
		if err != nil {
			rep.Problems = append(rep.Problems, "collect: "+err.Error())
		}

		m := manifest.New(manifest.Machine{})

		for _, it := range rep.Items {
			if it.Plugin != rep.Info.Name {
				rep.Problems = append(rep.Problems, fmt.Sprintf("item %s names plugin %q, want %q", it.ID, it.Plugin, rep.Info.Name))
			}

			if want := manifest.ItemID(it.Kind, rep.Info.Name, it.Name); it.ID != want && !strings.HasPrefix(it.ID, string(it.Kind)+":"+rep.Info.Name+":") {
				rep.Problems = append(rep.Problems, fmt.Sprintf("item id %s should start with %s:%s:", it.ID, it.Kind, rep.Info.Name))
			}
		}

		m.Items = rep.Items
		if err := m.Validate(); err != nil {
			rep.Problems = append(rep.Problems, err.Error())
		}
	}

	rep.Passed = len(rep.Problems) == 0
	if a.g.json {
		a.emitJSON("molt.plugin-test.v1", rep, nil)
	} else {
		fmt.Fprintf(a.stdout, "%s %s (API %d)\n", rep.Info.Name, rep.Info.Version, rep.Info.API)
		fmt.Fprintf(a.stdout, "  detected on this machine: %v\n  items collected: %d\n", rep.Detected, len(rep.Items))

		for _, it := range rep.Items {
			fmt.Fprintf(a.stdout, "    %s %s\n", it.ID, it.Version)
		}

		for _, p := range rep.Problems {
			fmt.Fprintf(a.stdout, "  %s %s\n", a.style.Red("problem:"), p)
		}

		if rep.Passed {
			fmt.Fprintln(a.stdout, a.style.Green("  passed"))
		}
	}

	if !rep.Passed {
		return errors.New("plugin test failed")
	}

	return nil
}

func schemaCommand() command {
	return command{
		name:    "schema",
		summary: "Print the JSON Schema of the manifest, for editors and agents.",
		usage:   "schema [manifest]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			return func(_ context.Context, a *app, args []string) error {
				if len(args) > 1 || (len(args) == 1 && args[0] != "manifest") {
					return usagef("usage: molt schema [manifest]")
				}

				_, err := a.stdout.Write(manifest.JSONSchema)

				return err
			}
		},
	}
}

type versionData struct {
	Version     string `json:"version"`
	Commit      string `json:"commit,omitempty"`
	Date        string `json:"date,omitempty"`
	Go          string `json:"go"`
	Platform    string `json:"platform"`
	PluginAPI   int    `json:"plugin_api"`
	Manifest    int    `json:"manifest_schema"`
	EOLSnapshot string `json:"eol_snapshot"`
}

func versionCommand() command {
	return command{
		name:    "version",
		summary: "Print the Molt version.",
		usage:   "version",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			return func(_ context.Context, a *app, _ []string) error {
				d := versionData{
					Version: version.String(), Commit: version.Commit, Date: version.Date,
					Go: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH,
					PluginAPI: pluginapi.APIVersion, Manifest: manifest.SchemaVersion, EOLSnapshot: eol.Snapshot(),
				}
				if a.g.json {
					a.emitJSON("molt.version.v1", d, nil)

					return nil
				}

				fmt.Fprintf(a.stdout, "molt %s (%s, %s, plugin API %d, manifest schema %d)\n", d.Version, d.Platform, d.Go, d.PluginAPI, d.Manifest)

				return nil
			}
		},
	}
}

type fixtureReport struct {
	Info     pluginapi.Info       `json:"info"`
	Results  []conformance.Result `json:"results"`
	Passed   bool                 `json:"passed"`
	Fixtures int                  `json:"fixtures"`
}

// pluginsFixtures runs the plugin against fixture machines. It needs none of
// the plugin's tools and gives the same answer on every computer.
func (a *app) pluginsFixtures(ctx context.Context, p plugin.Plugin, dir string) error {
	all, err := conformance.LoadDir(os.DirFS(dir), ".")
	if err != nil {
		return err
	}

	mine := conformance.For(all, p.Info().Name)

	rep := fixtureReport{Info: p.Info(), Passed: true, Fixtures: len(mine)}
	if len(mine) == 0 {
		return fmt.Errorf("no fixtures for plugin %q in %s; add at least one", p.Info().Name, dir)
	}

	for _, f := range mine {
		r := conformance.Run(ctx, p, f)
		rep.Results = append(rep.Results, r)
		rep.Passed = rep.Passed && r.Passed()
	}

	if a.g.json {
		a.emitJSON("molt.plugin-fixtures.v1", rep, nil)
	} else {
		fmt.Fprintf(a.stdout, "%s %s (API %d)\n", rep.Info.Name, rep.Info.Version, rep.Info.API)

		for _, r := range rep.Results {
			if r.Passed() {
				fmt.Fprintf(a.stdout, "  %s %s\n", a.style.Green("pass"), r.Fixture)

				continue
			}

			fmt.Fprintf(a.stdout, "  %s %s\n", a.style.Red("FAIL"), r.Fixture)

			for _, pr := range r.Problems {
				fmt.Fprintf(a.stdout, "       %s\n", pr)
			}
		}
	}

	if !rep.Passed {
		return errors.New("plugin fixtures failed")
	}

	return nil
}
