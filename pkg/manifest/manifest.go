/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package manifest defines the manifest: a readable, versioned description
// of a developer environment which moves between machines.
//
// The manifest records intent e.g ("Node 20 through mise", "this VS Code
// extension") rather than operating system commands.
// Any platform adapter that understands an item can replay it.
package manifest

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/leoemaxie/molt/internal/fsutil"
)

// SchemaVersion is the manifest schema this build reads and writes.
const SchemaVersion = 1

// FileName is the manifest file name inside a bundle directory.
const FileName = "molt.toml"

// FilesDir is the bundle folder that holds captured configuration files.
const FilesDir = "files"

// Kind classifies an item.
type Kind string

// Item kinds.
const (
	KindRuntime   Kind = "runtime"   // a language runtime or SDK, such as Node or Go
	KindPackage   Kind = "package"   // something a package manager installed
	KindTool      Kind = "tool"      // a standalone developer tool
	KindExtension Kind = "extension" // an editor or IDE extension
	KindConfig    Kind = "config"    // a configuration value or captured file
	KindEnv       Kind = "env"       // an environment variable or PATH entry
	KindRepo      Kind = "repo"      // a source repository
	KindSecret    Kind = "secret"    // the location of a secret; never its value
)

// Kinds lists every valid kind in a stable order.
var Kinds = []Kind{KindRuntime, KindPackage, KindTool, KindExtension, KindConfig, KindEnv, KindRepo, KindSecret}

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// Manifest is the full description of one machine's environment.
type Manifest struct {
	Schema  int         `toml:"schema" json:"schema"`
	Machine Machine     `toml:"machine" json:"machine"`
	Plugins []PluginRef `toml:"plugins,omitempty" json:"plugins,omitempty"`
	// Shares are folders on the old machine, such as package caches, that the
	// new machine can fetch over the local network instead of downloading
	// again. The manifest records where they are and how big they are; the
	// bytes travel through "molt serve" and "molt pull".
	Shares []Share `toml:"shares,omitempty" json:"shares,omitempty"`
	Items  []Item  `toml:"items" json:"items"`
}

// Share describes one folder offered for transfer.
type Share struct {
	Name        string `toml:"name" json:"name"`                                   // unique, "plugin-name"
	Plugin      string `toml:"plugin" json:"plugin"`                               // who offered it
	Description string `toml:"description,omitempty" json:"description,omitempty"` // shown to the person choosing
	Path        string `toml:"path" json:"path"`                                   // portable, always under "~/"
	Files       int    `toml:"files" json:"files"`
	Bytes       int64  `toml:"bytes" json:"bytes"`
}

// Machine describes the machine a manifest was scanned from.
type Machine struct {
	OS          string    `toml:"os" json:"os"`
	Arch        string    `toml:"arch" json:"arch"`
	Hostname    string    `toml:"hostname" json:"hostname"`
	ScannedAt   time.Time `toml:"scanned_at" json:"scanned_at"`
	MoltVersion string    `toml:"molt_version" json:"molt_version"`
}

// PluginRef records a plugin that contributed items, so that the new machine can
// load the same plugin version.
type PluginRef struct {
	Name    string `toml:"name" json:"name"`
	Version string `toml:"version" json:"version"`
	Source  string `toml:"source" json:"source"`
}

// Item is one thing worth carrying to the new machine.
type Item struct {
	ID       string            `toml:"id" json:"id"`
	Kind     Kind              `toml:"kind" json:"kind"`
	Name     string            `toml:"name" json:"name"`
	Version  string            `toml:"version,omitempty" json:"version,omitempty"`
	Source   string            `toml:"source,omitempty" json:"source,omitempty"`
	Plugin   string            `toml:"plugin" json:"plugin"`
	Include  bool              `toml:"include" json:"include"`
	LastUsed *time.Time        `toml:"last_used,omitempty" json:"last_used,omitempty"`
	Note     string            `toml:"note,omitempty" json:"note,omitempty"`
	Attrs    map[string]string `toml:"attrs,omitempty,inline" json:"attrs,omitempty"`
	Artifact *Artifact         `toml:"artifact,omitempty,inline" json:"artifact,omitempty"`
}

// Artifact points at the bytes behind an item: a captured file in the bundle,
// or an installer to download.
type Artifact struct {
	Path   string `toml:"path,omitempty" json:"path,omitempty"`
	URL    string `toml:"url,omitempty" json:"url,omitempty"`
	SHA256 string `toml:"sha256,omitempty" json:"sha256,omitempty"`
	Size   int64  `toml:"size,omitempty" json:"size,omitempty"`
}

// ItemID builds the conventional item ID "kind:plugin:name".
func ItemID(kind Kind, plugin, name string) string {
	return string(kind) + ":" + plugin + ":" + name
}

// New returns an empty manifest for the given machine.
func New(m Machine) *Manifest {
	return &Manifest{Schema: SchemaVersion, Machine: m}
}

// Load reads and validates a manifest file.
func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return Parse(data)
}

