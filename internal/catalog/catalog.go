/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package catalog maps the same tool across package managers, so that a
// package recorded on one operating system can be installed on another. The
// data lives in packages.toml; adding a package manager or a package is a
// data change, not a code change.
package catalog

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"
)

//go:embed packages.toml
var data []byte

// Manager is a package manager the catalog knows.
type Manager struct {
	Name    string   `toml:"name"`
	Command string   `toml:"command"` // the program it runs, such as apt-get for apt
	OS      []string `toml:"os"`
}

// Package is one tool and its name in each manager.
type Package struct {
	ID       string
	Name     string
	Commands []string
	// IDs maps a manager name to the package's names in it. The first name
	// is the one to install; the rest are aliases recognized on scan.
	IDs map[string][]string
}

// In returns the name to install with manager.
func (p Package) In(manager string) (string, bool) {
	ids := p.IDs[manager]
	if len(ids) == 0 {
		return "", false
	}

	return ids[0], true
}

// Only lists packages that belong to one operating system, such as Windows
// runtimes or drivers. Names ending in "*" match a family.
type Only struct {
	OS    string
	Names map[string][]string // manager -> names or patterns
}

// Catalog is a parsed package catalog.
type Catalog struct {
	Managers []Manager
	Prefer   map[string][]string // GOOS to manager names, most preferred first
	Packages []Package
	Only     []Only

	byName    map[string]map[string]int // manager, lowercased name -> package index
	byCommand map[string]int
}

var (
	defaultOnce sync.Once
	defaultCat  *Catalog
)

// Default returns the catalog bundled with Molt. The bundled file is checked
// by tests, so it always parses.
func Default() *Catalog {
	defaultOnce.Do(func() {
		c, err := Parse(data)
		if err != nil {
			panic("catalog: bundled packages.toml is invalid: " + err.Error())
		}

		defaultCat = c
	})

	return defaultCat
}

// Reserved package keys; every other key names a manager.
const (
	keyID       = "id"
	keyName     = "name"
	keyCommands = "commands"
	keyDistro   = "distro"
)

