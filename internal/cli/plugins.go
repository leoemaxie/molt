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

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/pluginstore"
	"github.com/leoemaxie/molt/internal/registry"
	"github.com/leoemaxie/molt/internal/trust"
	"github.com/leoemaxie/molt/pkg/manifest"
)

// pluginFlags are flags of the plugins subcommands. Go's flag package stops
// at the first argument that is not a flag, so they are parsed again after
// the subcommand name; that lets users write "molt plugins install x --yes".
type pluginFlags struct {
	registries    stringList
	trustKeys     stringList
	allowUnsigned bool
	yes           bool
	fixtures      string
	bundle        string
}

func pluginsCommand() command {
	return command{
		name:    "plugins",
		summary: "List, search, install, update, verify and test plugins.",
		usage:   "plugins list | search [QUERY] | install NAME[@VERSION]|FILE | remove NAME | update [NAME] | verify | sync | test FILE",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			var pf pluginFlags
			fs.Var(&pf.registries, "registry", "plugin registry: a folder or an https URL (repeatable; default: the official registry)")
			fs.Var(&pf.trustKeys, "trust-key", "extra public key to trust, as a key line or a file (repeatable)")
			fs.BoolVar(&pf.allowUnsigned, "allow-unsigned", false, "install from registries that are unsigned or signed by an unknown key")
			fs.BoolVar(&pf.yes, "yes", false, "do not ask before installing")
			fs.StringVar(&pf.fixtures, "fixtures", "", "test: folder of fixture files to run the plugin against")
			fs.StringVar(&pf.bundle, "bundle", defaultBundle, "sync: bundle whose plugins to install")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) == 0 {
					return a.pluginsList(ctx)
				}

				sub := args[0]

				rest, err := parseInterleaved(fs, args[1:])
				if err != nil {
					return usagef("%v", err)
				}

				a.setup()

				switch {
				case sub == "list" && len(rest) == 0:
					return a.pluginsList(ctx)
				case sub == "test" && len(rest) == 1:
					return a.pluginsTest(ctx, rest[0], pf.fixtures)
				case sub == "search" && len(rest) <= 1:
					return a.pluginsSearch(ctx, &pf, strings.Join(rest, ""))
				case sub == "install" && len(rest) == 1:
					return a.pluginsInstall(ctx, &pf, rest[0])
				case sub == "remove" && len(rest) == 1:
					return a.pluginsRemove(rest[0])
				case sub == "update" && len(rest) <= 1:
					return a.pluginsUpdate(ctx, &pf, rest)
				case sub == "verify" && len(rest) == 0:
					return a.pluginsVerify()
				case sub == "sync" && len(rest) == 0:
					return a.pluginsSync(ctx, &pf)
				}

				return usagef("usage: molt %s", "plugins list | search [QUERY] | install NAME[@VERSION]|FILE | remove NAME | update [NAME] | verify | sync | test FILE")
			}
		},
	}
}

// store returns the managed plugin store for a platform.
func (a *app) store(pf platform.Platform) *pluginstore.Store {
	dirs := pf.PluginDirs()
	if len(dirs) == 0 {
		return nil
	}

	return &pluginstore.Store{Root: dirs[0]}
}

func (a *app) mustStore() (*pluginstore.Store, error) {
	st := a.store(platform.Current())
	if st == nil {
		return nil, errors.New("this platform has no plugin folder")
	}

	return st, nil
}

// keys returns the keys Molt trusts: the official ones, the user's
// trusted.keys file and --trust-key.
func (a *app) keys(st *pluginstore.Store, pf *pluginFlags) ([]trust.Key, error) {
	keys := trust.Official()

	if data, err := os.ReadFile(filepath.Join(st.Root, "trusted.keys")); err == nil {
		k, err := trust.ParseKeys(data)
		if err != nil {
			return nil, fmt.Errorf("trusted.keys: %w", err)
		}

		keys = append(keys, k...)
	}

	for _, v := range pf.trustKeys {
		if data, err := os.ReadFile(v); err == nil {
			v = string(data)
		}

		k, err := trust.ParseKeys([]byte(v))
		if err != nil {
			return nil, fmt.Errorf("--trust-key: %w", err)
		}

		keys = append(keys, k...)
	}

	return keys, nil
}

func (a *app) sources(pf *pluginFlags) []registry.Source {
	locs := []string(pf.registries)
	if len(locs) == 0 {
		if env := os.Getenv("MOLT_REGISTRY"); env != "" {
			locs = filepath.SplitList(env)
		} else {
			locs = []string{registry.DefaultSource}
		}
	}

	out := make([]registry.Source, len(locs))
	for i, l := range locs {
		if !strings.Contains(l, "://") {
			if abs, err := filepath.Abs(l); err == nil {
				l = abs // a relative folder would break "plugins update" from another directory
			}
		}

		out[i] = registry.Source{Location: l}
	}

	return out
}

