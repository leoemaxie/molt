/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package registry

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/plugins"
)

// TestRepositoryRegistryIsCurrent fails when plugins/*.toml changed but
// registry/ was not regenerated. Fix with "make registry".
func TestRepositoryRegistryIsCurrent(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "registry", IndexFile))
	if err != nil {
		t.Fatalf("registry/index.json missing: run make registry (%v)", err)
	}

	idx, err := ParseIndex(data)
	if err != nil {
		t.Fatal(err)
	}

	entries, _ := fs.ReadDir(plugins.Bundled, ".")
	for _, e := range entries {
		raw, _ := fs.ReadFile(plugins.Bundled, e.Name())

		p, err := declarative.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}

		info := p.Info()

		got, ok := idx.Find(info.Name, info.Version)
		if !ok || got.Artifacts[0].SHA256 != fsutil.SHA256(raw) {
			t.Errorf("registry/ is stale for %s %s; run make registry", info.Name, info.Version)
		}
	}
}
