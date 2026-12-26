/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package registry reads plugin registries. A registry is a folder or a web
// location holding index.json, an optional detached signature index.json.sig
// and the plugin files the index points to. A Git repository served over
// HTTPS is a valid registry.
package registry

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/trust"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// File names inside a registry.
const (
	IndexFile     = "index.json"
	SignatureFile = "index.json.sig"
	IndexSchema   = "molt.registry.v1"
)

// DefaultSource is used when the user names no registry.
const DefaultSource = "https://raw.githubusercontent.com/leoemaxie/molt-registry/main"

// maxDownload bounds any single download.
const maxDownload = 64 << 20

// Plugin kinds in an index.
const (
	KindDeclarative = "declarative"
	KindExec        = "exec"
)

// Index lists the plugins of one registry.
type Index struct {
	Schema  string   `json:"schema"`
	Name    string   `json:"name"`
	Plugins []Plugin `json:"plugins"`
}

// Plugin is one version of one plugin.
type Plugin struct {
	Name        string     `json:"name"`
	Version     string     `json:"version"`
	Kind        string     `json:"kind"`
	API         int        `json:"api"`
	Description string     `json:"description,omitempty"`
	Homepage    string     `json:"homepage,omitempty"`
	Platforms   []string   `json:"platforms,omitempty"`
	Artifacts   []Artifact `json:"artifacts"`
}

// Artifact is a downloadable file. An empty OS or Arch matches any.
type Artifact struct {
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	Path   string `json:"path"` // relative to the registry, or an absolute https URL
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
}

// ParseIndex decodes and validates an index.
func ParseIndex(data []byte) (*Index, error) {
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}

	if idx.Schema != IndexSchema {
		return nil, fmt.Errorf("index: schema %q, want %q", idx.Schema, IndexSchema)
	}

	seen := map[string]bool{}

	for _, p := range idx.Plugins {
		key := p.Name + "@" + p.Version
		switch {
		case p.Name == "" || p.Version == "":
			return nil, errors.New("index: plugin without name or version")
		case seen[key]:
			return nil, fmt.Errorf("index: duplicate %s", key)
		case p.Kind != KindDeclarative && p.Kind != KindExec:
			return nil, fmt.Errorf("index: %s has unknown kind %q", key, p.Kind)
		case len(p.Artifacts) == 0:
			return nil, fmt.Errorf("index: %s has no artifacts", key)
		}

		for _, a := range p.Artifacts {
			if a.Path == "" || len(a.SHA256) != 64 {
				return nil, fmt.Errorf("index: %s has an artifact without path or sha256", key)
			}
		}

		seen[key] = true
	}

	return &idx, nil
}

// Find returns the plugin with the highest version, or the exact version when
// version is not empty.
func (i *Index) Find(name, version string) (Plugin, bool) {
	var best Plugin

	found := false

	for _, p := range i.Plugins {
		if p.Name != name || (version != "" && p.Version != version) {
			continue
		}

		if !found || CompareVersions(p.Version, best.Version) > 0 {
			best, found = p, true
		}
	}

	return best, found
}

// Search returns plugins whose name or description contains query, newest
// version of each, ordered by name.
func (i *Index) Search(query string) []Plugin {
	query = strings.ToLower(query)
	newest := map[string]Plugin{}

	for _, p := range i.Plugins {
		if query != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Description), query) {
			continue
		}

		if cur, ok := newest[p.Name]; !ok || CompareVersions(p.Version, cur.Version) > 0 {
			newest[p.Name] = p
		}
	}

	out := make([]Plugin, 0, len(newest))
	for _, p := range newest {
		out = append(out, p)
	}

	slices.SortFunc(out, func(a, b Plugin) int { return cmp.Compare(a.Name, b.Name) })

	return out
}

// ArtifactFor picks the artifact for an OS and architecture.
func (p Plugin) ArtifactFor(goos, goarch string) (Artifact, bool) {
	var generic *Artifact

	for i, a := range p.Artifacts {
		switch {
		case a.OS == goos && a.Arch == goarch:
			return a, true
		case a.OS == goos && a.Arch == "" && generic == nil, a.OS == "" && a.Arch == "" && generic == nil:
			generic = &p.Artifacts[i]
		}
	}

	if generic != nil {
		return *generic, true
	}

	return Artifact{}, false
}