func (a *app) client(st *pluginstore.Store, pf *pluginFlags) (*registry.Client, error) {
	keys, err := a.keys(st, pf)
	if err != nil {
		return nil, err
	}

	c := registry.NewClient(keys)
	c.AllowUnsigned = pf.allowUnsigned

	return c, nil
}

type searchRow struct {
	registry.Plugin
	Registry string `json:"registry"`
	Signed   string `json:"signed_by,omitempty"`
}

func (a *app) pluginsSearch(ctx context.Context, pf *pluginFlags, query string) error {
	st, err := a.mustStore()
	if err != nil {
		return err
	}

	c, err := a.client(st, pf)
	if err != nil {
		return err
	}

	var (
		rows  []searchRow
		warns []string
	)

	for _, src := range a.sources(pf) {
		l, err := c.Load(ctx, src)
		if err != nil {
			warns = append(warns, err.Error())

			continue
		}

		for _, p := range l.Index.Search(query) {
			rows = append(rows, searchRow{Plugin: p, Registry: src.Location, Signed: l.SignedBy})
		}
	}

	if len(rows) == 0 && len(warns) > 0 {
		return errors.New(strings.Join(warns, "; "))
	}

	if a.g.json {
		a.emitJSON("molt.plugin-search.v1", rows, warns)

		return nil
	}

	for _, w := range warns {
		fmt.Fprintln(a.stderr, a.style.Yellow("warning:"), w)
	}

	for _, r := range rows {
		fmt.Fprintf(a.stdout, "%-12s %-8s %-12s %s\n", r.Name, r.Version, r.Kind, r.Description)
	}

	if len(rows) == 0 {
		fmt.Fprintln(a.stdout, "no plugins found")
	}

	return nil
}

type installData struct {
	pluginstore.LockEntry
	Replaced string `json:"replaced_version,omitempty"`
}

func (a *app) approver(pf *pluginFlags) func(registry.Plugin, string) error {
	return func(p registry.Plugin, signedBy string) error {
		// Executable plugins run code; unsigned registries are unverified.
		// Both need interactive confirmation, or --yes in a script.
		risky := p.Kind == registry.KindExec || signedBy == ""
		if !risky || pf.yes {
			return nil
		}

		if !a.tty {
			return usagef("%s %s runs %s from %s; rerun with --yes to approve", p.Name, p.Version, describeKind(p.Kind), signerText(signedBy))
		}

		return confirmOr(a, fmt.Sprintf("Install %s %s (%s, %s)?", p.Name, p.Version, describeKind(p.Kind), signerText(signedBy)))
	}
}

func describeKind(kind string) string {
	if kind == registry.KindExec {
		return "a program"
	}

	return "commands listed in a TOML file"
}

func signerText(signedBy string) string {
	if signedBy == "" {
		return "an unsigned source"
	}

	return "signed by " + signedBy
}

func confirmOr(a *app, q string) error {
	if !a.confirm(q) {
		return errors.New("canceled")
	}

	return nil
}

func (a *app) pluginsInstall(ctx context.Context, pf *pluginFlags, ref string) error {
	st, err := a.mustStore()
	if err != nil {
		return err
	}

	goos, goarch := runtime.GOOS, runtime.GOARCH

	var res pluginstore.Result

	if info, statErr := os.Stat(ref); statErr == nil && !info.IsDir() {
		if !pf.yes && !a.tty {
			return usagef("installing a local file runs its code; rerun with --yes to approve")
		}

		if !pf.yes {
			if err := confirmOr(a, fmt.Sprintf("Install %s? It is not signed and will run on this machine.", ref)); err != nil {
				return err
			}
		}

		res, err = st.InstallFile(ctx, ref, goos)
	} else {
		name, version, _ := strings.Cut(ref, "@")

		c, cerr := a.client(st, pf)
		if cerr != nil {
			return cerr
		}

		for _, src := range a.sources(pf) {
			res, err = st.Install(ctx, c, src, pluginstore.Request{Name: name, Version: version, GOOS: goos, GOARCH: goarch, Approve: a.approver(pf)})
			if err == nil {
				break
			}
		}
	}

	if err != nil {
		return err
	}

	d := installData{LockEntry: res.Entry}
	if res.Replaced != nil {
		d.Replaced = res.Replaced.Version
	}

	if a.g.json {
		a.emitJSON("molt.plugin-install.v1", d, nil)

		return nil
	}

	verb := "installed"
	if res.Replaced != nil {
		verb = "updated from " + res.Replaced.Version + " to"
	}

	fmt.Fprintf(a.stdout, "%s %s %s (%s)\n", a.style.Green(verb), res.Entry.Name, res.Entry.Version, signerText(res.Entry.SignedBy))

	return nil
}

