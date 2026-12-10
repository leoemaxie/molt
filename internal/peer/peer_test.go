/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()

	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func start(t *testing.T, src string) (*Server, string) {
	t.Helper()

	srv, err := NewServer(ServerOptions{Name: "old", Version: "test",
		Shares: []Share{{Name: "npm-cache", Description: "npm", Dir: src}}})
	if err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { _ = srv.Serve(ctx, ln); close(done) }()

	t.Cleanup(func() { cancel(); <-done })

	return srv, ln.Addr().String()
}

func TestRoundTripSkipChangeResume(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, src, "a.txt", "alpha")
	write(t, src, "deep/b.bin", strings.Repeat("b", 100000))
	srv, addr := start(t, src)

	c, err := Dial(addr, srv.Code())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx := context.Background()

	info, err := c.Info(ctx)
	if err != nil || len(info.Shares) != 1 || info.Shares[0].Files != 2 {
		t.Fatalf("info %+v %v", info, err)
	}

	dry, err := Pull(ctx, c, PullOptions{Share: "npm-cache", Dest: dst, DryRun: true})
	if err != nil || dry.Fetched != 2 {
		t.Fatalf("dry %+v %v", dry, err)
	}

	if _, err := os.Stat(filepath.Join(dst, "a.txt")); err == nil {
		t.Fatal("dry run wrote a file")
	}

	res, err := Pull(ctx, c, PullOptions{Share: "npm-cache", Dest: dst})
	if err != nil || res.Fetched != 2 || len(res.Failures) != 0 {
		t.Fatalf("pull %+v %v", res, err)
	}

	got, _ := os.ReadFile(filepath.Join(dst, "deep", "b.bin"))
	if len(got) != 100000 {
		t.Fatal("content wrong")
	}

	res, _ = Pull(ctx, c, PullOptions{Share: "npm-cache", Dest: dst})
	if res.Fetched != 0 || res.Skipped != 2 {
		t.Fatalf("second pull should skip: %+v", res)
	}

	// A resumable partial: the first 1000 bytes are already there.
	_ = os.Remove(filepath.Join(dst, "deep", "b.bin"))
	_ = os.WriteFile(filepath.Join(dst, "deep", "b.bin.molt-part"), []byte(strings.Repeat("b", 1000)), 0o600)

	res, err = Pull(ctx, c, PullOptions{Share: "npm-cache", Dest: dst})
	if err != nil || res.Fetched != 1 || len(res.Failures) != 0 {
		t.Fatalf("resume %+v %v", res, err)
	}
	// A corrupt partial is repaired by a clean retry.
	_ = os.Remove(filepath.Join(dst, "deep", "b.bin"))
	_ = os.WriteFile(filepath.Join(dst, "deep", "b.bin.molt-part"), []byte(strings.Repeat("X", 1000)), 0o600)

	res, _ = Pull(ctx, c, PullOptions{Share: "npm-cache", Dest: dst})
	if res.Fetched != 1 || len(res.Failures) != 0 {
		t.Fatalf("corrupt partial %+v", res)
	}
}

func TestWrongCodeAndFingerprint(t *testing.T) {
	src := t.TempDir()
	write(t, src, "a", "x")
	srv, addr := start(t, src)
	good := srv.Code()

	// Same fingerprint, wrong PIN.
	pc, _ := parseCode(good)
	bad := formatCode(pc.fp, "AAAAAAAA")

	c, err := Dial(addr, bad)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.Info(context.Background()); err == nil {
		t.Fatal("wrong PIN accepted")
	}
	// Wrong fingerprint: refuse before sending anything.
	var fp [fpBytes]byte

	c2, _ := Dial(addr, formatCode(fp, pc.pin))
	if _, err := c2.Info(context.Background()); err == nil {
		t.Fatal("wrong fingerprint accepted")
	}
}

