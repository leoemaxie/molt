/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package registry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/execplugin"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// ExecManifestFile describes an executable plugin folder to BuildIndex.
//
//	name = "docker"
//	version = "0.1.0"
//	api = 1
//	description = "Docker contexts"
//	platforms = ["windows", "linux"]
//
//	[[artifact]]
//	os = "windows"
//	arch = "amd64"
//	file = "docker-windows-amd64.exe"     # in this folder; copied into the registry
//
//	[[artifact]]
//	os = "linux"
//	arch = "arm64"
//	url = "https://example.com/docker-linux-arm64"  # hosted elsewhere
//	sha256 = "..."
const ExecManifestFile = "molt-plugin.toml"

// ExecManifest is the format of ExecManifestFile.
type ExecManifest struct {
	Name        string         `toml:"name"`
	Version     string         `toml:"version"`
	API         int            `toml:"api"`
	Description string         `toml:"description"`
	Homepage    string         `toml:"homepage"`
	Platforms   []string       `toml:"platforms"`
	Artifacts   []ExecArtifact `toml:"artifact"`
}

// ExecArtifact is one build of an executable plugin.
type ExecArtifact struct {
	OS     string `toml:"os"`
	Arch   string `toml:"arch"`
	File   string `toml:"file"`
	URL    string `toml:"url"`
	SHA256 string `toml:"sha256"`
}

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// knownOS lists the operating systems an artifact may name.
var knownOS = []string{"windows", "linux", "darwin", "freebsd"}

// ParseExecManifest decodes and validates an executable plugin manifest.
func ParseExecManifest(data []byte) (*ExecManifest, error) {
	var m ExecManifest

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&m); err != nil {
		return nil, err
	}

	if m.API == 0 {
		m.API = pluginapi.APIVersion
	}

	var errs []error
	if err := plugin.ValidateInfo(pluginapi.Info{Name: m.Name, Version: m.Version, API: m.API}); err != nil {
		errs = append(errs, err)
	}

	if len(m.Artifacts) == 0 {
		errs = append(errs, errors.New("no [[artifact]] entries"))
	}

	seen := map[string]bool{}

	for i, a := range m.Artifacts {
		where := fmt.Sprintf("artifact[%d]", i)

		key := a.OS + "/" + a.Arch
		if seen[key] {
			errs = append(errs, fmt.Errorf("%s: duplicate build for %s", where, key))
		}

		seen[key] = true

		if a.OS != "" && !slices.Contains(knownOS, a.OS) {
			errs = append(errs, fmt.Errorf("%s: unknown os %q", where, a.OS))
		}

		if a.OS != "" && len(m.Platforms) > 0 && !slices.Contains(m.Platforms, a.OS) {
			errs = append(errs, fmt.Errorf("%s: os %q is not in platforms", where, a.OS))
		}

		switch {
		case (a.File == "") == (a.URL == ""):
			errs = append(errs, fmt.Errorf("%s: set exactly one of file or url", where))
		case a.File != "" && (!filepath.IsLocal(a.File) || strings.ContainsAny(a.File, `/\`)):
			errs = append(errs, fmt.Errorf("%s: file %q must be a plain file name in the plugin folder", where, a.File))
		case a.URL != "" && !strings.HasPrefix(a.URL, "https://"):
			errs = append(errs, fmt.Errorf("%s: url must use https", where))
		case a.URL != "" && !sha256Pattern.MatchString(a.SHA256):
			errs = append(errs, fmt.Errorf("%s: a url needs its sha256 (64 lowercase hex digits)", where))
		}
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	return &m, nil
}

// buildExec turns one executable plugin folder into an index entry, copying
// local builds into outDir. A folder without ExecManifestFile is skipped.
func buildExec(dir, outDir string) (Plugin, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, ExecManifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return Plugin{}, false, nil
	}

	if err != nil {
		return Plugin{}, false, err
	}

	m, err := ParseExecManifest(data)
	if err != nil {
		return Plugin{}, false, fmt.Errorf("%s: %w", ExecManifestFile, err)
	}

	entry := Plugin{
		Name: m.Name, Version: m.Version, Kind: KindExec, API: m.API,
		Description: m.Description, Homepage: m.Homepage, Platforms: m.Platforms,
	}

	for _, a := range m.Artifacts {
		if a.URL != "" {
			entry.Artifacts = append(entry.Artifacts, Artifact{OS: a.OS, Arch: a.Arch, Path: a.URL, SHA256: a.SHA256})

			continue
		}

		src := filepath.Join(dir, a.File)

		bin, err := os.ReadFile(src)
		if err != nil {
			return Plugin{}, false, err
		}

		if a.SHA256 != "" && a.SHA256 != fsutil.SHA256(bin) {
			return Plugin{}, false, fmt.Errorf("%s does not match its recorded sha256", a.File)
		}

		if a.OS == runtime.GOOS && (a.Arch == "" || a.Arch == runtime.GOARCH) {
			if err := checkDescribe(src, m); err != nil {
				return Plugin{}, false, err
			}
		}

		rel := path.Join("plugins", m.Name, m.Version, a.File)

		dst := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // a registry is published as is
			return Plugin{}, false, err
		}

		if err := fsutil.WriteFileAtomic(dst, bin, 0o755); err != nil {
			return Plugin{}, false, err
		}

		entry.Artifacts = append(entry.Artifacts, Artifact{OS: a.OS, Arch: a.Arch, Path: rel, SHA256: fsutil.SHA256(bin), Size: int64(len(bin))})
	}

	return entry, true, nil
}

// checkDescribe runs a build that matches this machine and makes sure it
// calls itself what the manifest says, so an index never lies about a binary.
func checkDescribe(bin string, m *ExecManifest) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	p, err := execplugin.Load(ctx, bin)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(bin), err)
	}

	if info := p.Info(); info.Name != m.Name || info.Version != m.Version {
		return fmt.Errorf("%s describes itself as %s %s, but %s says %s %s",
			filepath.Base(bin), info.Name, info.Version, ExecManifestFile, m.Name, m.Version)
	}

	return nil
}