func (a *app) pluginsRemove(name string) error {
	st, err := a.mustStore()
	if err != nil {
		return err
	}

	if err := st.Remove(name); err != nil {
		return err
	}

	if a.g.json {
		a.emitJSON("molt.plugin-remove.v1", map[string]string{"removed": name}, nil)

		return nil
	}

	fmt.Fprintf(a.stdout, "removed %s\n", name)

	return nil
}

type updateRow struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

func (a *app) pluginsUpdate(ctx context.Context, pf *pluginFlags, only []string) error {
	st, err := a.mustStore()
	if err != nil {
		return err
	}

	lock, err := st.ReadLock()
	if err != nil {
		return err
	}

	c, err := a.client(st, pf)
	if err != nil {
		return err
	}

	var (
		rows  []updateRow
		warns []string
	)

	for _, e := range lock.Plugins {
		if len(only) == 1 && only[0] != e.Name {
			continue
		}

		if strings.HasPrefix(e.Registry, "local:") {
			continue
		}

		src := registry.Source{Location: e.Registry}

		l, err := c.Load(ctx, src)
		if err != nil {
			warns = append(warns, err.Error())

			continue
		}

		p, ok := l.Index.Find(e.Name, "")
		if !ok || registry.CompareVersions(p.Version, e.Version) <= 0 {
			continue
		}

		res, err := st.Install(ctx, c, src, pluginstore.Request{Name: e.Name, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Approve: a.approver(pf)})
		if err != nil {
			warns = append(warns, fmt.Sprintf("%s: %v", e.Name, err))

			continue
		}

		rows = append(rows, updateRow{Name: e.Name, From: e.Version, To: res.Entry.Version})
	}

	if a.g.json {
		a.emitJSON("molt.plugin-update.v1", rows, warns)

		return nil
	}

	for _, w := range warns {
		fmt.Fprintln(a.stderr, a.style.Yellow("warning:"), w)
	}

	for _, r := range rows {
		fmt.Fprintf(a.stdout, "%s %s %s -> %s\n", a.style.Green("updated"), r.Name, r.From, r.To)
	}

	if len(rows) == 0 {
		fmt.Fprintln(a.stdout, "all plugins are up to date")
	}

	return nil
}

func (a *app) pluginsVerify() error {
	st, err := a.mustStore()
	if err != nil {
		return err
	}

	sts, err := st.Verify()
	if err != nil {
		return err
	}

	bad := 0

	for _, s := range sts {
		if !s.OK {
			bad++
		}
	}

	if a.g.json {
		a.emitJSON("molt.plugin-verify.v1", sts, nil)
	} else {
		for _, s := range sts {
			if s.OK {
				fmt.Fprintf(a.stdout, "%s %s %s\n", a.style.Green("ok     "), s.Name, s.Version)
			} else {
				fmt.Fprintf(a.stdout, "%s %s %s: %s\n", a.style.Red("FAILED "), s.Name, s.Version, s.Problem)
			}
		}

		if len(sts) == 0 {
			fmt.Fprintln(a.stdout, "no plugins installed from a registry")
		}
	}

	if bad > 0 {
		return exitError{code: ExitError}
	}

	return nil
}

// pluginsSync installs the plugin versions a bundle was scanned with, so the
// new machine reads the manifest the way the old one wrote it.
func (a *app) pluginsSync(ctx context.Context, pf *pluginFlags) error {
	_, mpath := resolveBundle(pf.bundle)

	m, err := manifest.Load(mpath)
	if err != nil {
		return err
	}

	eng, err := a.engine(ctx, "")
	if err != nil {
		return err
	}

	st, err := a.mustStore()
	if err != nil {
		return err
	}

	c, err := a.client(st, pf)
	if err != nil {
		return err
	}

	type row struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Status  string `json:"status"`
	}

	var rows []row

	failed := 0

	for _, ref := range m.Plugins {
		en, have := eng.Registry.Get(ref.Name)
		switch {
		case have && en.Source == "builtin":
			rows = append(rows, row{ref.Name, ref.Version, "built in"})

			continue
		case have && en.Plugin.Info().Version == ref.Version:
			rows = append(rows, row{ref.Name, ref.Version, "already present"})

			continue
		}

		var err error
		for _, src := range a.sources(pf) {
			_, err = st.Install(ctx, c, src, pluginstore.Request{Name: ref.Name, Version: ref.Version, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Approve: a.approver(pf)})
			if err == nil {
				break
			}
		}

		if err != nil {
			failed++

			rows = append(rows, row{ref.Name, ref.Version, "failed: " + err.Error()})

			continue
		}

		rows = append(rows, row{ref.Name, ref.Version, "installed"})
	}

	if a.g.json {
		a.emitJSON("molt.plugin-sync.v1", rows, nil)
	} else {
		for _, r := range rows {
			fmt.Fprintf(a.stdout, "%-12s %-8s %s\n", r.Name, r.Version, r.Status)
		}
	}

	if failed > 0 {
		return exitError{code: ExitError}
	}

	return nil
}
