/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package registry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin/declarative"
)

// BuildIndex creates a registry in outDir from srcDir. Each declarative
// plugin file (*.toml) and each executable plugin folder (a folder holding
// ExecManifestFile) becomes an index entry. Files are copied to
// plugins/<name>/<version>/ so old versions stay installable. Existing index
// entries are kept, which lets a maintainer add a release without losing
// history.
func BuildIndex(srcDir, outDir, name string) (*Index, error) {
	idx := &Index{Schema: IndexSchema, Name: name}

	if data, err := os.ReadFile(filepath.Join(outDir, IndexFile)); err == nil {
		old, err := ParseIndex(data)
		if err != nil {
			return nil, err
		}

		idx.Plugins = old.Plugins
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if e.IsDir() {
			entry, ok, err := buildExec(filepath.Join(srcDir, e.Name()), outDir)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", e.Name(), err)
			}

			if ok {
				idx.Plugins = slices.DeleteFunc(idx.Plugins, func(o Plugin) bool { return o.Name == entry.Name && o.Version == entry.Version })
				idx.Plugins = append(idx.Plugins, entry)
			}

			continue
		}

		if filepath.Ext(e.Name()) != ".toml" {
			continue
		}

		data, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return nil, err
		}

		p, err := declarative.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}

		info := p.Info()
		rel := fmt.Sprintf("plugins/%s/%s/%s.toml", info.Name, info.Version, info.Name)

		dst := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}

		if err := fsutil.WriteFileAtomic(dst, data, 0o644); err != nil {
			return nil, err
		}

		entry := Plugin{
			Name: info.Name, Version: info.Version, Kind: KindDeclarative, API: info.API,
			Description: info.Description, Homepage: info.Homepage, Platforms: info.Platforms,
			Artifacts: []Artifact{{Path: rel, SHA256: fsutil.SHA256(data), Size: int64(len(data))}},
		}
		idx.Plugins = slices.DeleteFunc(idx.Plugins, func(o Plugin) bool { return o.Name == entry.Name && o.Version == entry.Version })
		idx.Plugins = append(idx.Plugins, entry)
	}

	slices.SortFunc(idx.Plugins, func(a, b Plugin) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}

		return CompareVersions(a.Version, b.Version)
	})

	if _, err := json.Marshal(idx); err != nil {
		return nil, err
	}

	return idx, nil
}

// WriteIndex writes index.json in dir, the way Sign expects to read it back.
func WriteIndex(dir string, idx *Index) ([]byte, error) {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}

	data = append(data, '\n')

	return data, fsutil.WriteFileAtomic(filepath.Join(dir, IndexFile), data, 0o644)
}
