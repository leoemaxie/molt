/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package manifest

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample() *Manifest {
	m := New(Machine{OS: "windows", Arch: "amd64", Hostname: "old", ScannedAt: time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC), MoltVersion: "test"})
	last := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m.Items = []Item{
		{ID: "runtime:node:node", Kind: KindRuntime, Name: "node", Version: "20.11.1", Plugin: "node", Include: true, Attrs: map[string]string{"eol_product": "nodejs"}},
		{ID: "package:winget:Git.Git", Kind: KindPackage, Name: "Git.Git", Version: "2.47.0", Source: "winget", Plugin: "winget", Include: true},
		{ID: "config:ssh:~/.ssh/config", Kind: KindConfig, Name: "SSH config", Plugin: "ssh", Include: true, LastUsed: &last,
			Attrs: map[string]string{"target": "~/.ssh/config"}, Artifact: &Artifact{Path: "files/ssh/config", SHA256: strings.Repeat("a", 64), Size: 12}},
		{ID: "secret:ssh:~/.ssh/id_ed25519", Kind: KindSecret, Name: "SSH key", Plugin: "ssh", Include: false},
	}

	return m
}

func TestRoundTrip(t *testing.T) {
	m := sample()
	last := *m.Items[2].LastUsed

	path := filepath.Join(t.TempDir(), FileName)
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Items) != len(m.Items) {
		t.Fatalf("items: got %d, want %d", len(got.Items), len(m.Items))
	}

	idx := map[string]Item{}
	for _, it := range got.Items {
		idx[it.ID] = it
	}

	cfg := idx["config:ssh:~/.ssh/config"]
	if cfg.Artifact == nil || cfg.Artifact.Path != "files/ssh/config" || cfg.LastUsed == nil || !cfg.LastUsed.Equal(last) {
		t.Errorf("config item lost data: %+v", cfg)
	}

	if idx["secret:ssh:~/.ssh/id_ed25519"].Include {
		t.Error("include = false was not preserved")
	}

	if !got.Machine.ScannedAt.Equal(m.Machine.ScannedAt) {
		t.Errorf("scanned_at: got %v", got.Machine.ScannedAt)
	}
}

func TestMarshalIsDeterministic(t *testing.T) {
	a, _ := sample().Marshal()
	m := sample()
	m.Items[0], m.Items[3] = m.Items[3], m.Items[0]

	b, _ := m.Marshal()
	if string(a) != string(b) {
		t.Error("item order should not change the output")
	}
}

func TestParseRejects(t *testing.T) {
	tests := map[string]string{
		"missing schema": "[machine]\nos = 'linux'\n",
		"newer schema":   "schema = 99\n",
		"unknown field":  "schema = 1\ntypo = true\n[machine]\nos='x'\narch='x'\nhostname='x'\nscanned_at=2026-01-01T00:00:00Z\nmolt_version='x'\n",
	}
	for name, doc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Manifest)
		want string
	}{
		{"duplicate id", func(m *Manifest) { m.Items[1].ID = m.Items[0].ID }, "duplicate id"},
		{"bad kind", func(m *Manifest) { m.Items[0].Kind = "gadget" }, "unknown kind"},
		{"bad id", func(m *Manifest) { m.Items[0].ID = "node" }, "kind:plugin:name"},
		{"escaping artifact", func(m *Manifest) { m.Items[2].Artifact.Path = "../../etc/passwd" }, "inside the bundle"},
		{"secret with artifact", func(m *Manifest) { m.Items[3].Artifact = &Artifact{Path: "files/x"} }, "cannot carry"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := sample()
			tt.edit(m)

			err := m.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}

	if err := sample().Validate(); err != nil {
		t.Fatalf("sample should be valid: %v", err)
	}
}

func TestSchemaIsJSON(t *testing.T) {
	if !strings.Contains(string(JSONSchema), `"title": "Molt manifest"`) {
		t.Fatal("schema not embedded")
	}
}

func TestShares(t *testing.T) {
	base := func() *Manifest {
		m := New(Machine{OS: "windows", Arch: "amd64"})
		m.Shares = []Share{{Name: "node-npm-cache", Plugin: "node", Path: "~/.npm", Files: 1, Bytes: 5}}

		return m
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("valid share rejected: %v", err)
	}

	bad := map[string]func(*Manifest){
		"outside home":   func(m *Manifest) { m.Shares[0].Path = "/etc" },
		"escapes home":   func(m *Manifest) { m.Shares[0].Path = "~/../x" },
		"reserved name":  func(m *Manifest) { m.Shares[0].Name = "bundle" },
		"bad characters": func(m *Manifest) { m.Shares[0].Name = "Has Space" },
		"no plugin":      func(m *Manifest) { m.Shares[0].Plugin = "" },
		"duplicate":      func(m *Manifest) { m.Shares = append(m.Shares, m.Shares[0]) },
	}
	for name, mutate := range bad {
		m := base()
		mutate(m)

		if err := m.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	m := base()
	m.Shares = append(m.Shares, Share{Name: "a-cache", Plugin: "p", Path: "~/a"})

	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	back, err := Parse(data)
	if err != nil || len(back.Shares) != 2 || back.Shares[0].Name != "a-cache" {
		t.Fatalf("round trip: %v %+v", err, back.Shares)
	}
}
