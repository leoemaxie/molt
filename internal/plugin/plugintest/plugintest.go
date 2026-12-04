/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package plugintest builds plugin environments for tests: a temporary home
// directory, a fake platform and a fake command runner.
package plugintest

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/runner"
)

// Now is the fixed clock used by test environments.
var Now = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// Env returns an environment rooted in a fresh temporary home, with a bundle
// directory beside it.
func Env(t testing.TB, goos string) (*plugin.Env, *platform.Fake, *runner.Fake) {
	t.Helper()
	root := t.TempDir()

	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}

	pf := platform.NewFake(goos, home)
	rn := runner.NewFake()
	env := &plugin.Env{
		Platform:  pf,
		Runner:    rn,
		Log:       slog.New(slog.DiscardHandler),
		BundleDir: filepath.Join(root, "bundle"),
		Now:       func() time.Time { return Now },
	}

	return env, pf, rn
}

// Write creates a file under dir, making parent folders.
func Write(t testing.TB, dir, rel, content string) string {
	t.Helper()

	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	return p
}