func TestTraversalAndLockout(t *testing.T) {
	src := t.TempDir()
	write(t, src, "a", "x")
	srv, addr := start(t, src)
	c, _ := Dial(addr, srv.Code())

	ctx := context.Background()
	for _, p := range []string{"../etc/passwd", "..%2f..%2fx", "nope"} {
		body, _, err := c.open(ctx, "npm-cache", p, 0)
		if err == nil {
			_ = body.Close()

			t.Fatalf("served %q", p)
		}
	}

	if _, _, err := c.open(ctx, "missing", "a", 0); err == nil {
		t.Fatal("unknown share served")
	}

	pc, _ := parseCode(srv.Code())

	bad, _ := Dial(addr, formatCode(pc.fp, "AAAAAAAA"))
	for i := 0; i < maxFailures; i++ {
		_, _ = bad.Info(ctx)
	}

	_, err := bad.Info(ctx)
	if err == nil || !strings.Contains(err.Error(), "pausing") {
		t.Fatalf("expected pause, got %v", err)
	}

	if _, err := c.Info(ctx); err == nil {
		t.Fatal("even the right code should wait during a pause")
	}

	_ = time.Second
}

func TestSafeJoin(t *testing.T) {
	d := t.TempDir()
	for _, bad := range []string{"", "../x", "a/../../x", "/abs", `a\b`, "C:x", "a/\x00b"} {
		if _, err := safeJoin(d, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}

	if p, err := safeJoin(d, "a/b.txt"); err != nil || !strings.HasPrefix(p, d) {
		t.Fatalf("%q %v", p, err)
	}
}

func TestDiscover(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Skip("no UDP on loopback")
	}

	port := pc.LocalAddr().(*net.UDPAddr).Port
	_ = pc.Close()

	src := t.TempDir()
	write(t, src, "a", "x")

	srv, err := NewServer(ServerOptions{Name: "old-laptop", Shares: []Share{{Name: "s", Dir: src}}, DiscoveryPort: port})
	if err != nil {
		t.Fatal(err)
	}

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { _ = srv.Serve(ctx, ln); close(done) }()

	defer func() { cancel(); <-done }()

	var found []Found
	for i := 0; i < 20 && len(found) == 0; i++ { // the listener starts a moment after Serve
		found, err = Discover(context.Background(), DiscoverOptions{Port: port, Targets: []string{"127.0.0.1"}, Wait: 200 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(found) != 1 || found[0].Name != "old-laptop" || found[0].Addr != ln.Addr().String() {
		t.Fatalf("found %+v, want old-laptop at %s", found, ln.Addr())
	}
	// Whoever finds it still needs the code.
	c, _ := Dial(found[0].Addr, srv.Code())
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	// After it stops sharing, nothing answers.
	cancel()
	<-done

	got, _ := Discover(context.Background(), DiscoverOptions{Port: port, Targets: []string{"127.0.0.1"}, Wait: 200 * time.Millisecond})
	if len(got) != 0 {
		t.Fatalf("still answering: %+v", got)
	}
}

func TestResolveShareDestAcrossSystems(t *testing.T) {
	home := t.TempDir()
	npm := ShareInfo{Name: "node-npm-cache", Path: "~/AppData/Local/npm-cache"}
	local := map[string]string{"node-npm-cache": "~/.npm"}

	same, err := ResolveShareDest(home, npm, "windows", "windows", local)
	if err != nil || same != filepath.Join(home, "AppData", "Local", "npm-cache") {
		t.Errorf("same system: %q %v", same, err)
	}

	cross, err := ResolveShareDest(home, npm, "windows", "linux", local)
	if err != nil || cross != filepath.Join(home, ".npm") {
		t.Errorf("across systems: %q %v", cross, err)
	}

	if _, err := ResolveShareDest(home, ShareInfo{Name: "scoop-cache", Path: "~/scoop/cache"}, "windows", "linux", local); err == nil {
		t.Error("a share with no place here must be refused")
	}

	if _, err := ResolveShareDest(home, npm, "windows", "linux", map[string]string{"node-npm-cache": "~/.ssh/x"}); err == nil {
		t.Error("protected folders stay protected across systems")
	}
}
