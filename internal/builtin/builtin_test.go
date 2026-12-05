/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func byID(items []manifest.Item) map[string]manifest.Item {
	out := map[string]manifest.Item{}
	for _, it := range items {
		out[it.ID] = it
	}

	return out
}

func TestParseWingetExport(t *testing.T) {
	data := []byte("\xef\xbb\xbf" + `{"Sources":[{"Packages":[{"PackageIdentifier":"Git.Git","Version":"2.47.0"},{"PackageIdentifier":"Microsoft.VisualStudioCode"}],"SourceDetails":{"Name":"winget"}},{"Packages":[{"PackageIdentifier":"9NBLGGH4NNS1"}],"SourceDetails":{"Name":"msstore"}}]}`)

	pkgs, err := parseWingetExport(data)
	if err != nil || len(pkgs) != 3 || pkgs[0].Version != "2.47.0" || pkgs[2].Source != "msstore" {
		t.Fatalf("%+v %v", pkgs, err)
	}
}

func TestWingetCollectAndPlan(t *testing.T) {
	env, _, rn := plugintest.Env(t, "windows")
	export := `{"Sources":[{"Packages":[{"PackageIdentifier":"Git.Git","Version":"2.47.0"},{"PackageIdentifier":"Docker.DockerDesktop","Version":"4.30"}],"SourceDetails":{"Name":"winget"}}]}`
	rn.Paths["winget"] = "winget.exe"
	rn.Handler = func(name string, args []string) (runner.Result, error, bool) {
		if name == "winget" && args[0] == "export" {
			return runner.Result{}, os.WriteFile(args[2], []byte(export), 0o600), true
		}

		return runner.Result{}, nil, false
	}
	ctx := context.Background()

	items, err := Winget{}.Collect(ctx, env)
	if err != nil || len(items) != 2 {
		t.Fatalf("%v %v", items, err)
	}

	export = `{"Sources":[{"Packages":[{"PackageIdentifier":"Git.Git","Version":"2.48.0"}],"SourceDetails":{"Name":"winget"}}]}`

	actions, _ := Winget{}.Plan(ctx, env, items)
	if actions[0].Status != pluginapi.StatusPending && actions[1].Status != pluginapi.StatusPending {
		t.Fatal("Docker should be pending")
	}

	for _, a := range actions {
		if a.ItemID == "package:winget:Git.Git" && a.Status != pluginapi.StatusSatisfied {
			t.Error("Git is already installed")
		}

		if !strings.Contains(strings.Join(a.Command, " "), "--exact --source winget") {
			t.Errorf("command: %v", a.Command)
		}
	}
}

func TestGitCollectPortableAndSecrets(t *testing.T) {
	env, _, rn := plugintest.Env(t, "windows")
	home := env.Home()
	rn.Set("git config --global --list", strings.Join([]string{
		"user.name=Leo",
		"core.excludesfile=" + filepath.ToSlash(home) + "/.gitignore",
		"safe.directory=/a",
		"safe.directory=/b",
		"github.token=ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
	}, "\n"))

	items, err := Git{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}

	ix := byID(items)
	if ix["config:git:core.excludesfile"].Attrs["value"] != "~/.gitignore" {
		t.Errorf("home path should become ~: %+v", ix["config:git:core.excludesfile"])
	}

	if ix["config:git:safe.directory"].Attrs["multi"] != "true" {
		t.Error("multi value key")
	}

	if it, ok := ix["secret:git:github.token"]; !ok || strings.Contains(it.Note+it.Name, "ghp_") {
		t.Errorf("token must become a secret item without its value: %+v", it)
	}

	rn.Set("git config --global --list", "safe.directory=/a\nuser.name=Leo\n")

	actions, _ := Git{}.Plan(context.Background(), env, items)
	pending := 0

	for _, a := range actions {
		if a.Status == pluginapi.StatusPending {
			pending++
		}
	}

	if pending != 2 { // core.excludesfile and safe.directory=/b
		t.Errorf("pending = %d: %+v", pending, actions)
	}
}

