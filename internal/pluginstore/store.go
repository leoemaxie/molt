/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package pluginstore installs plugins from registries into a managed folder
// and pins them in a lockfile by SHA-256. Molt refuses to load a managed
// plugin whose file no longer matches the lock, so a tampered or half written
// file cannot run.
package pluginstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/internal/registry"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Names of files in the store.
const (
	LockFile    = "plugins.lock"
	ManagedDir  = "registry"
	execPrefix  = "molt-plugin-"
	lockVersion = 1
)

// LockEntry pins one installed plugin.
type LockEntry struct {
	Name     string `toml:"name" json:"name"`
	Version  string `toml:"version" json:"version"`
	Kind     string `toml:"kind" json:"kind"`
	File     string `toml:"file" json:"file"` // inside the managed folder
	SHA256   string `toml:"sha256" json:"sha256"`
	Registry string `toml:"registry" json:"registry"`
	SignedBy string `toml:"signed_by,omitempty" json:"signed_by,omitempty"`
}

// Lock is the lockfile.
type Lock struct {
	Version int         `toml:"version"`
	Plugins []LockEntry `toml:"plugin"`
}

// Get returns the entry for name.
func (l *Lock) Get(name string) (LockEntry, bool) {
	for _, e := range l.Plugins {
		if e.Name == name {
			return e, true
		}
	}

	return LockEntry{}, false
}

func (l *Lock) put(e LockEntry) {
	l.Plugins = slices.DeleteFunc(l.Plugins, func(o LockEntry) bool { return o.Name == e.Name })
	l.Plugins = append(l.Plugins, e)
	slices.SortFunc(l.Plugins, func(a, b LockEntry) int { return strings.Compare(a.Name, b.Name) })
}

// Store is a plugin folder: <Root>/plugins.lock and <Root>/registry/.
type Store struct {
	Root string
}

// Dir is where managed plugin files live.
func (s *Store) Dir() string { return filepath.Join(s.Root, ManagedDir) }

// LockPath is the lockfile path.
func (s *Store) LockPath() string { return filepath.Join(s.Root, LockFile) }

// ReadLock reads the lockfile; a missing file is an empty lock.
func (s *Store) ReadLock() (*Lock, error) {
	data, err := os.ReadFile(s.LockPath())
	if errors.Is(err, fs.ErrNotExist) {
		return &Lock{Version: lockVersion}, nil
	}

	if err != nil {
		return nil, err
	}

	var l Lock

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&l); err != nil {
		return nil, fmt.Errorf("%s: %w", s.LockPath(), err)
	}

	if l.Version != lockVersion {
		return nil, fmt.Errorf("%s: lock version %d is not supported", s.LockPath(), l.Version)
	}

	return &l, nil
}

func (s *Store) writeLock(l *Lock) error {
	l.Version = lockVersion

	data, err := toml.Marshal(l)
	if err != nil {
		return err
	}

	header := "# Written by molt. Pins installed plugins by SHA-256; edit with \"molt plugins\" commands.\n"

	return fsutil.WriteFileAtomic(s.LockPath(), append([]byte(header), data...), 0o644)
}

// Request describes an install.
type Request struct {
	Name    string
	Version string // empty means the newest
	GOOS    string
	GOARCH  string
	// Approve, when set, is called after the plugin is found and before
	// anything is downloaded. Returning an error cancels the install.
	Approve func(p registry.Plugin, signedBy string) error
}

// Result reports an install.
type Result struct {
	Entry    LockEntry
	Replaced *LockEntry
}

// Install downloads a plugin, verifies it, validates that it loads and pins
// it in the lock. Nothing is left behind when any step fails.
func (s *Store) Install(ctx context.Context, c *registry.Client, src registry.Source, req Request) (Result, error) {
	loaded, err := c.Load(ctx, src)
	if err != nil {
		return Result{}, err
	}

	p, ok := loaded.Index.Find(req.Name, req.Version)
	if !ok {
		return Result{}, fmt.Errorf("plugin %q is not in registry %s", req.Name+versionSuffix(req.Version), src.Location)
	}

	if !p.Compatible() {
		return Result{}, fmt.Errorf("%s %s needs plugin API %d; this Molt speaks %d. Update Molt", p.Name, p.Version, p.API, pluginapi.APIVersion)
	}

	if !p.Supports(req.GOOS) {
		return Result{}, fmt.Errorf("%s %s does not support %s", p.Name, p.Version, req.GOOS)
	}

	if req.Approve != nil {
		if err := req.Approve(p, loaded.SignedBy); err != nil {
			return Result{}, err
		}
	}

	art, ok := p.ArtifactFor(req.GOOS, req.GOARCH)
	if !ok {
		return Result{}, fmt.Errorf("%s %s has no build for %s/%s", p.Name, p.Version, req.GOOS, req.GOARCH)
	}

	data, err := c.Fetch(ctx, src, art)
	if err != nil {
		return Result{}, err
	}

	return s.place(ctx, p.Name, p.Version, p.Kind, data, req.GOOS, src.Location, loaded.SignedBy)
}

