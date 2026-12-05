//go:build !windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPosixPersistsVariablesAndPath runs the real adapter against a
// temporary home folder.
func TestPosixPersistsVariablesAndPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("PATH", "/usr/bin:/bin")

	p := current().(posix)

	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# mine\nalias x=y"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := p.SetUserEnv(EnvVar{Name: "MOLT_TEST_VAR", Value: "$HOME/data", Expand: true}); err != nil {
		t.Fatal(err)
	}

	if got := os.Getenv("MOLT_TEST_VAR"); got != filepath.Join(home, "data") {
		t.Errorf("process value = %q", got)
	}

	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := p.AddUserPath("$HOME/bin"); err != nil {
		t.Fatal(err)
	}

	if err := p.AddUserPath("$HOME/bin"); err != nil {
		t.Fatal(err)
	}

	if err := p.RefreshPath(); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(os.Getenv("PATH"), bin+":") {
		t.Errorf("PATH = %q", os.Getenv("PATH"))
	}

	vars, _ := p.UserEnv()
	if len(vars) != 1 || vars[0].Name != "MOLT_TEST_VAR" {
		t.Errorf("UserEnv = %+v", vars)
	}

	entries, _ := p.PathEntries()
	if len(entries) == 0 || entries[0].Scope != "user" || entries[0].Expanded != bin {
		t.Errorf("PathEntries = %+v", entries)
	}

	// ~/.profile, ~/.bashrc (exists) and ~/.zshrc (the shell) source the
	// env file exactly once, whatever happens later.
	for _, f := range []string{".profile", ".bashrc", ".zshrc"} {
		data, err := os.ReadFile(filepath.Join(home, f))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		if n := strings.Count(string(data), sourceMarker); n != 1 {
			t.Errorf("%s sources the env file %d times:\n%s", f, n, data)
		}
	}

	// A profile copied from the old machine replaces .bashrc; finishing the
	// apply puts the line back.
	_ = os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# from the old machine\n"), 0o644)

	if err := p.FinishApply(); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(filepath.Join(home, ".bashrc"))
	if !strings.Contains(string(data), sourceMarker) || !strings.HasPrefix(string(data), "# from the old machine") {
		t.Errorf(".bashrc after finish:\n%s", data)
	}
}

func TestElevateCommand(t *testing.T) {
	p := posix{}
	if p.IsElevated() {
		t.Skip("running as root")
	}

	got := p.ElevateCommand([]string{"apt-get", "install", "x"})
	if got[len(got)-3] != "apt-get" {
		t.Errorf("command must end unchanged: %v", got)
	}
}
