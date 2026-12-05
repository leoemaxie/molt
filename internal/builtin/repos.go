/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Repos finds Git repositories, records where to clone them from and which
// toolchain versions they pin, and warns about work that exists only on
// this machine.
type Repos struct{}

// Info implements plugin.Plugin.
func (Repos) Info() pluginapi.Info {
	return info("repos", "Git repositories, their remotes and the toolchains they pin", 70, nil,
		pluginapi.CapDetect, pluginapi.CapCollect, pluginapi.CapPlan, pluginapi.CapDoctor)
}

// Detect implements plugin.Detector.
func (Repos) Detect(context.Context, *plugin.Env) (bool, error) { return true, nil }

// Folders never worth descending into: dependencies, build output, caches
// and tool installs.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true,
	"venv": true, "__pycache__": true, "site-packages": true, "bower_components": true,
	"AppData": true, "Application Data": true, "Library": true, "$RECYCLE.BIN": true,
	"scoop": true, "miniconda3": true, "anaconda3": true, "Program Files": true,
	"snap": true, "Pictures": true, "Music": true, "Videos": true, "Movies": true,
}

const defaultRepoDepth = 5

type foundRepo struct {
	dir   string
	items []manifest.Item
}

// Collect implements plugin.Collector. Each top level folder is walked in
// its own goroutine.
func (Repos) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	roots := env.RepoRoots
	if len(roots) == 0 {
		roots = []string{env.Home()}
	}

	depth := env.RepoDepth
	if depth <= 0 {
		depth = defaultRepoDepth
	}

	var (
		mu    sync.Mutex
		found []foundRepo
		wg    sync.WaitGroup
		sem   = make(chan struct{}, max(2, runtime.NumCPU()))
	)

	record := func(dir string) {
		items := describeRepo(env, dir)

		mu.Lock()

		found = append(found, foundRepo{dir: dir, items: items})
		mu.Unlock()
	}

	for _, root := range roots {
		root = filepath.Clean(root)
		if isRepo(root) {
			record(root)

			continue
		}

		children, err := os.ReadDir(root)
		if err != nil {
			continue
		}

		for _, c := range children {
			if !c.IsDir() || skipDir(c.Name()) {
				continue
			}

			wg.Add(1)
			go func(dir string) {
				defer wg.Done()

				sem <- struct{}{}
				defer func() { <-sem }()

				walkRepos(ctx, dir, depth-1, record)
			}(filepath.Join(root, c.Name()))
		}
	}

	wg.Wait()
	slices.SortFunc(found, func(a, b foundRepo) int { return strings.Compare(a.dir, b.dir) })

	var items []manifest.Item
	for _, f := range found {
		items = append(items, f.items...)
	}

	return items, ctx.Err()
}

func skipDir(name string) bool {
	return skipDirs[name] || (strings.HasPrefix(name, ".") && name != ".")
}

func isRepo(dir string) bool { return fsutil.Exists(filepath.Join(dir, ".git")) }

func walkRepos(ctx context.Context, root string, depth int, record func(string)) {
	base := strings.Count(root, string(filepath.Separator))
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}

			return nil
		}

		if !d.IsDir() {
			return nil
		}

		if path != root && skipDir(d.Name()) {
			return fs.SkipDir
		}

		if isRepo(path) {
			record(path)

			return fs.SkipDir // nested repositories (submodules) travel with their parent
		}

		if strings.Count(path, string(filepath.Separator))-base >= depth {
			return fs.SkipDir
		}

		return nil
	})
}

var envFilePattern = regexp.MustCompile(`^\.env(\.[A-Za-z0-9_-]+)?$`)

func describeRepo(env *plugin.Env, dir string) []manifest.Item {
	home := env.Home()
	rel := fsutil.ContractHome(dir, home)
	remote, branch := gitRemoteAndBranch(dir)

	attrs := map[string]string{"path": rel}
	if remote != "" {
		attrs["remote"] = remote
	}

	if branch != "" {
		attrs["branch"] = branch
	}

	for tool, version := range toolchainHints(dir) {
		attrs["needs."+tool] = version
	}

	it := manifest.Item{
		ID: manifest.ItemID(manifest.KindRepo, "repos", rel), Kind: manifest.KindRepo,
		Name: rel, Source: remoteHost(remote), Plugin: "repos", Include: remote != "", Attrs: attrs,
	}
	if remote == "" {
		it.Note = "No remote. This work exists only on this machine; copy the folder yourself."
	}

	if t := lastUsed(dir); !t.IsZero() {
		it.LastUsed = &t
	}

	items := []manifest.Item{it}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && envFilePattern.MatchString(n) && !slices.Contains([]string{".env.example", ".env.sample", ".env.template", ".env.dist"}, n) {
			loc := rel + "/" + n
			items = append(items, secretItem("repos", loc, loc, "Environment file that usually holds credentials. Copy it yourself if you still need it."))
		}
	}

	return items
}

