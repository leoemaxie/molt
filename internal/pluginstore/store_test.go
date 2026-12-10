/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package pluginstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"log/slog"

	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/registry"
	"github.com/leoemaxie/molt/internal/trust"
)

const rubyTOML = `api = 1
name = "ruby"
version = "1.0.0"
description = "Ruby test plugin"
[detect]
any_command = ["ruby"]
`

// makeRegistry builds a signed registry in a temp folder.
func makeRegistry(t *testing.T, sign bool) (dir string, key trust.Key) {
	t.Helper()

	src, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "ruby.toml"), []byte(rubyTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := registry.BuildIndex(src, out, "test")
	if err != nil {
		t.Fatal(err)
	}

	data, err := registry.WriteIndex(out, idx)
	if err != nil {
		t.Fatal(err)
	}

	pub, priv, _ := trust.Generate("tester")
	key, _ = trust.ParseKey(pub)

	if sign {
		sig, err := trust.Sign(priv, data)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(out, registry.SignatureFile), []byte(sig), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return out, key
}

func TestInstallVerifyRemove(t *testing.T) {
	reg, key := makeRegistry(t, true)
	st := &Store{Root: t.TempDir()}
	c := registry.NewClient([]trust.Key{key})
	ctx := context.Background()

	res, err := st.Install(ctx, c, registry.Source{Location: reg}, Request{Name: "ruby", GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}

	if res.Entry.SignedBy != "tester" || res.Entry.Version != "1.0.0" {
		t.Fatalf("%+v", res.Entry)
	}

	sts, _ := st.Verify()
	if len(sts) != 1 || !sts[0].OK {
		t.Fatalf("%+v", sts)
	}

	r := plugin.NewRegistry()
	if w := st.LoadInto(ctx, r, slog.New(slog.DiscardHandler)); len(w) != 0 {
		t.Fatal(w)
	}

	if _, ok := r.Get("ruby"); !ok {
		t.Fatal("ruby not loaded")
	}

	// Tampering is detected and the plugin is not loaded.
	path := filepath.Join(st.Dir(), "ruby.toml")
	if err := os.WriteFile(path, []byte(strings.Replace(rubyTOML, "Ruby", "Evil", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	if sts, _ := st.Verify(); sts[0].OK {
		t.Fatal("tampering not detected")
	}

	r2 := plugin.NewRegistry()
	if w := st.LoadInto(ctx, r2, slog.New(slog.DiscardHandler)); len(w) != 1 {
		t.Fatalf("want one warning, got %v", w)
	}

	if _, ok := r2.Get("ruby"); ok {
		t.Fatal("tampered plugin must not load")
	}

	if err := st.Remove("ruby"); err != nil {
		t.Fatal(err)
	}

	if lock, _ := st.ReadLock(); len(lock.Plugins) != 0 {
		t.Fatal("lock not cleared")
	}

	if err := st.Remove("ruby"); err == nil {
		t.Fatal("second remove should fail")
	}
}

func TestUnsignedAndUntrusted(t *testing.T) {
	reg, key := makeRegistry(t, false)
	ctx := context.Background()
	st := &Store{Root: t.TempDir()}

	req := Request{Name: "ruby", GOOS: "linux", GOARCH: "amd64"}
	if _, err := st.Install(ctx, registry.NewClient([]trust.Key{key}), registry.Source{Location: reg}, req); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("want unsigned refusal, got %v", err)
	}

	c := registry.NewClient(nil)
	c.AllowUnsigned = true

	res, err := st.Install(ctx, c, registry.Source{Location: reg}, req)
	if err != nil || res.Entry.SignedBy != "" {
		t.Fatalf("%v %+v", err, res)
	}

	// Signed by a key that is not trusted.
	reg2, _ := makeRegistry(t, true)

	st2 := &Store{Root: t.TempDir()}
	if _, err := st2.Install(ctx, registry.NewClient(nil), registry.Source{Location: reg2}, req); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("want untrusted refusal, got %v", err)
	}
}

func TestInstallRejectsBadHash(t *testing.T) {
	reg, key := makeRegistry(t, true)
	if err := os.WriteFile(filepath.Join(reg, "plugins", "ruby", "1.0.0", "ruby.toml"), []byte(rubyTOML+"\n# changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	st := &Store{Root: t.TempDir()}

	_, err := st.Install(context.Background(), registry.NewClient([]trust.Key{key}), registry.Source{Location: reg}, Request{Name: "ruby", GOOS: "linux", GOARCH: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("want hash mismatch, got %v", err)
	}

	if _, statErr := os.Stat(filepath.Join(st.Dir(), "ruby.toml")); statErr == nil {
		t.Fatal("bad file left behind")
	}
}

func TestInstallFileAndMissing(t *testing.T) {
	st := &Store{Root: t.TempDir()}
	f := filepath.Join(t.TempDir(), "ruby.toml")
	_ = os.WriteFile(f, []byte(rubyTOML), 0o600)

	res, err := st.InstallFile(context.Background(), f, "linux")
	if err != nil || res.Entry.Registry != "local:"+f {
		t.Fatalf("%v %+v", err, res)
	}

	reg, key := makeRegistry(t, true)

	_, err = st.Install(context.Background(), registry.NewClient([]trust.Key{key}), registry.Source{Location: reg}, Request{Name: "nope", GOOS: "linux", GOARCH: "amd64"})
	if err == nil {
		t.Fatal("want not found")
	}
}