// InstallFile installs a local plugin file. It is recorded as unsigned.
func (s *Store) InstallFile(ctx context.Context, path, goos string) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}

	kind := registry.KindExec

	var name, version string

	if strings.EqualFold(filepath.Ext(path), ".toml") {
		kind = registry.KindDeclarative

		p, err := declarative.Parse(data)
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", path, err)
		}

		name, version = p.Info().Name, p.Info().Version
	} else {
		p, err := execplugin.Load(ctx, path)
		if err != nil {
			return Result{}, err
		}

		name, version = p.Info().Name, p.Info().Version
	}

	return s.place(ctx, name, version, kind, data, goos, "local:"+path, "")
}

func (s *Store) place(ctx context.Context, name, version, kind string, data []byte, goos, source, signedBy string) (Result, error) {
	if err := plugin.ValidateInfo(pluginapi.Info{API: pluginapi.APIVersion, Name: name, Version: version, Description: "x"}); err != nil {
		return Result{}, fmt.Errorf("plugin name %q: %w", name, err)
	}

	file := name + ".toml"
	perm := os.FileMode(0o644)

	if kind == registry.KindExec {
		file = execPrefix + name
		if goos == "windows" {
			file += ".exe"
		}

		perm = 0o755
	}

	if err := os.MkdirAll(s.Dir(), 0o750); err != nil {
		return Result{}, err
	}

	lock, err := s.ReadLock()
	if err != nil {
		return Result{}, err
	}

	target := filepath.Join(s.Dir(), file)
	// Write beside the final name, validate, then rename into place.
	staged := target + ".new"
	if err := os.WriteFile(staged, data, perm); err != nil { //nolint:gosec // G703: staged is inside the plugin folder
		return Result{}, err
	}

	if err := s.validate(ctx, staged, kind, name); err != nil {
		_ = os.Remove(staged)

		return Result{}, err
	}

	if err := os.Rename(staged, target); err != nil {
		_ = os.Remove(staged)

		return Result{}, err
	}

	entry := LockEntry{Name: name, Version: version, Kind: kind, File: file, SHA256: fsutil.SHA256(data), Registry: source, SignedBy: signedBy}

	res := Result{Entry: entry}
	if old, ok := lock.Get(name); ok {
		res.Replaced = &old
	}

	lock.put(entry)

	return res, s.writeLock(lock)
}

func (s *Store) validate(ctx context.Context, path, kind, name string) error {
	var (
		p   plugin.Plugin
		err error
	)
	if kind == registry.KindDeclarative {
		p, err = declarative.Load(path)
	} else {
		p, err = execplugin.Load(ctx, path)
	}

	if err != nil {
		return fmt.Errorf("downloaded plugin does not load: %w", err)
	}

	if got := p.Info().Name; got != name {
		return fmt.Errorf("downloaded plugin calls itself %q, expected %q", got, name)
	}

	return nil
}

// Remove deletes a managed plugin and its lock entry.
func (s *Store) Remove(name string) error {
	lock, err := s.ReadLock()
	if err != nil {
		return err
	}

	e, ok := lock.Get(name)
	if !ok {
		return fmt.Errorf("plugin %q is not installed from a registry", name)
	}

	if err := os.Remove(filepath.Join(s.Dir(), e.File)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	lock.Plugins = slices.DeleteFunc(lock.Plugins, func(o LockEntry) bool { return o.Name == name })

	return s.writeLock(lock)
}

// Status is the state of one locked plugin on disk.
type Status struct {
	LockEntry
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
}

// Verify compares every locked file with its pinned SHA-256.
func (s *Store) Verify() ([]Status, error) {
	lock, err := s.ReadLock()
	if err != nil {
		return nil, err
	}

	out := make([]Status, 0, len(lock.Plugins))
	for _, e := range lock.Plugins {
		st := Status{LockEntry: e, OK: true}

		sum, _, err := fsutil.SHA256File(filepath.Join(s.Dir(), e.File))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			st.OK, st.Problem = false, "file is missing"
		case err != nil:
			st.OK, st.Problem = false, err.Error()
		case sum != e.SHA256:
			st.OK, st.Problem = false, "file changed since it was installed"
		}

		out = append(out, st)
	}

	return out, nil
}

func versionSuffix(v string) string {
	if v == "" {
		return ""
	}

	return "@" + v
}

func sha(path string) (string, int64, error) { return fsutil.SHA256File(path) }