func TestEnvCollect(t *testing.T) {
	env, pf, _ := plugintest.Env(t, "windows")
	home := env.Home()
	pf.Env = []platform.EnvVar{
		{Name: "GOPATH", Value: home + `\go`},
		{Name: "TEMP", Value: `C:\tmp`},
		{Name: "OPENAI_API_KEY", Value: "sk-abc"},
	}
	pf.Path = []platform.PathEntry{{Dir: `%USERPROFILE%\bin`, Expanded: home + `\bin`, Scope: "user"}, {Dir: `C:\Windows`, Scope: "system"}}

	items, err := Env{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}

	ix := byID(items)
	if g := ix["env:env:GOPATH"]; g.Attrs["value"] != `%USERPROFILE%\go` || g.Attrs["expand"] != "true" {
		t.Errorf("GOPATH should be portable: %+v", g)
	}

	if _, ok := ix["env:env:TEMP"]; ok {
		t.Error("TEMP belongs to the machine")
	}

	if s, ok := ix["secret:env:OPENAI_API_KEY"]; !ok || s.Attrs["value"] != "" {
		t.Errorf("API key must be a secret without value: %+v", s)
	}

	if len(items) != 3 {
		t.Errorf("want GOPATH, the key and one user PATH entry, got %d", len(items))
	}
}

func opensshKey(cipher string) string {
	var b []byte

	b = append(b, "openssh-key-v1\x00"...)
	b = binary.BigEndian.AppendUint32(b, uint32(len(cipher))) //nolint:gosec // G115: test fixture, short slice
	b = append(b, cipher...)
	b = append(b, make([]byte, 32)...)

	return "-----BEGIN OPENSSH PRIVATE KEY-----\n" + base64.StdEncoding.EncodeToString(b) + "\n-----END OPENSSH PRIVATE KEY-----\n"
}

func TestSSHCollectAndDoctor(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	ssh := filepath.Join(env.Home(), ".ssh")
	plugintest.Write(t, ssh, "config", "Host gh\n  HostName github.com\n")
	plugintest.Write(t, ssh, "id_open", opensshKey("none"))
	plugintest.Write(t, ssh, "id_locked", opensshKey("aes256-ctr"))
	plugintest.Write(t, ssh, "id_open.pub", "ssh-ed25519 AAAA")

	items, err := SSH{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}

	ix := byID(items)
	if ix["secret:ssh:~/.ssh/id_open"].Attrs["encrypted"] != "false" || ix["secret:ssh:~/.ssh/id_locked"].Attrs["encrypted"] != "true" {
		t.Fatalf("key inspection: %+v", items)
	}

	cfg := ix["config:ssh:~/.ssh/config"]
	if cfg.Artifact == nil {
		t.Fatal("config should be captured")
	}

	if _, err := os.Stat(filepath.Join(env.BundleDir, filepath.FromSlash(cfg.Artifact.Path))); err != nil {
		t.Fatal("captured file missing from bundle")
	}

	m := manifest.New(manifest.Machine{})
	m.Items = items

	fs, _ := SSH{}.Doctor(context.Background(), env, m)
	if len(fs) != 1 || !strings.Contains(fs[0].Title, "id_open") {
		t.Fatalf("doctor: %+v", fs)
	}

	for _, it := range items {
		if strings.Contains(it.Note+it.Name, "OPENSSH") {
			t.Fatal("key contents leaked into the manifest")
		}
	}
}

func TestShellRefusesSecrets(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	plugintest.Write(t, env.Home(), ".bashrc", "alias ll='ls -l'\n")
	plugintest.Write(t, env.Home(), ".zshrc", "export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789AB\n")

	items, err := Shell{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}

	ix := byID(items)
	if _, ok := ix["config:shell:~/.bashrc"]; !ok {
		t.Error(".bashrc should be captured")
	}

	if _, ok := ix["secret:shell:~/.zshrc"]; !ok {
		t.Error(".zshrc holds a token and must become a secret item")
	}

	if _, err := os.Stat(filepath.Join(env.BundleDir, "files", "shell", ".zshrc")); err == nil {
		t.Fatal("a file with a secret was written to the bundle")
	}

	// On a new machine the bundle copies .bashrc; an identical file is satisfied.
	actions, _ := Shell{}.Plan(context.Background(), env, items)
	for _, a := range actions {
		if a.ItemID == "config:shell:~/.bashrc" && a.Status != pluginapi.StatusSatisfied {
			t.Errorf("identical file should be satisfied: %+v", a)
		}
	}
}

