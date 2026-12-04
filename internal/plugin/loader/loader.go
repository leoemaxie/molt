/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package loader fills a registry: built in plugins first, then the
// declarative plugins bundled with Molt, then plugins installed from
// registries (verified against the lockfile), then plugin directories, where
// a plugin with the same name overrides an earlier one.
package loader

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/builtin"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/internal/pluginstore"
	"github.com/leoemaxie/molt/plugins"
)

// ExecPrefix is the file name prefix of executable plugins, as git uses
// "git-" for subcommands.
const ExecPrefix = "molt-plugin-"

// Options control loading.
type Options struct {
	Managed   *pluginstore.Store // plugins installed from registries, checked against the lockfile
	Dirs      []string           // plugin directories, searched in order
	NoBundled bool               // skip the declarative plugins bundled with Molt
	Log       *slog.Logger
}

// Load builds a registry. Problems with individual plugins are returned as
// warnings; they never stop Molt from starting.
func Load(ctx context.Context, opts Options) (*plugin.Registry, []error) {
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	reg := plugin.NewRegistry()
	builtin.Register(reg)

	var warns []error
	if !opts.NoBundled {
		warns = append(warns, loadFS(reg, plugins.Bundled, ".", log)...)
	}

	if opts.Managed != nil {
		warns = append(warns, opts.Managed.LoadInto(ctx, reg, log)...)
	}

	for _, dir := range opts.Dirs {
		warns = append(warns, LoadDir(ctx, reg, dir, log)...)
	}

	return reg, warns
}

func loadFS(reg *plugin.Registry, fsys fs.FS, dir string, log *slog.Logger) []error {
	var warns []error

	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return []error{err}
	}

	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}

		data, err := fs.ReadFile(fsys, filepath.ToSlash(filepath.Join(dir, e.Name())))
		if err != nil {
			warns = append(warns, err)

			continue
		}

		p, err := declarative.Parse(data)
		if err != nil {
			warns = append(warns, fmt.Errorf("bundled plugin %s: %w", e.Name(), err))

			continue
		}

		if _, err := reg.Add(p, plugin.SourceDeclarative, "bundled:"+e.Name()); err != nil {
			warns = append(warns, err)
		}

		log.Debug("loaded bundled plugin", "name", p.Info().Name)
	}

	return warns
}

// LoadDir loads *.toml declarative plugins and molt-plugin-* executables
// from dir. A missing directory is not an error.
func LoadDir(ctx context.Context, reg *plugin.Registry, dir string, log *slog.Logger) []error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return []error{err}
	}

	var warns []error

	for _, e := range entries {
		if e.IsDir() {
			continue
		}

		path := filepath.Join(dir, e.Name())

		var (
			p   plugin.Plugin
			src plugin.Source
			err error
		)

		switch {
		case filepath.Ext(e.Name()) == ".toml":
			p, err = declarative.Load(path)
			src = plugin.SourceDeclarative
		case strings.HasPrefix(e.Name(), ExecPrefix) && isExecutable(path, e):
			p, err = execplugin.Load(ctx, path)
			src = plugin.SourceExec
		default:
			continue
		}

		if err != nil {
			warns = append(warns, err)

			continue
		}

		replaced, err := reg.Add(p, src, path)
		if err != nil {
			warns = append(warns, err)

			continue
		}

		if replaced != nil {
			log.Info("plugin overrides an earlier one", "name", p.Info().Name, "path", path, "replaced", replaced.Source)
		}
	}

	return warns
}

func isExecutable(path string, e fs.DirEntry) bool {
	if runtime.GOOS == "windows" {
		return slices.Contains([]string{".exe", ".cmd", ".bat"}, strings.ToLower(filepath.Ext(path)))
	}

	info, err := e.Info()

	return err == nil && info.Mode()&0o111 != 0
}