// gitRemoteAndBranch reads .git/config and .git/HEAD directly, which is far
// faster than starting git for every repository.
func gitRemoteAndBranch(dir string) (remote, branch string) {
	gitDir := filepath.Join(dir, ".git")
	if fi, err := os.Stat(gitDir); err == nil && !fi.IsDir() {
		// A worktree or submodule: ".git" is a file pointing elsewhere.
		data, _ := os.ReadFile(gitDir)
		if p, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: "); ok {
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}

			gitDir = p
		}
	}

	if f, err := os.Open(filepath.Join(gitDir, "config")); err == nil { //nolint:gosec // G703: gitDir is a repository the user chose to scan
		sc := bufio.NewScanner(f)
		inRemote, isOrigin, first := false, false, ""

		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "[") {
				inRemote = strings.HasPrefix(line, `[remote "`)
				isOrigin = line == `[remote "origin"]`

				continue
			}

			k, v, ok := strings.Cut(line, "=")
			if !inRemote || !ok || strings.TrimSpace(k) != "url" {
				continue
			}

			v = strings.TrimSpace(v)
			if isOrigin && remote == "" {
				remote = v
			}

			if first == "" {
				first = v
			}
		}

		if remote == "" {
			remote = first // no origin: use the first remote
		}

		_ = f.Close()
	}

	if data, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil { //nolint:gosec // G703: gitDir is a repository the user chose to scan
		branch, _ = strings.CutPrefix(strings.TrimSpace(string(data)), "ref: refs/heads/")
		if len(branch) == 40 && !strings.ContainsAny(branch, "/ ") {
			branch = "" // detached HEAD
		}
	}

	return remote, branch
}

func remoteHost(remote string) string {
	r := remote
	if i := strings.Index(r, "://"); i >= 0 {
		r = r[i+3:]
	}

	if i := strings.Index(r, "@"); i >= 0 {
		r = r[i+1:]
	}

	r, _, _ = strings.Cut(r, "/")
	r, _, _ = strings.Cut(r, ":")

	return r
}

func lastUsed(dir string) time.Time {
	var latest time.Time
	for _, f := range []string{"HEAD", "index", "FETCH_HEAD", "ORIG_HEAD"} {
		if fi, err := os.Stat(filepath.Join(dir, ".git", f)); err == nil && fi.ModTime().After(latest) {
			latest = fi.ModTime()
		}
	}

	return latest.UTC().Truncate(time.Second)
}

var (
	goModVersion  = regexp.MustCompile(`(?m)^go\s+(\d+\.\d+(?:\.\d+)?)\s*$`)
	tomlChannel   = regexp.MustCompile(`(?m)^\s*channel\s*=\s*"([^"]+)"`)
	miseToolEntry = regexp.MustCompile(`^\s*"?([A-Za-z0-9_-]+)"?\s*=\s*"([^"]+)"`)
)

// toolchainHints reads the version files a repository uses to pin its
// toolchain: .nvmrc, .python-version, go.mod, rust-toolchain, .tool-versions
// and mise.toml.
func toolchainHints(dir string) map[string]string {
	hints := map[string]string{}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) > 64<<10 {
			return ""
		}

		return string(data)
	}

	firstLine := func(s string) string {
		s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")

		return strings.TrimSpace(s)
	}
	for _, f := range []string{".nvmrc", ".node-version"} {
		if v := firstLine(read(f)); v != "" {
			hints["node"] = strings.TrimPrefix(v, "v")
		}
	}

	if v := firstLine(read(".python-version")); v != "" {
		hints["python"] = v
	}

	if m := goModVersion.FindStringSubmatch(read("go.mod")); m != nil {
		hints["go"] = m[1]
	}

	if m := tomlChannel.FindStringSubmatch(read("rust-toolchain.toml")); m != nil {
		hints["rust"] = m[1]
	} else if v := firstLine(read("rust-toolchain")); v != "" {
		hints["rust"] = v
	}

	for _, line := range strings.Split(read(".tool-versions"), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && !strings.HasPrefix(f[0], "#") {
			hints[normalizeTool(f[0])] = f[1]
		}
	}

	for _, name := range []string{"mise.toml", ".mise.toml"} {
		inTools := false

		for _, line := range strings.Split(read(name), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "[") {
				inTools = t == "[tools]"

				continue
			}

			if m := miseToolEntry.FindStringSubmatch(line); inTools && m != nil {
				hints[normalizeTool(m[1])] = m[2]
			}
		}
	}

	return hints
}

func normalizeTool(t string) string {
	switch t {
	case "nodejs":
		return "node"
	case "golang":
		return "go"
	}

	return t
}