// Parse decodes and validates a manifest. Unknown fields are rejected so that
// typos surface instead of being silently ignored.
func Parse(data []byte) (*Manifest, error) {
	var probe struct {
		Schema int `toml:"schema"`
	}

	if err := toml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}

	switch {
	case probe.Schema == 0:
		return nil, errors.New("manifest: missing schema version")
	case probe.Schema > SchemaVersion:
		return nil, fmt.Errorf("manifest: schema %d is newer than this Molt supports (%d); upgrade Molt", probe.Schema, SchemaVersion)
	}

	var m Manifest

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}

	if err := m.Validate(); err != nil {
		return nil, err
	}

	return &m, nil
}

const header = `# Molt manifest.
# Review it and set include = false on anything you do not want to carry over.
# Then run "molt plan" and "molt apply" on the new machine.

`

// Marshal encodes the manifest as TOML with a short header comment.
func (m *Manifest) Marshal() ([]byte, error) {
	m.Normalize()

	var buf bytes.Buffer
	buf.WriteString(header)
	enc := toml.NewEncoder(&buf)
	enc.SetIndentTables(false)

	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("manifest: encode: %w", err)
	}

	return buf.Bytes(), nil
}

// Save validates the manifest and writes it atomically.
func (m *Manifest) Save(path string) error {
	if err := m.Validate(); err != nil {
		return err
	}

	data, err := m.Marshal()
	if err != nil {
		return err
	}

	return fsutil.WriteFileAtomic(path, data, 0o644)
}

// Normalize sorts plugins and items so that manifests diff cleanly.
func (m *Manifest) Normalize() {
	m.Schema = SchemaVersion
	slices.SortFunc(m.Plugins, func(a, b PluginRef) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(m.Shares, func(a, b Share) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortStableFunc(m.Items, func(a, b Item) int {
		return cmp.Or(
			cmp.Compare(a.Plugin, b.Plugin),
			cmp.Compare(kindOrder(a.Kind), kindOrder(b.Kind)),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.ID, b.ID),
		)
	})
}

func kindOrder(k Kind) int {
	if i := slices.Index(Kinds, k); i >= 0 {
		return i
	}

	return len(Kinds)
}

var idPattern = regexp.MustCompile(`^[a-z]+:[a-z0-9][a-z0-9-]*:\S.*$`)

var sharePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// Validate checks structural rules. It returns every problem found, joined.
func (m *Manifest) Validate() error {
	var errs []error
	if m.Schema != SchemaVersion {
		errs = append(errs, fmt.Errorf("schema is %d, want %d", m.Schema, SchemaVersion))
	}

	seen := make(map[string]bool, len(m.Items))
	for i, it := range m.Items {
		where := fmt.Sprintf("items[%d] %q", i, it.ID)
		switch {
		case it.ID == "":
			errs = append(errs, fmt.Errorf("items[%d]: id is empty", i))
		case !idPattern.MatchString(it.ID):
			errs = append(errs, fmt.Errorf("%s: id must look like kind:plugin:name", where))
		case seen[it.ID]:
			errs = append(errs, fmt.Errorf("%s: duplicate id", where))
		}

		seen[it.ID] = true
		if !it.Kind.Valid() {
			errs = append(errs, fmt.Errorf("%s: unknown kind %q", where, it.Kind))
		}

		if it.Name == "" {
			errs = append(errs, fmt.Errorf("%s: name is empty", where))
		}

		if it.Plugin == "" {
			errs = append(errs, fmt.Errorf("%s: plugin is empty", where))
		}

		if a := it.Artifact; a != nil {
			if it.Kind == KindSecret {
				errs = append(errs, fmt.Errorf("%s: secret items cannot carry an artifact", where))
			}

			if a.Path != "" && !filepath.IsLocal(filepath.FromSlash(a.Path)) {
				errs = append(errs, fmt.Errorf("%s: artifact path %q must stay inside the bundle", where, a.Path))
			}
		}
	}

	seenShare := map[string]bool{}

	for i, sh := range m.Shares {
		where := fmt.Sprintf("shares[%d] %q", i, sh.Name)
		switch {
		case !sharePattern.MatchString(sh.Name) || sh.Name == "bundle":
			errs = append(errs, fmt.Errorf("%s: name must be lowercase letters, digits, dots, dashes, and not \"bundle\"", where))
		case seenShare[sh.Name]:
			errs = append(errs, fmt.Errorf("%s: duplicate name", where))
		}

		seenShare[sh.Name] = true
		if rest, ok := strings.CutPrefix(sh.Path, "~/"); !ok || rest == "" || !filepath.IsLocal(filepath.FromSlash(rest)) {
			errs = append(errs, fmt.Errorf("%s: path %q must be a folder under ~/", where, sh.Path))
		}

		if sh.Plugin == "" {
			errs = append(errs, fmt.Errorf("%s: plugin is empty", where))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("manifest is invalid: %w", errors.Join(errs...))
	}

	return nil
}

// Included returns the items marked include = true.
func (m *Manifest) Included() []Item {
	out := make([]Item, 0, len(m.Items))
	for _, it := range m.Items {
		if it.Include {
			out = append(out, it)
		}
	}

	return out
}

// ByPlugin groups items by plugin name, preserving order.
func ByPlugin(items []Item) map[string][]Item {
	out := make(map[string][]Item)
	for _, it := range items {
		out[it.Plugin] = append(out[it.Plugin], it)
	}

	return out
}
