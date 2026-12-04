/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package plugin defines how the core talks to plugins and keeps the
// registry of loaded plugins. Built in plugins implement the interfaces here
// directly; declarative and executable plugins are adapted to them.
package plugin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"time"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Plugin is anything that describes itself. Capabilities come from the
// optional interfaces below.
type Plugin interface {
	Info() pluginapi.Info
}

// Detector reports whether the plugin is relevant on this machine.
type Detector interface {
	Detect(ctx context.Context, env *Env) (bool, error)
}

// Collector returns the items found on this machine.
type Collector interface {
	Collect(ctx context.Context, env *Env) ([]manifest.Item, error)
}

// Planner proposes actions that recreate items on this machine. It must not
// change anything; it may read the machine to mark actions satisfied.
type Planner interface {
	Plan(ctx context.Context, env *Env, items []manifest.Item) ([]pluginapi.Action, error)
}

// Sharer offers folders for transfer over the local network, such as package
// caches that make installs on the new machine skip downloads.
type Sharer interface {
	Shares(ctx context.Context, env *Env) ([]pluginapi.ShareSpec, error)
}

// Checker reports doctor findings about this machine and a manifest.
type Checker interface {
	Doctor(ctx context.Context, env *Env, m *manifest.Manifest) ([]pluginapi.Finding, error)
}

// As returns p as capability T when it both implements T and, if it lists
// capabilities, declares c.
func As[T any](p Plugin, c pluginapi.Capability) (T, bool) {
	t, ok := p.(T)
	if !ok {
		return t, false
	}

	info := p.Info()
	if len(info.Capabilities) > 0 && !info.Has(c) {
		var zero T

		return zero, false
	}

	return t, true
}

// Env is everything a plugin may use. Plugins never reach for globals.
type Env struct {
	Platform  platform.Platform
	Runner    runner.Runner
	Log       *slog.Logger
	BundleDir string // scan: where captured files go; plan: where they come from. Empty means do not write.
	RepoRoots []string
	RepoDepth int
	// ExactVersions asks installers to install the versions recorded in the
	// bundle, falling back to the latest where a version is no longer offered.
	ExactVersions bool
	Now           func() time.Time
}

// MaxCaptureSize bounds files captured into a bundle.
const MaxCaptureSize = 1 << 20

// ErrTooLarge is returned when a file is too large to capture.
var ErrTooLarge = errors.New("file is larger than 1 MiB")

// SecretsError is returned by Capture when a file holds credentials.
type SecretsError struct {
	Path    string
	Matches []secrets.Match
}

func (e *SecretsError) Error() string {
	return fmt.Sprintf("%s holds %d suspected secret(s); not captured", e.Path, len(e.Matches))
}

// Capture copies a configuration file into the bundle under
// files/<plugin>/<name> and returns its artifact. Files that hold suspected
// secrets are refused with *SecretsError, so credentials never travel.
func (e *Env) Capture(pluginName, name, src string) (*manifest.Artifact, error) {
	fi, err := os.Stat(src)
	if err != nil {
		return nil, err
	}

	if fi.Size() > MaxCaptureSize {
		return nil, ErrTooLarge
	}

	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}

	if m := secrets.Scan(data); len(m) > 0 {
		return nil, &SecretsError{Path: src, Matches: m}
	}

	rel := path.Join(manifest.FilesDir, pluginName, filepath.ToSlash(name))
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return nil, fmt.Errorf("capture name %q escapes the bundle", name)
	}

	a := &manifest.Artifact{Path: rel, SHA256: fsutil.SHA256(data), Size: int64(len(data))}
	if e.BundleDir != "" {
		if err := fsutil.WriteFileAtomic(filepath.Join(e.BundleDir, filepath.FromSlash(rel)), data, 0o644); err != nil {
			return nil, err
		}
	}

	return a, nil
}

// BundlePath resolves a bundle-relative artifact path.
func (e *Env) BundlePath(rel string) string {
	return filepath.Join(e.BundleDir, filepath.FromSlash(rel))
}

// Home is a shortcut for the platform home directory.
func (e *Env) Home() string { return e.Platform.Home() }

// Has reports whether a command is on PATH.
func (e *Env) Has(command string) bool { return runner.Has(e.Runner, command) }

// Time returns the current time, overridable in tests.
func (e *Env) Time() time.Time {
	if e.Now != nil {
		return e.Now()
	}

	return time.Now()
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ValidateInfo checks plugin metadata before a plugin is registered.
func ValidateInfo(info pluginapi.Info) error {
	var errs []error
	if !namePattern.MatchString(info.Name) {
		errs = append(errs, fmt.Errorf("name %q must be lowercase letters, digits and hyphens", info.Name))
	}

	if info.API != pluginapi.APIVersion {
		errs = append(errs, fmt.Errorf("plugin targets API %d; this Molt speaks API %d", info.API, pluginapi.APIVersion))
	}

	if info.Version == "" {
		errs = append(errs, errors.New("version is empty"))
	}

	for _, c := range info.Capabilities {
		switch c {
		case pluginapi.CapDetect, pluginapi.CapCollect, pluginapi.CapPlan, pluginapi.CapDoctor, pluginapi.CapShare:
		default:
			errs = append(errs, fmt.Errorf("unknown capability %q", c))
		}
	}

	return errors.Join(errs...)
}