// Plan implements plugin.Planner.
func (Repos) Plan(_ context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	var out []pluginapi.Action

	for _, it := range items {
		if it.Kind == manifest.KindSecret {
			out = append(out, secretAction(env, "repos", it))

			continue
		}

		path := localRepoPath(it.Attrs["path"], env.Platform.OS())

		a := pluginapi.Action{
			Plugin: "repos", ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: fmt.Sprintf("Clone %s into %s", it.Attrs["remote"], path),
			Command:     []string{"git", "clone", it.Attrs["remote"], fsutil.ExpandHome(path, env.Home())},
			Requires:    []string{"git"},
		}
		switch {
		case isRepo(fsutil.ExpandHome(path, env.Home())):
			a.Status, a.Reason = pluginapi.StatusSatisfied, "already cloned"
		case it.Attrs["remote"] == "":
			a.Type, a.Status, a.Command = pluginapi.ActionManual, pluginapi.StatusManual, nil
			a.Description, a.Reason = "Copy "+path+" from the old machine", "repository has no remote"
		}

		out = append(out, a)
	}

	return out, nil
}

// Doctor implements plugin.Checker: uncommitted and unpushed work in
// repositories that are still on this machine.
func (Repos) Doctor(ctx context.Context, env *plugin.Env, m *manifest.Manifest) ([]pluginapi.Finding, error) {
	if !env.Has("git") {
		return nil, nil
	}

	var (
		mu  sync.Mutex
		out []pluginapi.Finding
		wg  sync.WaitGroup
		sem = make(chan struct{}, 8)
	)

	for _, it := range m.Items {
		if it.Plugin != "repos" || it.Kind != manifest.KindRepo {
			continue
		}

		dir := fsutil.ExpandHome(it.Attrs["path"], env.Home())
		if !isRepo(dir) {
			continue
		}

		wg.Add(1)
		go func(it manifest.Item, dir string) {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			fs := repoFindings(ctx, env, it, dir)

			mu.Lock()

			out = append(out, fs...)
			mu.Unlock()
		}(it, dir)
	}

	wg.Wait()

	return out, nil
}

var aheadPattern = regexp.MustCompile(`\[ahead (\d+)`)

func repoFindings(ctx context.Context, env *plugin.Env, it manifest.Item, dir string) []pluginapi.Finding {
	loc := it.Attrs["path"]

	var out []pluginapi.Finding
	if it.Attrs["remote"] == "" {
		out = append(out, pluginapi.Finding{
			Rule: "repo-no-remote", Severity: pluginapi.SeverityWarning, Plugin: "repos", ItemID: it.ID, Location: loc,
			Title:  loc + " has no remote",
			Detail: "This work exists only on this machine and will be lost if you wipe it.",
			Fix:    "Push it to a remote, or copy the folder to the new machine yourself.",
		})
	}

	res, err := env.Runner.Run(ctx, "git", "-C", dir, "status", "--porcelain=v1", "--branch")
	if err != nil {
		return out
	}

	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(res.Stdout), "\r\n", "\n"), "\n"), "\n")
	changes := 0
	head := ""

	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "## "):
			head = l
		case l != "":
			changes++
		}
	}

	if changes > 0 {
		out = append(out, pluginapi.Finding{
			Rule: "repo-uncommitted", Severity: pluginapi.SeverityError, Plugin: "repos", ItemID: it.ID, Location: loc,
			Title:  fmt.Sprintf("%s has %d uncommitted change(s)", loc, changes),
			Detail: "Cloning on the new machine will not bring these changes.",
			Fix:    "Commit and push them, or copy the folder yourself.",
		})
	}

	if m := aheadPattern.FindStringSubmatch(head); m != nil {
		n, _ := strconv.Atoi(m[1])
		out = append(out, pluginapi.Finding{
			Rule: "repo-unpushed", Severity: pluginapi.SeverityError, Plugin: "repos", ItemID: it.ID, Location: loc,
			Title:  fmt.Sprintf("%s has %d unpushed commit(s)", loc, n),
			Detail: "These commits exist only on this machine.",
			Fix:    "git -C " + loc + " push",
		})
	} else if it.Attrs["remote"] != "" && head != "" && !strings.Contains(head, "...") && !strings.Contains(head, "No commits yet") {
		out = append(out, pluginapi.Finding{
			Rule: "repo-unpushed", Severity: pluginapi.SeverityWarning, Plugin: "repos", ItemID: it.ID, Location: loc,
			Title:  fmt.Sprintf("%s: branch %s has no upstream", loc, it.Attrs["branch"]),
			Detail: "Its commits may exist only on this machine.",
			Fix:    "git -C " + loc + " push -u origin HEAD",
		})
	}

	return out
}

// localRepoPath keeps a repository's place when it moves to another
// operating system. Paths under the home folder ("~/src/app") work
// everywhere. An absolute path from another system moves under the home
// folder: D:/code/app becomes ~/code/app on Linux, and /srv/app becomes
// ~/srv/app on Windows.
func localRepoPath(p, goos string) string {
	switch {
	case strings.HasPrefix(p, "~/") || p == "~":
		return p
	case goos != "windows" && len(p) >= 3 && p[1] == ':' && strings.ContainsRune(`/\`, rune(p[2])):
		return "~/" + strings.ReplaceAll(p[3:], `\`, "/")
	case goos == "windows" && strings.HasPrefix(p, "/"):
		return "~" + p
	}

	return p
}
