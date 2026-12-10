/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/peer"
	"github.com/leoemaxie/molt/pkg/manifest"
)

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.Write(p)
}
func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.String()
}

func TestServePullEndToEnd(t *testing.T) {
	old := isolate(t)

	cache := filepath.Join(old, ".npm", "_cacache")
	if err := os.MkdirAll(cache, 0o750); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(cache, "one"), []byte("hello"), 0o600)
	_ = os.WriteFile(filepath.Join(cache, "two"), []byte(strings.Repeat("z", 5000)), 0o600)

	m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64"})
	m.Shares = []manifest.Share{{Name: "node-npm-cache", Plugin: "node", Path: "~/.npm", Files: 2, Bytes: 5005}}

	bundle := filepath.Join(t.TempDir(), "b")
	if err := m.Save(filepath.Join(bundle, manifest.FileName)); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	out := &lockedBuf{}

	done := make(chan int)
	go func() {
		done <- MainContext(ctx, []string{"serve", "-json", "-bundle", bundle}, strings.NewReader(""), out, &bytes.Buffer{})
	}()

	defer func() { cancel(); <-done }()

	var env struct {
		Data serveData `json:"data"`
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if json.Unmarshal([]byte(out.String()), &env) == nil && env.Data.Code != "" {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if env.Data.Code == "" {
		t.Fatalf("serve printed nothing: %q", out.String())
	}

	addr := "127.0.0.1:" + strconv.Itoa(env.Data.Port)

	// The "new computer" is a different, empty home.
	newHome := isolate(t)

	so, se, code := run(t, "pull", "-json", "-bundle", filepath.Join(newHome, "got"), addr, env.Data.Code)
	if code != ExitOK {
		t.Fatalf("pull exit %d: %s %s", code, so, se)
	}

	got, err := os.ReadFile(filepath.Join(newHome, ".npm", "_cacache", "two"))
	if err != nil || len(got) != 5000 {
		t.Fatalf("file not fetched: %v", err)
	}

	if _, err := os.Stat(filepath.Join(newHome, "got", manifest.FileName)); err != nil {
		t.Fatalf("bundle not fetched: %v", err)
	}
	// Second pull skips everything.
	so, _, code = run(t, "pull", "-json", "-bundle", filepath.Join(newHome, "got"), addr, env.Data.Code)
	if code != ExitOK || !strings.Contains(so, `"skipped": 2`) || !strings.Contains(so, `"skipped": 1`) {
		t.Fatalf("second pull: %d %s", code, so)
	}
	// Wrong PIN is refused.
	bad := env.Data.Code[:len(env.Data.Code)-4] + "AAAA"

	_, se, code = run(t, "pull", addr, bad)
	if code == ExitOK {
		t.Fatalf("wrong code accepted: %s", se)
	}
}

func TestShareDest(t *testing.T) {
	for _, bad := range []string{"/etc", "~/", "~/../x", "~/.ssh/keys", "~/.aws", "C:/x", "x"} {
		if _, err := peer.ShareDest("/h", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}

	if p, err := peer.ShareDest("/h", "~/.npm"); err != nil || p != filepath.Join("/h", ".npm") {
		t.Fatalf("%q %v", p, err)
	}
}

func TestPullNeedsACode(t *testing.T) {
	isolate(t)

	_, se, code := run(t, "pull")
	if code != ExitUsage || !strings.Contains(se, "pairing code") {
		t.Fatalf("%d %s", code, se)
	}

	_, se, code = run(t, "pull", "127.0.0.1:1", "AAAA-BBBB")
	if code == ExitOK || se == "" {
		t.Fatalf("bad code accepted: %d %s", code, se)
	}
}