func TestRepos(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	env, _, _ := plugintest.Env(t, "linux")
	env.Runner = runner.Exec{}
	home := env.Home()
	app := filepath.Join(home, "code", "app")
	plugintest.Write(t, app, ".git/config", "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = git@github.com:leo/app.git\n")
	plugintest.Write(t, app, ".git/HEAD", "ref: refs/heads/main\n")
	plugintest.Write(t, app, ".nvmrc", "v16\n")
	plugintest.Write(t, app, "go.mod", "module x\n\ngo 1.22\n")
	plugintest.Write(t, app, ".tool-versions", "python 3.9.18\n")
	plugintest.Write(t, app, ".env", "X=1")
	plugintest.Write(t, app, ".env.example", "X=")
	plugintest.Write(t, home, "code/app/node_modules/dep/.git/HEAD", "ref: refs/heads/main\n")
	plugintest.Write(t, home, "notes/.git/HEAD", "ref: refs/heads/main\n")

	items, err := Repos{}.Collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}

	ix := byID(items)

	r := ix["repo:repos:~/code/app"]
	if r.Attrs["remote"] != "git@github.com:leo/app.git" || r.Attrs["branch"] != "main" || r.Source != "github.com" {
		t.Errorf("repo: %+v", r)
	}

	if r.Attrs["needs.node"] != "16" || r.Attrs["needs.go"] != "1.22" || r.Attrs["needs.python"] != "3.9.18" {
		t.Errorf("hints: %+v", r.Attrs)
	}

	if n := ix["repo:repos:~/notes"]; n.Include || n.Note == "" {
		t.Errorf("repo without remote should be excluded with a note: %+v", n)
	}

	if _, ok := ix["secret:repos:~/code/app/.env"]; !ok {
		t.Error(".env should be a secret item")
	}

	if _, ok := ix["secret:repos:~/code/app/.env.example"]; ok {
		t.Error(".env.example is not a secret")
	}

	if len(items) != 3 {
		t.Errorf("node_modules must be skipped; got %d items", len(items))
	}

	actions, _ := Repos{}.Plan(context.Background(), env, items)
	for _, a := range actions {
		if a.ItemID == "repo:repos:~/code/app" && a.Status != pluginapi.StatusSatisfied {
			t.Error("existing repo should be satisfied")
		}
	}
}

func TestToolchainHintsMise(t *testing.T) {
	dir := t.TempDir()
	plugintest.Write(t, dir, "mise.toml", "[env]\nX = \"1\"\n[tools]\nnode = \"22\"\n\"golang\" = \"1.23\"\n")

	h := toolchainHints(dir)
	if h["node"] != "22" || h["go"] != "1.23" || h["X"] != "" {
		t.Fatalf("%v", h)
	}
}

func TestExactVersionPlans(t *testing.T) {
	env, _, rn := plugintest.Env(t, "windows")
	rn.Paths["winget"], rn.Paths["scoop"], rn.Paths["code"] = "winget.exe", "scoop.cmd", "code.cmd"
	rn.Handler = func(name string, args []string) (runner.Result, error, bool) {
		return runner.Result{}, &runner.ExitError{Command: append([]string{name}, args...), Code: 1}, true
	}
	ctx := context.Background()
	has := func(a pluginapi.Action, want string) bool {
		return strings.Contains(strings.Join(a.Command, " "), want)
	}

	wi := []manifest.Item{{ID: "package:winget:Git.Git", Kind: manifest.KindPackage, Name: "Git.Git", Version: "2.47.0", Source: "winget", Plugin: "winget"}}
	sc := []manifest.Item{{ID: "package:scoop:jq", Kind: manifest.KindPackage, Name: "jq", Version: "1.7", Plugin: "scoop"}}
	vs := []manifest.Item{{ID: "extension:vscode:a.b", Kind: manifest.KindExtension, Name: "a.b", Version: "3.1.0", Plugin: "vscode"}}

	latest := func(a pluginapi.Action) {
		t.Helper()

		if len(a.Fallback) != 0 || has(a, "--version") || strings.Contains(strings.Join(a.Command, " "), "@") {
			t.Errorf("default plan must use the latest version: %+v", a)
		}
	}

	for _, c := range []struct {
		plan func() ([]pluginapi.Action, error)
		pin  string
	}{
		{func() ([]pluginapi.Action, error) { return Winget{}.Plan(ctx, env, wi) }, "--version 2.47.0"},
		{func() ([]pluginapi.Action, error) { return Scoop{}.Plan(ctx, env, sc) }, "jq@1.7"},
		{func() ([]pluginapi.Action, error) { return VSCode{}.Plan(ctx, env, vs) }, "a.b@3.1.0"},
	} {
		env.ExactVersions = false

		acts, err := c.plan()
		if err != nil || len(acts) == 0 {
			t.Fatalf("%v %v", acts, err)
		}

		latest(acts[0])

		env.ExactVersions = true

		acts, _ = c.plan()
		if !has(acts[0], c.pin) || len(acts[0].Fallback) == 0 || strings.Contains(strings.Join(acts[0].Fallback, " "), "@") {
			t.Errorf("exact plan for %s: %+v", c.pin, acts[0])
		}
	}
}

