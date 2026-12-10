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
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// lines parses newline delimited JSON, failing on any line that is not one
// complete JSON object.
func lines(t *testing.T, out string) []map[string]any {
	t.Helper()

	var all []map[string]any

	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not one JSON object per line: %v in %q\nfull output:\n%s", err, l, out)
		}

		all = append(all, m)
	}

	return all
}

func types(ls []map[string]any) []string {
	var out []string

	for _, l := range ls {
		if l["schema"] == eventSchema {
			out = append(out, l["type"].(string))
		} else {
			out = append(out, fmt.Sprint(l["schema"]))
		}
	}

	return out
}

func TestStreamWriterNumbersEventsInWriteOrder(t *testing.T) {
	var buf bytes.Buffer

	s := &streamWriter{w: &buf, now: func() time.Time { return time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC) }}

	var wg sync.WaitGroup

	for i := range 50 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			s.event("step.output", map[string]int{"n": i})
		}()
	}

	wg.Wait()
	s.final(envelope{Schema: "molt.apply.v1", OK: true})

	ls := lines(t, buf.String())
	if len(ls) != 51 {
		t.Fatalf("got %d lines, want 51", len(ls))
	}

	for i, l := range ls[:50] {
		if int(l["seq"].(float64)) != i+1 {
			t.Fatalf("line %d has seq %v: lines out of order or interleaved", i, l["seq"])
		}

		if l["time"] != "2026-12-10T10:00:00Z" {
			t.Fatalf("time = %v", l["time"])
		}
	}

	if ls[50]["schema"] != "molt.apply.v1" {
		t.Fatalf("last line is not the result: %v", ls[50])
	}
}

func TestStreamDoesNotEscapeHTML(t *testing.T) {
	var buf bytes.Buffer

	s := &streamWriter{w: &buf, now: time.Now}
	s.event("step.output", stepOutputEvent{Line: "a < b && c > d"})

	if !strings.Contains(buf.String(), "a < b && c > d") {
		t.Errorf("output escaped: %s", buf.String())
	}
}

func TestAnnounceApplyListsManualSteps(t *testing.T) {
	var buf bytes.Buffer

	a := &app{stream: &streamWriter{w: &buf, now: time.Now}}
	a.announceApply("b", "plan-1", true, []pluginapi.Action{
		{ID: "1", Status: pluginapi.StatusPending},
		{ID: "2", Status: pluginapi.StatusPending},
		{ID: "3", Plugin: "ssh", Status: pluginapi.StatusManual, Description: "Copy your SSH keys", Reason: "keys are never moved"},
		{ID: "4", Status: pluginapi.StatusSatisfied},
	})

	ls := lines(t, buf.String())
	if got := strings.Join(types(ls), ","); got != "apply.started,manual.required" {
		t.Fatalf("events = %s", got)
	}

	started := ls[0]["data"].(map[string]any)
	if started["pending"] != 2.0 || started["manual"] != 1.0 || started["satisfied"] != 1.0 || started["dry_run"] != true || started["plan_id"] != "plan-1" {
		t.Errorf("apply.started = %v", started)
	}

	manual := ls[1]["data"].(map[string]any)
	if manual["action_id"] != "3" || manual["plugin"] != "ssh" || manual["reason"] != "keys are never moved" {
		t.Errorf("manual.required = %v", manual)
	}
}

func TestNoStreamNoEvents(t *testing.T) {
	a := &app{}
	a.emit("step.started", nil) // must not panic without a stream
	a.announceApply("b", "", false, []pluginapi.Action{{Status: pluginapi.StatusManual}})
}

func TestApplyStream(t *testing.T) {
	bundle := planBundle(t)

	out, _, code := run(t, "apply", "-json-stream", "-yes", "-bundle", bundle)
	if code != ExitOK {
		t.Fatalf("apply exit %d:\n%s", code, out)
	}

	ls := lines(t, out)
	if got := strings.Join(types(ls), ","); got != "apply.started,step.started,step.finished,molt.apply.v1" {
		t.Fatalf("stream = %s\n%s", got, out)
	}

	for i, l := range ls[:3] {
		if int(l["seq"].(float64)) != i+1 {
			t.Errorf("seq %v at line %d", l["seq"], i)
		}
	}

	step := ls[2]["data"].(map[string]any)
	if step["outcome"] != "done" || step["index"] != 1.0 || step["total"] != 1.0 || step["action_id"] == "" {
		t.Errorf("step.finished = %v", step)
	}

	final := ls[3]
	if final["ok"] != true || strings.Count(out, `"schema":"molt.apply.v1"`) != 1 {
		t.Errorf("final = %v", final)
	}

	// Nothing else on stdout: the first line is an event, not text.
	if !strings.HasPrefix(out, `{"schema":"molt.event.v1"`) {
		t.Errorf("stdout starts with %q", out[:40])
	}
}

