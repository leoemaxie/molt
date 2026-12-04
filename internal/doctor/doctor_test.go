/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package doctor_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/doctor"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func TestRules(t *testing.T) {
	env, pf, _ := plugintest.Env(t, "linux")
	bin := filepath.Join(env.Home(), "bin")
	plugintest.Write(t, bin, "keep", "")
	pf.Path = []platform.PathEntry{
		{Dir: bin, Expanded: bin, Scope: "user"},
		{Dir: bin, Expanded: bin, Scope: "user"},
		{Dir: "/gone", Expanded: "/gone", Scope: "user"},
	}

	plugintest.Write(t, env.BundleDir, "files/shell/.bashrc", "export TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789AB\n")

	old := plugintest.Now.Add(-2 * 365 * 24 * time.Hour)
	m := manifest.New(manifest.Machine{})
	m.Items = []manifest.Item{
		{ID: "runtime:node:node", Kind: manifest.KindRuntime, Name: "node", Version: "16.20.0", Plugin: "node", Include: true, Attrs: map[string]string{"eol_product": "nodejs"}},
		{ID: "repo:repos:~/old", Kind: manifest.KindRepo, Name: "~/old", Plugin: "repos", Include: true, LastUsed: &old, Attrs: map[string]string{"path": "~/old", "needs.python": "3.8"}},
		{ID: "config:shell:~/.bashrc", Kind: manifest.KindConfig, Name: "bash profile", Plugin: "shell", Include: true, Artifact: &manifest.Artifact{Path: "files/shell/.bashrc"}},
	}
	rep := doctor.Run(context.Background(), &doctor.Input{Manifest: m, Env: env, Live: true}, doctor.DefaultRules(), nil)

	has := func(rule string, sev pluginapi.Severity, text string) {
		t.Helper()

		for _, f := range rep.Findings {
			if f.Rule == rule && f.Severity == sev && strings.Contains(f.Title, text) {
				return
			}
		}

		t.Errorf("missing %s %s %q in %+v", rule, sev, text, rep.Findings)
	}
	has("eol", pluginapi.SeverityWarning, "nodejs 16")
	has("eol", pluginapi.SeverityWarning, "pins python 3.8")
	has("path-missing", pluginapi.SeverityWarning, "/gone")
	has("path-duplicate", pluginapi.SeverityInfo, bin)
	has("stale", pluginapi.SeverityInfo, "~/old")
	has("secrets", pluginapi.SeverityError, "bash profile")

	if rep.Max() != pluginapi.SeverityError || rep.Findings[0].Severity != pluginapi.SeverityError {
		t.Error("findings must be sorted most severe first")
	}

	notLive := doctor.Run(context.Background(), &doctor.Input{Manifest: m, Env: env, Live: false}, doctor.DefaultRules(), nil)
	for _, f := range notLive.Findings {
		if strings.HasPrefix(f.Rule, "path") {
			t.Error("path rules need a live machine")
		}
	}
}