func TestPortableEnvValue(t *testing.T) {
	for _, c := range []struct {
		in, goos, want string
		ok             bool
	}{
		{`%USERPROFILE%\go`, "linux", "$HOME/go", true},
		{`%USERPROFILE%\go`, "windows", `%USERPROFILE%\go`, true},
		{`C:\Tools`, "linux", `C:\Tools`, false},
		{`%LOCALAPPDATA%\x`, "darwin", `%LOCALAPPDATA%\x`, false},
		{"$HOME/go", "windows", `%USERPROFILE%\go`, true},
		{"${HOME}/.cargo/bin", "windows", `%USERPROFILE%\.cargo\bin`, true},
		{"/usr/local/go", "windows", "/usr/local/go", false},
		{"$HOME/go", "linux", "$HOME/go", true},
		{"nvim", "linux", "nvim", true},
		{"https://proxy.golang.org", "windows", "https://proxy.golang.org", true},
	} {
		got, ok := portableEnvValue(c.in, c.goos)
		if got != c.want || ok != c.ok {
			t.Errorf("portableEnvValue(%q, %s) = %q %v, want %q %v", c.in, c.goos, got, ok, c.want, c.ok)
		}
	}
}

func TestLocalRepoPath(t *testing.T) {
	for _, c := range []struct{ in, goos, want string }{
		{"~/src/app", "linux", "~/src/app"},
		{"D:/code/app", "linux", "~/code/app"},
		{`D:\code\app`, "darwin", "~/code/app"},
		{"D:/code/app", "windows", "D:/code/app"},
		{"/srv/app", "windows", "~/srv/app"},
		{"/srv/app", "linux", "/srv/app"},
	} {
		if got := localRepoPath(c.in, c.goos); got != c.want {
			t.Errorf("localRepoPath(%q, %s) = %q, want %q", c.in, c.goos, got, c.want)
		}
	}
}

func TestGitOSSpecific(t *testing.T) {
	for key, vals := range map[string][]string{
		"core.autocrlf":     {"true"},
		"credential.helper": {"manager"},
		"core.editor":       {`"C:/Program Files/Notepad++/notepad++.exe" -multiInst`},
		"gpg.program":       {"/usr/local/bin/gpg"},
	} {
		if !gitOSSpecific(key, vals) {
			t.Errorf("%s=%v must be OS specific", key, vals)
		}
	}

	for key, vals := range map[string][]string{
		"user.name":          {"Ada"},
		"core.excludesfile":  {"~/.gitignore_global"},
		"init.defaultbranch": {"main"},
	} {
		if gitOSSpecific(key, vals) {
			t.Errorf("%s=%v must travel", key, vals)
		}
	}
}

func TestPortableEnvValueRefusesWindowsOnlyPlaces(t *testing.T) {
	for _, v := range []string{`%IntelliJ IDEA%`, `%USERPROFILE%\AppData\Local\Python\bin`, `%USERPROFILE%\bin\tool.exe`} {
		if got, ok := portableEnvValue(v, "linux"); ok {
			t.Errorf("%q must not travel to Linux, got %q", v, got)
		}
	}
}
