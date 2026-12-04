/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package conformance

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/plugins"
)

// TestBundledPlugins runs every fixture against its bundled plugin, and
// insists that every bundled plugin has at least one fixture. This is the
// rule contributors follow: no plugin without a fixture.
func TestBundledPlugins(t *testing.T) {
	fixtures, err := LoadDir(plugins.Fixtures, "fixtures")
	if err != nil {
		t.Fatal(err)
	}

	entries, err := fs.ReadDir(plugins.Bundled, ".")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		data, err := fs.ReadFile(plugins.Bundled, e.Name())
		if err != nil {
			t.Fatal(err)
		}

		p, err := declarative.Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}

		name := p.Info().Name

		fx := For(fixtures, name)
		if len(fx) == 0 {
			t.Errorf("plugin %s has no fixture in plugins/fixtures", name)
		}

		for _, f := range fx {
			t.Run(name+"/"+f.Name, func(t *testing.T) {
				res := Run(context.Background(), p, f)
				for _, pr := range res.Problems {
					t.Error(pr)
				}
			})
		}
	}
}

func TestRunReportsProblems(t *testing.T) {
	p, err := declarative.Parse([]byte(`api = 1
name = "demo"
version = "1.0.0"
description = "d"
[detect]
any_command = ["demo"]
[[collect]]
kind = "runtime"
name = "demo"
command = ["demo", "--version"]
pattern = 'v(?P<version>\d+)'
`))
	if err != nil {
		t.Fatal(err)
	}

	fx, err := Parse([]byte(`plugin = "demo"
name = "wrong expectations"
[[command]]
line = "demo --version"
stdout = "v7"
[expect]
detected = false
exact = true
[[expect.item]]
id = "runtime:demo:demo"
version = "8"
[[expect.item]]
id = "runtime:demo:missing"
`))
	if err != nil {
		t.Fatal(err)
	}

	res := Run(context.Background(), p, fx)

	joined := strings.Join(res.Problems, "\n")
	for _, want := range []string{"detected = true, want false", `version = "7", want "8"`, "missing item runtime:demo:missing"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing problem %q in:\n%s", want, joined)
		}
	}
}

func TestParseRejectsUnknownKeys(t *testing.T) {
	if _, err := Parse([]byte("plugin = \"x\"\nbogus = 1\n")); err == nil {
		t.Fatal("unknown key accepted")
	}

	if _, err := Parse([]byte("name = \"x\"\n")); err == nil {
		t.Fatal("missing plugin accepted")
	}
}