func TestScanStream(t *testing.T) {
	planBundleHome := isolate(t)
	_ = planBundleHome

	out, _, code := run(t, "scan", "-json-stream", "-only", "shell", "-out", filepath.Join(t.TempDir(), "b"))
	if code != ExitOK {
		t.Fatalf("scan exit %d:\n%s", code, out)
	}

	ls := lines(t, out)

	got := types(ls)
	if got[len(got)-1] != "molt.scan.v1" {
		t.Fatalf("last line is %s, want the scan result", got[len(got)-1])
	}

	var sawPlugin bool

	for _, ty := range got[:len(got)-1] {
		if !strings.HasPrefix(ty, "plugin.") {
			t.Errorf("unexpected event %s", ty)
		}

		sawPlugin = true
	}

	if !sawPlugin {
		t.Error("no plugin events")
	}
}

func TestStreamErrorIsOneFinalLine(t *testing.T) {
	isolate(t)

	out, _, code := run(t, "plan", "-json-stream", "-bundle", filepath.Join(t.TempDir(), "missing"))
	if code != ExitError {
		t.Fatalf("exit %d", code)
	}

	ls := lines(t, out)
	if len(ls) != 1 || ls[0]["schema"] != "molt.error.v1" || ls[0]["ok"] != false {
		t.Fatalf("stream = %s", out)
	}
}

type errBody struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Next    string `json:"next"`
}

func errorOf(t *testing.T, out string) errBody {
	t.Helper()

	var env struct {
		OK    bool    `json:"ok"`
		Error errBody `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.OK {
		t.Fatalf("not an error envelope: %v\n%s", err, out)
	}

	return env.Error
}

func TestErrorReasonsAndNext(t *testing.T) {
	bundle := planBundle(t)
	id, _ := savePlan(t, bundle)

	t.Run("no bundle", func(t *testing.T) {
		out, _, code := run(t, "plan", "-json", "-bundle", filepath.Join(t.TempDir(), "nope"))

		e := errorOf(t, out)
		if code != ExitError || e.Code != "error" || e.Reason != "no_bundle" {
			t.Errorf("%d %+v", code, e)
		}
	})

	t.Run("approval required without an ID points at saving a plan", func(t *testing.T) {
		out, _, code := run(t, "apply", "-json", "-bundle", bundle)

		e := errorOf(t, out)
		if code != ExitUsage || e.Code != "usage" || e.Reason != "approval_required" || e.Next != "molt plan -save -bundle "+bundle {
			t.Errorf("%d %+v", code, e)
		}
	})

	t.Run("approval required with an ID has nothing to run first", func(t *testing.T) {
		out, _, code := run(t, "apply", "-json", "-bundle", bundle, id)

		e := errorOf(t, out)
		if code != ExitUsage || e.Reason != "approval_required" || e.Next != "" {
			t.Errorf("%d %+v", code, e)
		}
	})

	t.Run("plan not found", func(t *testing.T) {
		out, _, code := run(t, "apply", "-json", "-yes", "-bundle", bundle, "plan-00000000")

		e := errorOf(t, out)
		if code != ExitError || e.Code != "error" || e.Reason != "plan_not_found" || !strings.HasPrefix(e.Next, "molt plan -save") {
			t.Errorf("%d %+v", code, e)
		}
	})

	t.Run("not a plan ID", func(t *testing.T) {
		out, _, code := run(t, "apply", "-json", "-yes", "-bundle", bundle, "banana")

		e := errorOf(t, out)
		if code != ExitError || e.Reason != "plan_invalid" || e.Next == "" {
			t.Errorf("%d %+v", code, e)
		}
	})

	t.Run("a terminal reader sees next as a last line", func(t *testing.T) {
		_, stderr, code := run(t, "apply", "-yes", "-bundle", bundle, "plan-00000000")
		if code != ExitError || !strings.Contains(stderr, "Next: molt plan -save -bundle "+bundle) {
			t.Errorf("%d %q", code, stderr)
		}
	})

	t.Run("old readers still see code and message", func(t *testing.T) {
		out, _, _ := run(t, "apply", "-json", "-bundle", bundle)
		if !strings.Contains(out, `"code": "usage"`) || !strings.Contains(out, `"message": "apply needs -yes`) {
			t.Errorf("%s", out)
		}
	})
}

func TestSavePlanCommandQuotesPaths(t *testing.T) {
	for in, want := range map[string]string{
		defaultBundle:  "molt plan -save",
		"/mnt/usb/b":   "molt plan -save -bundle /mnt/usb/b",
		"/my folder/b": `molt plan -save -bundle "/my folder/b"`,
	} {
		if got := savePlanCommand(in); got != want {
			t.Errorf("savePlanCommand(%q) = %q, want %q", in, got, want)
		}
	}
}