// distroManagers are the managers "distro" stands for.
var distroManagers = []string{"apt", "dnf", "pacman", "zypper"}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]*$`)

// Parse decodes and validates a catalog.
func Parse(raw []byte) (*Catalog, error) {
	var doc struct {
		Manager []Manager           `toml:"manager"`
		Prefer  map[string][]string `toml:"prefer"`
		Package []map[string]any    `toml:"package"`
		Only    []map[string]any    `toml:"only"`
	}

	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}

	c := &Catalog{
		Managers:  doc.Manager,
		Prefer:    doc.Prefer,
		byName:    map[string]map[string]int{},
		byCommand: map[string]int{},
	}

	var errs []error

	for _, m := range c.Managers {
		if m.Name == "" || m.Command == "" || len(m.OS) == 0 {
			errs = append(errs, fmt.Errorf("manager %q needs a name, command and os", m.Name))
		}

		if _, dup := c.byName[m.Name]; dup {
			errs = append(errs, fmt.Errorf("manager %q listed twice", m.Name))
		}

		c.byName[m.Name] = map[string]int{}
	}

	for goos, names := range c.Prefer {
		for _, n := range names {
			m, ok := c.Manager(n)
			if !ok {
				errs = append(errs, fmt.Errorf("prefer.%s: unknown manager %q", goos, n))

				continue
			}

			if !slices.Contains(m.OS, goos) {
				errs = append(errs, fmt.Errorf("prefer.%s: manager %q does not run on %s", goos, n, goos))
			}
		}
	}

	for i, raw := range doc.Package {
		p, err := c.parsePackage(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("package[%d] %v: %w", i, raw[keyID], err))

			continue
		}

		idx := len(c.Packages)
		for _, existing := range c.Packages {
			if existing.ID == p.ID {
				errs = append(errs, fmt.Errorf("package %q listed twice", p.ID))
			}
		}

		for mgr, names := range p.IDs {
			for _, n := range names {
				key := strings.ToLower(n)
				if other, dup := c.byName[mgr][key]; dup {
					errs = append(errs, fmt.Errorf("%s %q belongs to both %q and %q", mgr, n, c.Packages[other].ID, p.ID))
				}

				c.byName[mgr][key] = idx
			}
		}

		for _, cmd := range p.Commands {
			if other, dup := c.byCommand[cmd]; dup {
				errs = append(errs, fmt.Errorf("command %q is provided by both %q and %q", cmd, c.Packages[other].ID, p.ID))
			}

			c.byCommand[cmd] = idx
		}

		c.Packages = append(c.Packages, p)
	}

	for i, raw := range doc.Only {
		o := Only{Names: map[string][]string{}}
		o.OS, _ = raw["os"].(string)

		if o.OS == "" {
			errs = append(errs, fmt.Errorf("only[%d]: os is empty", i))
		}

		for key, v := range raw {
			if key == "os" {
				continue
			}

			if _, ok := c.Manager(key); !ok {
				errs = append(errs, fmt.Errorf("only[%d]: unknown manager %q", i, key))

				continue
			}

			names, err := stringList(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("only[%d].%s: %w", i, key, err))
			}

			o.Names[key] = names
		}

		c.Only = append(c.Only, o)
	}

	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}

	return c, nil
}

// OnlyOn returns the operating system a package belongs to when the catalog
// lists it as one that does not travel, such as a Windows runtime.
func (c *Catalog) OnlyOn(manager, name string) (string, bool) {
	for _, o := range c.Only {
		for _, pat := range o.Names[manager] {
			if matchName(pat, name) {
				return o.OS, true
			}
		}
	}

	return "", false
}

// matchName compares without regard to case; a trailing "*" matches any rest.
func matchName(pattern, name string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix)
	}

	return strings.EqualFold(pattern, name)
}

func (c *Catalog) parsePackage(raw map[string]any) (Package, error) {
	p := Package{IDs: map[string][]string{}}

	var errs []error

	str := func(key string) string {
		s, _ := raw[key].(string)

		return s
	}

	p.ID, p.Name = str(keyID), str(keyName)
	if !idPattern.MatchString(p.ID) {
		errs = append(errs, fmt.Errorf("id %q must be lowercase letters, digits, dots, plus and hyphens", p.ID))
	}

	if p.Name == "" {
		errs = append(errs, errors.New("name is empty"))
	}

	if v, ok := raw[keyCommands]; ok {
		cmds, err := stringList(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("commands: %w", err))
		}

		p.Commands = cmds
	}

	for key, v := range raw {
		switch key {
		case keyID, keyName, keyCommands, keyDistro:
			continue
		}

		if _, ok := c.Manager(key); !ok {
			errs = append(errs, fmt.Errorf("unknown key or manager %q", key))

			continue
		}

		names, err := stringList(v)
		if err != nil || len(names) == 0 {
			errs = append(errs, fmt.Errorf("%s: want a name or a list of names", key))

			continue
		}

		p.IDs[key] = names
	}

	if d := str(keyDistro); d != "" {
		for _, m := range distroManagers {
			if _, set := p.IDs[m]; !set {
				if _, known := c.Manager(m); known {
					p.IDs[m] = []string{d}
				}
			}
		}
	} else if _, ok := raw[keyDistro]; ok {
		errs = append(errs, errors.New("distro must be a name"))
	}

	if len(p.IDs) == 0 {
		errs = append(errs, errors.New("no manager names"))
	}

	return p, errors.Join(errs...)
}

func stringList(v any) ([]string, error) {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil, errors.New("empty name")
		}

		return []string{t}, nil
	case []any:
		out := make([]string, 0, len(t))

		for _, e := range t {
			s, ok := e.(string)
			if !ok || s == "" {
				return nil, errors.New("want strings")
			}

			out = append(out, s)
		}

		return out, nil
	}

	return nil, fmt.Errorf("want a string or a list, got %T", v)
}

// Manager returns the named manager.
func (c *Catalog) Manager(name string) (Manager, bool) {
	for _, m := range c.Managers {
		if m.Name == name {
			return m, true
		}
	}

	return Manager{}, false
}

// IsManager reports whether name is a package manager the catalog maps.
func (c *Catalog) IsManager(name string) bool {
	_, ok := c.Manager(name)

	return ok
}

// Lookup finds the package a manager calls name. Names compare without
// regard to case, as winget and most managers do.
func (c *Catalog) Lookup(manager, name string) (Package, bool) {
	i, ok := c.byName[manager][strings.ToLower(name)]
	if !ok {
		return Package{}, false
	}

	return c.Packages[i], true
}

// Get returns a package by its canonical ID.
func (c *Catalog) Get(id string) (Package, bool) {
	for _, p := range c.Packages {
		if p.ID == id {
			return p, true
		}
	}

	return Package{}, false
}

// ForCommand returns the package that provides a command.
func (c *Catalog) ForCommand(command string) (Package, bool) {
	i, ok := c.byCommand[command]
	if !ok {
		return Package{}, false
	}

	return c.Packages[i], true
}

// Preferred lists the managers to try on goos, most preferred first.
func (c *Catalog) Preferred(goos string) []string { return c.Prefer[goos] }

// Choice is where a package goes on the target machine.
type Choice struct {
	Manager string
	Name    string
	Package Package
}

// Choose picks the most preferred manager on goos that has the package and
// for which usable returns true.
func (c *Catalog) Choose(p Package, goos string, usable func(manager string) bool) (Choice, bool) {
	for _, m := range c.Preferred(goos) {
		name, ok := p.In(m)
		if ok && (usable == nil || usable(m)) {
			return Choice{Manager: m, Name: name, Package: p}, true
		}
	}

	return Choice{}, false
}
