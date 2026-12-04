/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package pluginstore

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/internal/registry"
)

// LoadInto registers every locked plugin whose file still matches its pin.
// A plugin that fails verification is skipped with a warning; it never runs.
func (s *Store) LoadInto(ctx context.Context, reg *plugin.Registry, log *slog.Logger) []error {
	lock, err := s.ReadLock()
	if err != nil {
		return []error{err}
	}

	var warns []error

	for _, e := range lock.Plugins {
		path := filepath.Join(s.Dir(), e.File)

		sum, _, err := sha(path)
		if err != nil || sum != e.SHA256 {
			warns = append(warns, fmt.Errorf("plugin %s not loaded: file does not match %s; run \"molt plugins verify\" and reinstall it", e.Name, LockFile))

			continue
		}

		var p plugin.Plugin

		src := plugin.SourceDeclarative

		if e.Kind == registry.KindExec {
			p, err = execplugin.Load(ctx, path)
			src = plugin.SourceExec
		} else {
			p, err = declarative.Load(path)
		}

		if err != nil {
			warns = append(warns, err)

			continue
		}

		if _, err := reg.Add(p, src, path); err != nil {
			warns = append(warns, err)

			continue
		}

		log.Debug("loaded managed plugin", "name", e.Name, "version", e.Version)
	}

	return warns
}
