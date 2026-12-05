/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package planner_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/loader"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// windowsBundle is what a scan of a Windows developer machine records.
func windowsBundle(t *testing.T, env *plugin.Env) *manifest.Manifest {
	t.Helper()

	settings := "{ \"editor.fontSize\": 14 }\n"
	plugintest.Write(t, env.BundleDir, "files/vscode/settings.json", settings)

	m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64"})
	m.Items = []manifest.Item{
		item("winget", "Git.Git"),
		item("winget", "BurntSushi.ripgrep.MSVC"),
		item("scoop", "ripgrep"), // the same tool twice: one install
		item("winget", "Microsoft.WindowsTerminal"),
		item("winget", "Microsoft.VisualStudioCode"),
		item("winget", "Contoso.InHouseTool"),
		item("winget", "Microsoft.VCRedist.2015+.x64"),
		{ID: "config:scoop:bucket/extras", Kind: manifest.KindConfig, Name: "bucket extras", Plugin: "scoop", Include: true, Attrs: map[string]string{"bucket": "extras"}},
		{ID: "env:env:GOPATH", Kind: manifest.KindEnv, Name: "GOPATH", Plugin: "env", Include: true, Attrs: map[string]string{"value": `%USERPROFILE%\go`, "expand": "true"}},
		{ID: "env:env:TOOLS", Kind: manifest.KindEnv, Name: "TOOLS", Plugin: "env", Include: true, Attrs: map[string]string{"value": `C:\Tools`}},
		{ID: "env:env:PATH=%userprofile%\\bin", Kind: manifest.KindEnv, Name: `PATH %USERPROFILE%\bin`, Plugin: "env", Include: true, Attrs: map[string]string{"path": `%USERPROFILE%\bin`}},
		{
			ID: "config:shell:~/Documents/PowerShell/Microsoft.PowerShell_profile.ps1", Kind: manifest.KindConfig, Name: "PowerShell profile", Plugin: "shell", Include: true,
			Attrs:    map[string]string{"target": "~/Documents/PowerShell/Microsoft.PowerShell_profile.ps1", "os": "windows"},
			Artifact: &manifest.Artifact{Path: "files/shell/profile.ps1"},
		},
		{
			ID: "config:vscode:~/AppData/Roaming/Code/User/settings.json", Kind: manifest.KindConfig, Name: "VS Code settings", Plugin: "vscode", Include: true,
			Attrs:    map[string]string{"target": "~/AppData/Roaming/Code/User/settings.json", "base": "config", "rel": "Code/User/settings.json"},
			Artifact: &manifest.Artifact{Path: "files/vscode/settings.json", SHA256: fsutil.SHA256([]byte(settings))},
		},
	}

	return m
}

func byItem(p *planner.Plan) map[string]pluginapi.Action {
	out := map[string]pluginapi.Action{}
	for _, a := range p.Actions {
		out[a.ItemID] = a
	}

	return out
}