// Supports reports whether the plugin lists goos, or lists no platforms.
func (p Plugin) Supports(goos string) bool {
	return len(p.Platforms) == 0 || slices.Contains(p.Platforms, goos)
}

// Compatible reports whether this Molt can run the plugin's API version.
func (p Plugin) Compatible() bool { return p.API <= pluginapi.APIVersion }

// CompareVersions orders dotted numeric versions; non numeric parts compare
// as text.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		x, y := "0", "0"
		if i < len(pa) {
			x = pa[i]
		}

		if i < len(pb) {
			y = pb[i]
		}

		var nx, ny int

		_, ex := fmt.Sscanf(x, "%d", &nx)
		_, ey := fmt.Sscanf(y, "%d", &ny)

		var c int
		if ex == nil && ey == nil {
			c = cmp.Compare(nx, ny)
		} else {
			c = cmp.Compare(x, y)
		}

		if c != 0 {
			return c
		}
	}

	return 0
}

// Source is a registry location: a directory, or an http(s) base URL.
type Source struct {
	Location string
}

// Client downloads from registries and verifies what it gets.
type Client struct {
	HTTP *http.Client
	Keys []trust.Key
	// AllowUnsigned accepts an index with no signature or one signed by an
	// unknown key. Artifacts are still checked against the index hashes.
	AllowUnsigned bool
}

// NewClient returns a Client with default timeouts.
func NewClient(keys []trust.Key) *Client {
	return &Client{HTTP: &http.Client{Timeout: 2 * time.Minute}, Keys: keys}
}

// Loaded is an index together with how it was authenticated.
type Loaded struct {
	Source   Source
	Index    *Index
	SignedBy string // key name or id; empty when unsigned
}

// Load fetches and verifies a registry index.
func (c *Client) Load(ctx context.Context, src Source) (*Loaded, error) {
	data, err := c.read(ctx, src, IndexFile)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", src.Location, err)
	}

	idx, err := ParseIndex(data)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", src.Location, err)
	}

	l := &Loaded{Source: src, Index: idx}

	sig, sigErr := c.read(ctx, src, SignatureFile)
	if sigErr == nil {
		k, err := trust.Verify(c.Keys, data, string(sig))
		if err == nil {
			l.SignedBy = cmp.Or(k.Name, k.ID)

			return l, nil
		}

		if !c.AllowUnsigned {
			return nil, fmt.Errorf("registry %s: %w; add its key with --trust-key or use --allow-unsigned", src.Location, err)
		}

		return l, nil
	}

	if !c.AllowUnsigned {
		return nil, fmt.Errorf("registry %s is not signed; use --allow-unsigned to install from it anyway", src.Location)
	}

	return l, nil
}

// Fetch downloads an artifact and checks its SHA-256 against the index.
func (c *Client) Fetch(ctx context.Context, src Source, a Artifact) ([]byte, error) {
	data, err := c.read(ctx, src, a.Path)
	if err != nil {
		return nil, err
	}

	if got := fsutil.SHA256(data); got != strings.ToLower(a.SHA256) {
		return nil, fmt.Errorf("%s: sha256 is %s, index says %s", a.Path, got, a.SHA256)
	}

	return data, nil
}

func (c *Client) read(ctx context.Context, src Source, rel string) ([]byte, error) {
	loc := strings.TrimSuffix(src.Location, "/"+IndexFile)

	if strings.HasPrefix(rel, "https://") {
		return c.get(ctx, rel)
	}

	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return nil, fmt.Errorf("artifact path %q leaves the registry", rel)
	}

	if u, err := url.Parse(loc); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		segs := strings.Split(filepath.ToSlash(clean), "/")
		for i, seg := range segs {
			segs[i] = url.PathEscape(seg)
		}

		full, err := url.JoinPath(loc, segs...) //nolint:gosec // G125: segments are cleaned, checked for traversal, and escaped
		if err != nil {
			return nil, err
		}

		return c.get(ctx, full)
	}

	f, err := os.Open(filepath.Join(loc, clean))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return readLimited(f)
}

func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}

	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopback(u.Hostname())) {
		return nil, fmt.Errorf("%s: only https is allowed", rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "molt")

	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", rawURL, resp.Status)
	}

	return readLimited(resp.Body)
}

func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
	if err != nil {
		return nil, err
	}

	if len(data) > maxDownload {
		return nil, fmt.Errorf("file is larger than %d MiB", maxDownload>>20)
	}

	return data, nil
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
