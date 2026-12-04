/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package eol answers whether a runtime version still receives updates. It
// ships with a bundled snapshot of endoflife.date data so doctor works
// offline.
package eol

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

//go:embed data.json
var bundled []byte

// Cycle is one release line of a product, such as Node 20 or Python 3.12.
type Cycle struct {
	Cycle string `json:"cycle"`
	EOL   string `json:"eol"` // YYYY-MM-DD, or "" while supported
}

type dataset struct {
	Source   string             `json:"source"`
	Snapshot string             `json:"snapshot"`
	Aliases  map[string]string  `json:"aliases"`
	Products map[string][]Cycle `json:"products"`
}

var (
	once sync.Once
	data dataset
)

func load() {
	once.Do(func() {
		if err := json.Unmarshal(bundled, &data); err != nil {
			panic("eol: bundled data is invalid: " + err.Error())
		}
	})
}

// Status is the support status of one version.
type Status struct {
	Product string
	Cycle   string
	EOL     time.Time // zero while supported
	Known   bool
}

// Ended reports whether support ended before now.
func (s Status) Ended(now time.Time) bool { return !s.EOL.IsZero() && !now.Before(s.EOL) }

// EndsWithin reports whether support ends within d of now (and has not ended).
func (s Status) EndsWithin(now time.Time, d time.Duration) bool {
	return !s.EOL.IsZero() && now.Before(s.EOL) && s.EOL.Sub(now) <= d
}

// Product resolves a runtime name (node, python3, golang) to a product key.
func Product(name string) string {
	load()

	n := strings.ToLower(name)
	if p, ok := data.Aliases[n]; ok {
		return p
	}

	return n
}

// Lookup finds the release cycle that a version belongs to. The longest
// cycle that prefixes the version on a dot boundary wins, so "3.10.4"
// matches Python "3.10" and not "3.1".
func Lookup(product, version string) Status {
	load()

	product = Product(product)
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	st := Status{Product: product}
	best := ""

	var match Cycle

	for _, c := range data.Products[product] {
		if (version == c.Cycle || strings.HasPrefix(version, c.Cycle+".")) && len(c.Cycle) > len(best) {
			best, match = c.Cycle, c
		}
	}

	if best == "" {
		return st
	}

	st.Cycle, st.Known = match.Cycle, true
	if match.EOL != "" {
		if t, err := time.Parse(time.DateOnly, match.EOL); err == nil {
			st.EOL = t
		}
	}

	return st
}

// Snapshot returns the date the bundled data was taken.
func Snapshot() string {
	load()

	return data.Snapshot
}
