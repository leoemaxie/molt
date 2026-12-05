/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rubyV1 = `api = 1
name = "demo"
version = "1.0.0"
description = "Demo plugin"
[detect]
any_command = ["demo"]
[[collect]]
kind = "runtime"
name = "demo"
command = ["demo", "--version"]
pattern = 'v(?P<version>\d+)'
`

// publish builds and signs a registry from one plugin file and returns its
// folder and the public key file.
func publish(t *testing.T, version string) (reg, pub string) {
	t.Helper()
	work := t.TempDir()

	src := filepath.Join(work, "src")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}

	spec := strings.Replace(rubyV1, `"1.0.0"`, `"`+version+`"`, 1)
	if err := os.WriteFile(filepath.Join(src, "demo.toml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}

	cwd, _ := os.Getwd()

	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)

	for _, args := range [][]string{
		{"registry", "keygen", "pub"},
		{"registry", "build", src, "-out", "reg"},
		{"registry", "sign", "reg", "-key", "pub.key"},
	} {
		if _, errs, code := run(t, args...); code != ExitOK {
			t.Fatalf("%v: %d %s", args, code, errs)
		}
	}

	return filepath.Join(work, "reg"), filepath.Join(work, "pub.pub")
}

func TestPluginInstallUpdateVerifyRemove(t *testing.T) {
	isolate(t)
	reg, pub := publish(t, "1.0.0")

	// An unknown signer is refused.
	if _, _, code := run(t, "plugins", "install", "demo", "--registry", reg); code == ExitOK {
		t.Fatal("install from an untrusted signer must fail")
	}

	out, errs, code := run(t, "plugins", "install", "demo", "--registry", reg, "--trust-key", pub, "--json")
	if code != ExitOK {
		t.Fatalf("install: %d %s %s", code, out, errs)
	}

	var env struct {
		Data struct {
			Version  string `json:"version"`
			SignedBy string `json:"signed_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Data.Version != "1.0.0" || env.Data.SignedBy != "pub" {
		t.Fatalf("%v %s", err, out)
	}

	if out, _, _ := run(t, "plugins", "list", "--json"); !strings.Contains(out, `"name": "demo"`) {
		t.Fatalf("managed plugin not listed: %s", out)
	}

	if _, _, code := run(t, "plugins", "verify"); code != ExitOK {
		t.Fatal("verify should pass")
	}

	// Publish 1.1.0 into the same registry folder, then update.
	work := filepath.Dir(reg)

	src := filepath.Join(work, "src")
	if err := os.WriteFile(filepath.Join(src, "demo.toml"), []byte(strings.Replace(rubyV1, `"1.0.0"`, `"1.1.0"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	cwd, _ := os.Getwd()

	_ = os.Chdir(work)
	defer os.Chdir(cwd)

	for _, args := range [][]string{{"registry", "build", src, "-out", "reg"}, {"registry", "sign", "reg", "-key", "pub.key"}} {
		if _, errs, code := run(t, args...); code != ExitOK {
			t.Fatalf("%v: %s", args, errs)
		}
	}

	out, errs, code = run(t, "plugins", "update", "--trust-key", pub, "--json")
	if code != ExitOK || !strings.Contains(out, `"to": "1.1.0"`) {
		t.Fatalf("update: %d %s %s", code, out, errs)
	}

	if out, _, _ = run(t, "plugins", "update", "--trust-key", pub); !strings.Contains(out, "up to date") {
		t.Fatalf("second update: %s", out)
	}

	if _, _, code := run(t, "plugins", "remove", "demo"); code != ExitOK {
		t.Fatal("remove failed")
	}

	if out, _, _ := run(t, "plugins", "verify"); !strings.Contains(out, "no plugins installed") {
		t.Fatalf("%s", out)
	}
}

func TestPluginInstallUnsignedNeedsYes(t *testing.T) {
	isolate(t)

	reg, _ := publish(t, "1.0.0")
	if err := os.Remove(filepath.Join(reg, "index.json.sig")); err != nil {
		t.Fatal(err)
	}

	out, _, code := run(t, "plugins", "install", "demo", "--registry", reg, "--allow-unsigned", "--json")
	if code != ExitUsage || !strings.Contains(out, "--yes") {
		t.Fatalf("want a usage refusal asking for --yes: %d %s", code, out)
	}

	if _, errs, code := run(t, "plugins", "install", "demo", "--registry", reg, "--allow-unsigned", "--yes"); code != ExitOK {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestPluginSyncFromBundle(t *testing.T) {
	home := isolate(t)

	reg, pub := publish(t, "1.0.0")
	if _, _, code := run(t, "plugins", "install", "demo", "--registry", reg, "--trust-key", pub); code != ExitOK {
		t.Fatal("install failed")
	}
	// A bundle whose manifest says it was scanned with demo 1.0.0.
	bundle := filepath.Join(t.TempDir(), "b")
	if err := os.MkdirAll(bundle, 0o750); err != nil {
		t.Fatal(err)
	}

	manifest := "schema = 1\n[machine]\nos = \"windows\"\narch = \"amd64\"\nhostname = \"old\"\n[[plugins]]\nname = \"demo\"\nversion = \"1.0.0\"\nsource = \"declarative\"\n[[plugins]]\nname = \"git\"\nversion = \"0.1.0\"\nsource = \"builtin\"\n"
	if err := os.WriteFile(filepath.Join(bundle, "molt.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	// "New machine": empty home, plugin not installed yet.
	isolate(t)

	_ = home

	out, errs, code := run(t, "plugins", "sync", "--bundle", bundle, "--registry", reg, "--trust-key", pub, "--json")
	if code != ExitOK || !strings.Contains(out, `"status": "installed"`) || !strings.Contains(out, `"status": "built in"`) {
		t.Fatalf("sync: %d %s %s", code, out, errs)
	}

	if out, _, _ = run(t, "plugins", "sync", "--bundle", bundle, "--registry", reg, "--trust-key", pub, "--json"); !strings.Contains(out, "already present") {
		t.Fatalf("second sync: %s", out)
	}
}
