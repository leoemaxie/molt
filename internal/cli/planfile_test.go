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

// planBundle scans a small old machine into a bundle and moves to an empty
// "new machine" home.
func planBundle(t *testing.T) string {
	t.Helper()

	home := isolate(t)
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("alias g=git\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(t.TempDir(), "b")
	if out, _, code := run(t, "scan", "-json", "-only", "shell", "-out", bundle); code != ExitOK {
		t.Fatalf("scan exit %d: %s", code, out)
	}

	isolate(t)

	return bundle
}

func savePlan(t *testing.T, bundle string) (id, file string) {
	t.Helper()

	out, _, code := run(t, "plan", "-json", "-save", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("plan -save: %d %s", code, out)
	}

	var env struct {
		Data struct {
			PlanID   string `json:"plan_id"`
			PlanFile string `json:"plan_file"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || !strings.HasPrefix(env.Data.PlanID, "plan-") {
		t.Fatalf("plan -save json: %v %s", err, out)
	}

	return env.Data.PlanID, env.Data.PlanFile
}

func TestPlanSaveAndApplyByID(t *testing.T) {
	bundle := planBundle(t)

	// Plain plan changes nothing, not even the bundle.
	if _, _, code := run(t, "plan", "-json", "-bundle", bundle); code != ExitOK {
		t.Fatal("plan failed")
	}

	if _, err := os.Stat(filepath.Join(bundle, "plans")); err == nil {
		t.Fatal("plan without -save wrote a plans folder")
	}

	id, file := savePlan(t, bundle)

	if _, err := os.Stat(file); err != nil {
		t.Fatalf("plan file not written: %v", err)
	}

	// The same plan on the same machine has the same ID.
	if again, _ := savePlan(t, bundle); again != id {
		t.Fatalf("plan ID not stable: %s then %s", id, again)
	}

	// A plan ID does not replace approval.
	out, _, code := run(t, "apply", "-json", "-bundle", bundle, id)
	if code != ExitUsage || !strings.Contains(out, `"code": "usage"`) {
		t.Fatalf("apply ID without -yes must refuse: %d %s", code, out)
	}

	// Flags work on either side of the ID.
	out, _, code = run(t, "apply", id, "-json", "-yes", "-bundle", bundle)
	if code != ExitOK || !strings.Contains(out, `"done": 1`) || !strings.Contains(out, `"plan_id": "`+id+`"`) {
		t.Fatalf("apply by ID: %d %s", code, out)
	}

	// Running the same ID again is a resume, not drift: the step is satisfied now.
	out, _, code = run(t, "apply", "-json", "-yes", "-bundle", bundle, id)
	if code != ExitOK {
		t.Fatalf("second apply of the same ID must not be drift: %d %s", code, out)
	}
}

func TestApplyByIDRefusesDrift(t *testing.T) {
	bundle := planBundle(t)
	id, _ := savePlan(t, bundle)

	// The reviewer approved this plan; then the manifest changes.
	path := filepath.Join(bundle, "molt.toml")

	data, err := os.ReadFile(path) //nolint:gosec // G304: temporary test bundle
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, append(data, []byte("\n# edited after review\n")...), 0o600); err != nil { //nolint:gosec // G703: temporary test bundle
		t.Fatal(err)
	}

	out, _, code := run(t, "apply", "-json", "-yes", "-bundle", bundle, id)
	if code != ExitError || !strings.Contains(out, `"code": "plan_drifted"`) || !strings.Contains(out, "molt.toml changed") {
		t.Fatalf("drift must refuse with plan_drifted: %d %s", code, out)
	}

	// Nothing ran.
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".bashrc")); err == nil { //nolint:gosec // G703: isolated test HOME
		t.Fatal("apply changed the machine despite drift")
	}
}

func TestApplyByIDUsageAndTamper(t *testing.T) {
	bundle := planBundle(t)
	id, file := savePlan(t, bundle)

	for _, args := range [][]string{
		{"apply", "-json", "-yes", "-bundle", bundle, "-only", "shell", id},
		{"apply", "-json", "-yes", "-bundle", bundle, "-exact", id},
		{"apply", "-json", "-yes", "-bundle", bundle, id, "plan-00000001"},
		{"apply", "-json", "-yes", "-bundle", bundle, "../" + id},
		{"apply", "-json", "-yes", "-bundle", bundle, "plan-00000000"},
	} {
		if out, _, code := run(t, args...); code == ExitOK {
			t.Errorf("%v should be refused: %s", args, out)
		}
	}

	data, _ := os.ReadFile(file) //nolint:gosec // G304: temporary test bundle
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), `"status": "pending"`, `"status": "satisfied"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	out, _, code := run(t, "apply", "-json", "-yes", "-bundle", bundle, id)
	if code == ExitOK || !strings.Contains(out, "changed after it was saved") {
		t.Fatalf("tampered plan must be refused: %d %s", code, out)
	}
}
