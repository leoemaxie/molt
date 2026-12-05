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
	"slices"
	"strings"
	"testing"
)

func TestEnvFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "molt", "env.sh")

	f := &envFile{}
	f.set(EnvVar{Name: "EDITOR", Value: "nvim"})
	f.set(EnvVar{Name: "QUOTE", Value: `it's "here"`})
	f.set(EnvVar{Name: "GOPATH", Value: "$HOME/go", Expand: true})
	f.set(EnvVar{Name: "EDITOR", Value: "hx"}) // replaces

	if !f.addPath("$HOME/bin") || f.addPath("$HOME/bin") {
		t.Fatal("addPath must report only new entries")
	}

	f.addPath("/opt/tools/bin")

	if err := f.write(path); err != nil {
		t.Fatal(err)
	}

	// A hand edit below the managed lines must survive a rewrite.
	fh, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = fh.WriteString("alias ll='ls -l'\n")
	_ = fh.Close()

	got, err := readEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}

	want := []EnvVar{{Name: "EDITOR", Value: "hx"}, {Name: "QUOTE", Value: `it's "here"`}, {Name: "GOPATH", Value: "$HOME/go", Expand: true}}
	if !slices.Equal(got.vars, want) {
		t.Errorf("vars = %+v", got.vars)
	}

	if !slices.Equal(got.paths, []string{"$HOME/bin", "/opt/tools/bin"}) {
		t.Errorf("paths = %v", got.paths)
	}

	if !slices.Equal(got.other, []string{"alias ll='ls -l'"}) {
		t.Errorf("other = %v", got.other)
	}

	if err := got.write(path); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	text := string(data)

	for _, line := range []string{
		"export EDITOR='hx'",
		`export QUOTE='it'\''s "here"'`,
		`export GOPATH="$HOME/go"`,
		`case ":$PATH:" in *":$HOME/bin":*) ;; *) PATH="$HOME/bin:$PATH" ;; esac`,
		"export PATH",
		"alias ll='ls -l'",
	} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("env file lacks %q:\n%s", line, text)
		}
	}
}

func TestReadMissingEnvFileIsEmpty(t *testing.T) {
	f, err := readEnvFile(filepath.Join(t.TempDir(), "none.sh"))
	if err != nil || len(f.vars)+len(f.paths)+len(f.other) != 0 {
		t.Fatalf("%+v %v", f, err)
	}
}
