/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package registry

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// The test binary doubles as an executable plugin when MOLT_TEST_PLUGIN is
// set, so BuildIndex can check what a real build says about itself.
func TestMain(m *testing.M) {
	if os.Getenv("MOLT_TEST_PLUGIN") == "1" {
		pluginapi.Serve(fakeExec{})
	}

	os.Exit(m.Run())
}

type fakeExec struct{}

func (fakeExec) Info() pluginapi.Info {
	return pluginapi.Info{Name: "fake-exec", Version: "1.2.3", Description: "test plugin"}
}

func (fakeExec) Detect(context.Context, pluginapi.Request) (bool, error) { return false, nil }

func (fakeExec) Collect(context.Context, pluginapi.Request) ([]manifest.Item, error) {
	return nil, nil
}

// execFolder writes an executable plugin folder holding a copy of the test
// binary for this machine and returns the folder and the binary's file name.
func execFolder(t *testing.T, src, manifestBody string) string {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(src, "fake-exec")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	file := "fake-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		file += ".exe"
	}

	if err := os.WriteFile(filepath.Join(dir, file), bin, 0o700); err != nil { //nolint:gosec // the plugin build must be executable
		t.Fatal(err)
	}

	body := strings.ReplaceAll(manifestBody, "{file}", file)
	body = strings.ReplaceAll(body, "{os}", runtime.GOOS)
	body = strings.ReplaceAll(body, "{arch}", runtime.GOARCH)

	if err := os.WriteFile(filepath.Join(dir, ExecManifestFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	return file
}

func TestBuildIndexListsExecutablePlugins(t *testing.T) {
	t.Setenv("MOLT_TEST_PLUGIN", "1")

	src, out := t.TempDir(), t.TempDir()
	hash := strings.Repeat("ab", 32)
	file := execFolder(t, src, `name = "fake-exec"
version = "1.2.3"
description = "test plugin"
platforms = ["{os}", "freebsd"]

[[artifact]]
os = "{os}"
arch = "{arch}"
file = "{file}"

[[artifact]]
os = "freebsd"
arch = "amd64"
url = "https://example.com/fake-freebsd"
sha256 = "`+hash+`"
`)

	idx, err := BuildIndex(src, out, "test")
	if err != nil {
		t.Fatal(err)
	}

	p, ok := idx.Find("fake-exec", "")
	if !ok || p.Kind != KindExec || p.API != pluginapi.APIVersion || len(p.Artifacts) != 2 {
		t.Fatalf("entry = %+v", p)
	}

	local, ok := p.ArtifactFor(runtime.GOOS, runtime.GOARCH)
	if !ok || local.Path != "plugins/fake-exec/1.2.3/"+file {
		t.Fatalf("local artifact = %+v", local)
	}

	copied, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(local.Path)))
	if err != nil || fsutil.SHA256(copied) != local.SHA256 {
		t.Fatalf("copied build missing or wrong hash: %v", err)
	}

	remote, _ := p.ArtifactFor("freebsd", "amd64")
	if remote.Path != "https://example.com/fake-freebsd" || remote.SHA256 != hash {
		t.Fatalf("remote artifact = %+v", remote)
	}

	// The written index must parse back.
	data, err := WriteIndex(out, idx)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := ParseIndex(data); err != nil {
		t.Fatal(err)
	}
}

func TestBuildIndexRejectsAMislabelledBuild(t *testing.T) {
	t.Setenv("MOLT_TEST_PLUGIN", "1")

	src := t.TempDir()
	execFolder(t, src, `name = "fake-exec"
version = "9.9.9"

[[artifact]]
os = "{os}"
arch = "{arch}"
file = "{file}"
`)

	_, err := BuildIndex(src, t.TempDir(), "test")
	if err == nil || !strings.Contains(err.Error(), "describes itself as fake-exec 1.2.3") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseExecManifestRejects(t *testing.T) {
	for name, body := range map[string]string{
		"no artifacts":    `name = "a"` + "\n" + `version = "1"`,
		"bad name":        `name = "A B"` + "\nversion = \"1\"\n[[artifact]]\nfile = \"x\"",
		"url without sum": "name = \"a\"\nversion = \"1\"\n[[artifact]]\nurl = \"https://x/y\"",
		"http url":        "name = \"a\"\nversion = \"1\"\n[[artifact]]\nurl = \"http://x/y\"\nsha256 = \"" + strings.Repeat("a", 64) + "\"",
		"file and url":    "name = \"a\"\nversion = \"1\"\n[[artifact]]\nfile = \"x\"\nurl = \"https://x/y\"",
		"file escapes":    "name = \"a\"\nversion = \"1\"\n[[artifact]]\nfile = \"../x\"",
		"os not listed":   "name = \"a\"\nversion = \"1\"\nplatforms = [\"linux\"]\n[[artifact]]\nos = \"windows\"\nfile = \"x\"",
		"duplicate build": "name = \"a\"\nversion = \"1\"\n[[artifact]]\nos = \"linux\"\nfile = \"x\"\n[[artifact]]\nos = \"linux\"\nfile = \"y\"",
		"unknown field":   "name = \"a\"\nversion = \"1\"\ncolor = \"red\"\n[[artifact]]\nfile = \"x\"",
	} {
		if _, err := ParseExecManifest([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
