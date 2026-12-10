/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()

	var out, errb bytes.Buffer

	code = Main(args, strings.NewReader(""), &out, &errb)

	return out.String(), errb.String(), code
}

func isolate(t *testing.T) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("end to end test uses a fake Unix home")
	}

	// The go tool, when a test runs it, writes telemetry under the home
	// folder asynchronously, which can race t.TempDir's removal on macOS.
	// Remove the folder ourselves and ignore what is still being written.
	home, err := os.MkdirTemp("", "molt-home")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))

	return home
}

func TestScanPlanApplyJSON(t *testing.T) {
	home := isolate(t)
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("alias g=git\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(t.TempDir(), "b")

	out, _, code := run(t, "scan", "-json", "-only", "shell", "-out", bundle)
	if code != ExitOK {
		t.Fatalf("scan exit %d: %s", code, out)
	}

	var env struct {
		Schema string `json:"schema"`
		OK     bool   `json:"ok"`
		Data   struct {
			Items int `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Schema != "molt.scan.v1" || !env.OK || env.Data.Items != 1 {
		t.Fatalf("scan json: %v %s", err, out)
	}

	// "New machine": a different, empty home.
	isolate(t)

	out, _, code = run(t, "apply", "-json", "-bundle", bundle)
	if code != ExitUsage || !strings.Contains(out, `"code": "usage"`) {
		t.Fatalf("apply without -yes must refuse: %d %s", code, out)
	}

	out, _, code = run(t, "plan", "-json", "-bundle", bundle)
	if code != ExitOK || !strings.Contains(out, `"pending": 1`) {
		t.Fatalf("plan: %d %s", code, out)
	}

	out, _, code = run(t, "apply", "-json", "-yes", "-bundle", bundle)
	if code != ExitOK || !strings.Contains(out, `"done": 1`) {
		t.Fatalf("apply: %d %s", code, out)
	}

	newHome := os.Getenv("HOME")
	if data, _ := os.ReadFile(filepath.Join(newHome, ".bashrc")); string(data) != "alias g=git\n" { //nolint:gosec // G703: temporary test home
		t.Fatalf("bashrc not restored: %q", data)
	}

	out, _, code = run(t, "plan", "-json", "-bundle", bundle)
	if code != ExitOK || !strings.Contains(out, `"satisfied": 1`) {
		t.Fatalf("second plan should be satisfied: %s", out)
	}
}

func TestUsageAndHelp(t *testing.T) {
	isolate(t)

	if _, _, code := run(t, "frobnicate"); code != ExitUsage {
		t.Errorf("unknown command: %d", code)
	}

	if out, _, code := run(t); code != ExitOK || !strings.Contains(out, "molt <command>") {
		t.Errorf("help: %d", code)
	}

	if out, _, code := run(t, "version", "-json"); code != ExitOK || !strings.Contains(out, `"plugin_api": 1`) {
		t.Errorf("version: %s", out)
	}

	if out, _, code := run(t, "schema"); code != ExitOK || !strings.Contains(out, "Molt manifest") {
		t.Errorf("schema: %d", code)
	}

	if _, _, code := run(t, "plan", "-bundle", filepath.Join(t.TempDir(), "missing")); code != ExitError {
		t.Errorf("missing bundle: %d", code)
	}

	if _, _, code := run(t, "doctor", "-fail-on", "sometimes"); code != ExitUsage {
		t.Errorf("bad -fail-on: %d", code)
	}
}

func TestPluginsTest(t *testing.T) {
	isolate(t)

	out, _, code := run(t, "plugins", "test", filepath.Join("..", "..", "plugins", "go.toml"))
	if code != ExitOK || !strings.Contains(out, "go 0.2.0") {
		t.Fatalf("plugins test: %d %s", code, out)
	}
}