func TestWindowsBundleOnUbuntu(t *testing.T) {
	env, _, rn := plugintest.Env(t, "linux")
	rn.Set("apt-mark showmanual", "git\n") // git is already there
	rn.Paths["apt-get"] = "/usr/bin/apt-get"

	reg, warns := loader.Load(context.Background(), loader.Options{})
	if len(warns) > 0 {
		t.Fatal(warns)
	}

	plan, err := planner.Build(context.Background(), reg, env, windowsBundle(t, env), planner.Options{})
	if err != nil {
		t.Fatal(err)
	}

	got := byItem(plan)

	check := func(id string, want pluginapi.ActionStatus, typ pluginapi.ActionType, contains string) pluginapi.Action {
		t.Helper()

		a, ok := got[id]
		if !ok {
			t.Fatalf("no action for %s; plan: %+v", id, plan.Actions)
		}

		if a.Status != want || a.Type != typ || !strings.Contains(a.Description+" "+a.Reason+" "+a.Value+" "+a.Target, contains) {
			t.Errorf("%s: %s %s %q %q, want %s %s containing %q", id, a.Type, a.Status, a.Description, a.Reason, typ, want, contains)
		}

		return a
	}

	check("package:apt:git", pluginapi.StatusSatisfied, pluginapi.ActionExec, "was winget Git.Git")
	rg := check("package:apt:ripgrep", pluginapi.StatusPending, pluginapi.ActionExec, "was winget BurntSushi.ripgrep.MSVC")

	if !slices.Equal(rg.Command, []string{"env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "ripgrep"}) || !rg.Elevated {
		t.Errorf("ripgrep command = %v elevated=%v", rg.Command, rg.Elevated)
	}

	check(manifest.ItemID(manifest.KindPackage, "winget", "Microsoft.WindowsTerminal"), pluginapi.StatusSatisfied, pluginapi.ActionManual, "part of Windows")

	if !slices.ContainsFunc(plan.Actions, func(a pluginapi.Action) bool {
		return a.Status == pluginapi.StatusManual && strings.Contains(a.Description, "1 winget package(s): Contoso.InHouseTool")
	}) {
		t.Error("unknown packages must be listed in one manual step")
	}

	check(manifest.ItemID(manifest.KindPackage, "winget", "Microsoft.VisualStudioCode"), pluginapi.StatusManual, pluginapi.ActionManual, "no package manager on this machine")
	check("config:scoop:bucket/extras", pluginapi.StatusSatisfied, pluginapi.ActionManual, "not used on Linux")
	check(manifest.ItemID(manifest.KindPackage, "winget", "Microsoft.VCRedist.2015+.x64"), pluginapi.StatusSatisfied, pluginapi.ActionManual, "part of Windows")
	check("env:env:GOPATH", pluginapi.StatusPending, pluginapi.ActionEnv, "$HOME/go")
	check("env:env:TOOLS", pluginapi.StatusManual, pluginapi.ActionManual, `C:\Tools`)
	check(`env:env:PATH=%userprofile%\bin`, pluginapi.StatusPending, pluginapi.ActionPath, "$HOME/bin")
	check("config:shell:~/Documents/PowerShell/Microsoft.PowerShell_profile.ps1", pluginapi.StatusManual, pluginapi.ActionManual, "made for Windows")
	check("config:vscode:~/AppData/Roaming/Code/User/settings.json", pluginapi.StatusPending, pluginapi.ActionCopy, "~/.config/Code/User/settings.json")

	// One ripgrep install, and apt refreshes its lists first.
	n, prepare := 0, -1

	for i, a := range plan.Actions {
		if a.ItemID == "package:apt:ripgrep" {
			n++
		}

		if slices.Equal(a.Command, []string{"apt-get", "update"}) {
			prepare = i
		}
	}

	if n != 1 {
		t.Errorf("ripgrep planned %d times", n)
	}

	if prepare < 0 || prepare > slices.IndexFunc(plan.Actions, func(a pluginapi.Action) bool { return a.ItemID == "package:apt:ripgrep" }) {
		t.Errorf("apt-get update must come before installs (index %d)", prepare)
	}
}

func TestWindowsBundleOnAMacWithoutHomebrew(t *testing.T) {
	env, pf, _ := plugintest.Env(t, "darwin")
	pf.Boot["brew"] = []pluginapi.Action{{Type: pluginapi.ActionManual, Description: "Install Homebrew", Provides: []string{"brew"}}}

	reg, _ := loader.Load(context.Background(), loader.Options{})

	m := manifest.New(manifest.Machine{OS: "windows"})
	m.Items = []manifest.Item{item("winget", "Git.Git"), item("winget", "Microsoft.VisualStudioCode")}

	plan, err := planner.Build(context.Background(), reg, env, m, planner.Options{})
	if err != nil {
		t.Fatal(err)
	}

	got := byItem(plan)
	// The manual Homebrew step provides brew, as the Scoop reminder does on
	// Windows; apply then stops at the first install until brew is there.
	if a := got["package:brew:git"]; a.Plugin != "brew" || a.Status != pluginapi.StatusPending || !slices.Equal(a.Command, []string{"brew", "install", "--formula", "git"}) {
		t.Errorf("git = %+v", a)
	}

	if a := got["package:brew-cask:visual-studio-code"]; a.Plugin != "brew-cask" {
		t.Errorf("vscode = %+v", a)
	}

	if a := plan.Actions[0]; a.Description != "Install Homebrew" || a.Status != pluginapi.StatusManual {
		t.Errorf("first step must ask for Homebrew: %+v", a)
	}
}

func TestBootstrapFindsMissingCommandsInTheCatalog(t *testing.T) {
	env, _, rn := plugintest.Env(t, "linux")
	rn.Set("apt-mark showmanual", "")
	rn.Paths["apt-get"] = "/usr/bin/apt-get"

	reg, _ := loader.Load(context.Background(), loader.Options{})
	reg.MustAdd(stub{name: "needs-jq", priority: 90, requires: []string{"jq"}})

	m := manifest.New(manifest.Machine{OS: "linux"})
	m.Items = []manifest.Item{item("needs-jq", "thing")}

	plan, err := planner.Build(context.Background(), reg, env, m, planner.Options{})
	if err != nil {
		t.Fatal(err)
	}

	idx := slices.IndexFunc(plan.Actions, func(a pluginapi.Action) bool {
		return slices.Equal(a.Command, []string{"env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "jq"})
	})
	thing := slices.IndexFunc(plan.Actions, func(a pluginapi.Action) bool { return a.ItemID == "package:needs-jq:thing" })

	if idx < 0 || thing < idx || plan.Actions[thing].Status != pluginapi.StatusPending {
		t.Fatalf("jq must be installed with apt before the step that needs it: %+v", plan.Actions)
	}

	if !slices.Contains(plan.Actions[idx].Provides, "jq") {
		t.Errorf("bootstrap action must provide jq: %+v", plan.Actions[idx])
	}
}

func TestOnlyKeepsTranslatedPackages(t *testing.T) {
	env, _, rn := plugintest.Env(t, "linux")
	rn.Set("apt-mark showmanual", "")
	rn.Paths["apt-get"] = "/usr/bin/apt-get"

	reg, _ := loader.Load(context.Background(), loader.Options{})

	m := manifest.New(manifest.Machine{OS: "windows"})
	m.Items = []manifest.Item{item("winget", "jqlang.jq"), item("scoop", "fzf")}

	plan, _ := planner.Build(context.Background(), reg, env, m, planner.Options{Only: []string{"winget"}})

	got := byItem(plan)
	if _, ok := got["package:apt:jq"]; !ok {
		t.Errorf("-only winget must keep winget packages translated to apt: %+v", plan.Actions)
	}

	if _, ok := got["package:apt:fzf"]; ok {
		t.Error("-only winget must drop scoop items")
	}
}
