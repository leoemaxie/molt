/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package registry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/leoemaxie/molt/internal/trust"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"1.2.0", "1.10.0", -1}, {"v2.0", "2.0.0", 0}, {"1.0.1", "1.0", 1}, {"1.0.0", "1.0.0", 0}}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s vs %s: got %d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseIndexRejects(t *testing.T) {
	bad := []string{
		`{"schema":"x","plugins":[]}`,
		`{"schema":"molt.registry.v1","plugins":[{"name":"a","version":"1","kind":"weird","artifacts":[{"path":"p","sha256":"` + string(make([]byte, 0)) + `"}]}]}`,
		`{"schema":"molt.registry.v1","plugins":[{"name":"a","version":"1","kind":"exec","artifacts":[]}]}`,
		`not json`,
	}
	for _, b := range bad {
		if _, err := ParseIndex([]byte(b)); err == nil {
			t.Errorf("accepted %s", b)
		}
	}
}

func TestFindArtifactAndSearch(t *testing.T) {
	h := "0000000000000000000000000000000000000000000000000000000000000000"
	idx := &Index{Schema: IndexSchema, Plugins: []Plugin{
		{Name: "a", Version: "1.0.0", Kind: KindExec, Artifacts: []Artifact{{OS: "windows", Arch: "amd64", Path: "w", SHA256: h}, {OS: "linux", Path: "l", SHA256: h}}, Description: "alpha"},
		{Name: "a", Version: "1.10.0", Kind: KindExec, Artifacts: []Artifact{{Path: "any", SHA256: h}}},
		{Name: "b", Version: "0.1.0", Kind: KindDeclarative, Artifacts: []Artifact{{Path: "b", SHA256: h}}},
	}}

	p, ok := idx.Find("a", "")
	if !ok || p.Version != "1.10.0" {
		t.Fatalf("%+v", p)
	}

	old, _ := idx.Find("a", "1.0.0")
	if a, _ := old.ArtifactFor("windows", "amd64"); a.Path != "w" {
		t.Fatal("exact build not chosen")
	}

	if a, _ := old.ArtifactFor("linux", "arm64"); a.Path != "l" {
		t.Fatal("os wide build not chosen")
	}

	if _, ok := old.ArtifactFor("darwin", "arm64"); ok {
		t.Fatal("unexpected build")
	}

	if got := idx.Search("alpha"); len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("%+v", got)
	}

	if got := idx.Search(""); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestHTTPRegistryAndPathEscape(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "x.toml"), []byte("api = 1\nname = \"xx\"\nversion = \"1.0.0\"\ndescription = \"d\"\n[detect]\nany_command = [\"xx\"]\n"), 0o644)

	idx, err := BuildIndex(src, out, "t")
	if err != nil {
		t.Fatal(err)
	}

	data, _ := WriteIndex(out, idx)
	pub, priv, _ := trust.Generate("k")
	key, _ := trust.ParseKey(pub)
	sig, _ := trust.Sign(priv, data)
	_ = os.WriteFile(filepath.Join(out, SignatureFile), []byte(sig), 0o644)

	srv := httptest.NewServer(http.FileServer(http.Dir(out)))
	defer srv.Close()

	c := NewClient([]trust.Key{key})

	l, err := c.Load(context.Background(), Source{Location: srv.URL})
	if err != nil || l.SignedBy != "k" {
		t.Fatalf("%v %+v", err, l)
	}

	p, _ := l.Index.Find("xx", "")
	if _, err := c.Fetch(context.Background(), l.Source, p.Artifacts[0]); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Fetch(context.Background(), Source{Location: out}, Artifact{Path: "../../etc/passwd", SHA256: p.Artifacts[0].SHA256}); err == nil {
		t.Fatal("path escape accepted")
	}

	if _, err := c.Load(context.Background(), Source{Location: "http://example.com"}); err == nil {
		t.Fatal("plain http to a remote host must be refused")
	}
}
