/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package manifest

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite frozen copies in testdata")

// TestSchemaIsFrozen keeps manifest schema 1 stable, as Molt 1.0 promises.
// The frozen copy changes only for an additive change (a new optional
// field) reviewed as such; anything else needs schema 2, a migration in
// Parse, and a new frozen copy beside this one.
func TestSchemaIsFrozen(t *testing.T) {
	frozen := filepath.Join("testdata", "schema.v1.json")
	if *update {
		if err := os.WriteFile(frozen, JSONSchema, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(frozen)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(JSONSchema, []byte("\r\n"), []byte("\n"))) {
		t.Fatal("schema.json changed. Schema 1 is frozen: only add optional fields, then run go test ./pkg/manifest -update and say so in CHANGELOG.md. Removing or renaming a field needs schema 2.")
	}

	if SchemaVersion != 1 {
		t.Fatalf("SchemaVersion = %d; add a frozen copy for it", SchemaVersion)
	}
}

// TestSchemaDescribesTheTypes fails when a Go field has no place in the
// JSON Schema, or the schema names a field the types do not have, so the
// two cannot drift apart.
func TestSchemaDescribesTheTypes(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(JSONSchema, &doc); err != nil {
		t.Fatal(err)
	}

	props := func(path ...string) []string {
		var cur any = doc
		for _, p := range path {
			cur = cur.(map[string]any)[p]
		}

		var keys []string
		for k := range cur.(map[string]any)["properties"].(map[string]any) {
			keys = append(keys, k)
		}

		slices.Sort(keys)

		return keys
	}

	for _, c := range []struct {
		typ  any
		path []string
	}{
		{Manifest{}, nil},
		{Machine{}, []string{"properties", "machine"}},
		{PluginRef{}, []string{"properties", "plugins", "items"}},
		{Share{}, []string{"properties", "shares", "items"}},
		{Item{}, []string{"$defs", "item"}},
		{Artifact{}, []string{"$defs", "item", "properties", "artifact"}},
	} {
		var fields []string

		rt := reflect.TypeOf(c.typ)
		for i := range rt.NumField() {
			name, _, _ := strings.Cut(rt.Field(i).Tag.Get("toml"), ",")
			fields = append(fields, name)
		}

		slices.Sort(fields)

		if got := props(c.path...); !slices.Equal(fields, got) {
			t.Errorf("%s: Go fields %v, schema properties %v", rt.Name(), fields, got)
		}
	}
}
