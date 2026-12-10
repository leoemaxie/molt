/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package manual

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

var t0 = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

func man(id, desc, reason string) pluginapi.Action {
	return pluginapi.Action{ID: id, Plugin: "winget", Type: pluginapi.ActionManual, Status: pluginapi.StatusManual, Description: desc, Reason: reason}
}

func sat(id string) pluginapi.Action {
	return pluginapi.Action{ID: id, Type: pluginapi.ActionManual, Status: pluginapi.StatusSatisfied, Description: "x"}
}

func sample() *Ledger {
	l := &Ledger{}
	l.Record([]pluginapi.Action{
		man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it"),
		man("bbbb2222bbbb", "Move key", "secrets stay put"),
		man("aabb3333cccc", "Set up Bar", ""),
		{ID: "pend", Status: pluginapi.StatusPending},
	}, t0)

	return l
}

func TestRecordAddsOnlyManualStepsInOrder(t *testing.T) {
	l := sample()
	if len(l.Steps) != 3 || l.Steps[0].ID != "aaaa1111aaaa" || l.Steps[2].ID != "aabb3333cccc" {
		t.Fatalf("steps: %+v", l.Steps)
	}

	if l.Record([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it")}, t0.Add(time.Hour)) {
		t.Error("recording the same step again is not a change")
	}

	if !l.Steps[0].Seen.Equal(t0) {
		t.Errorf("first seen must not move: %v", l.Steps[0].Seen)
	}
}

func TestRecordNeverResolves(t *testing.T) {
	l := sample()
	l.Record([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "")}, t0) // a partial plan

	if len(l.Open()) != 3 {
		t.Fatalf("a plan that lacks steps must not close them: %+v", l.Open())
	}
}

func TestSyncResolvesWhatIsNoLongerManual(t *testing.T) {
	l := sample()

	resolved := l.Sync([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it"), sat("bbbb2222bbbb")}, t0.Add(time.Hour))

	if len(resolved) != 2 || resolved[0].ID != "bbbb2222bbbb" || resolved[1].ID != "aabb3333cccc" {
		t.Fatalf("resolved: %+v", resolved)
	}

	for _, e := range resolved {
		if !e.Done() || e.Via != ViaVerified {
			t.Errorf("%s: %+v", e.ID, e)
		}
	}

	if open := l.Open(); len(open) != 1 || open[0].ID != "aaaa1111aaaa" {
		t.Errorf("open: %+v", open)
	}
}

func TestVerifiedStepsReopenButAcknowledgedOnesStay(t *testing.T) {
	l := sample()
	l.Sync([]pluginapi.Action{}, t0) // all verified

	if len(l.Open()) != 0 {
		t.Fatal("setup: everything should be verified")
	}

	l.Record([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it")}, t0.Add(time.Hour))

	if l.IsDone("aaaa1111aaaa") {
		t.Error("a verified step that comes back must reopen")
	}

	if _, err := l.Ack([]string{"aaaa"}, t0); err != nil {
		t.Fatal(err)
	}

	l.Record([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it")}, t0.Add(2*time.Hour))
	l.Sync([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", "nobody offers it")}, t0.Add(2*time.Hour))

	if !l.IsDone("aaaa1111aaaa") {
		t.Error("the person's word stays even when Molt cannot see the step is done")
	}
}

func TestAck(t *testing.T) {
	l := sample()

	got, err := l.Ack([]string{"bbbb"}, t0)
	if err != nil || len(got) != 1 || got[0].ID != "bbbb2222bbbb" || got[0].Via != ViaAcknowledged || !l.IsDone("bbbb2222bbbb") {
		t.Fatalf("Ack(bbbb) = %+v, %v", got, err)
	}

	if l.IsDone("aaaa1111aaaa") {
		t.Error("only the named step changes")
	}

	got, err = l.Ack([]string{"all"}, t0)
	if err != nil || len(got) != 2 || len(l.Open()) != 0 {
		t.Fatalf("Ack(all) = %+v, %v", got, err)
	}

	if got, _ := l.Ack([]string{"all"}, t0); len(got) != 0 {
		t.Errorf("nothing left to acknowledge, got %+v", got)
	}
}

func TestAckRefusals(t *testing.T) {
	l := sample()

	for name, tt := range map[string]struct {
		arg, want string
	}{
		"too short": {"aa", "too short"},
		"unknown":   {"ffff", "no step to change"},
	} {
		_, err := l.Ack([]string{tt.arg}, t0)

		var e *Error
		if !errors.As(err, &e) || e.Reason != ReasonUnknownStep || !strings.Contains(e.Msg, tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Two steps share a prefix: refuse to guess.
	l.Steps = append(l.Steps, Entry{ID: "aaaa9999aaaa", Description: "twin"})

	var e *Error
	if _, err := l.Ack([]string{"aaaa"}, t0); !errors.As(err, &e) || !strings.Contains(e.Msg, "2 steps start with") {
		t.Errorf("an ambiguous prefix must be refused: %v", err)
	}

	// A longer prefix tells them apart.
	if got, err := l.Ack([]string{"aaaa1"}, t0); err != nil || len(got) != 1 || got[0].ID != "aaaa1111aaaa" {
		t.Errorf("Ack(aaaa1) = %+v, %v", got, err)
	}
}

func TestAckChangesNothingWhenOneArgumentIsWrong(t *testing.T) {
	l := sample()

	if _, err := l.Ack([]string{"aaaa", "ffff"}, t0); err == nil {
		t.Fatal("expected an error")
	}

	if len(l.Open()) != 3 {
		t.Errorf("a typo in the last argument applied the first: %+v", l.Open())
	}
}

func TestEmptyLedgerExplainsItself(t *testing.T) {
	var e *Error

	if _, err := (&Ledger{}).Ack([]string{"all"}, t0); !errors.As(err, &e) || e.Reason != ReasonNoSteps || !strings.Contains(e.Msg, "molt verify") {
		t.Errorf("%v", err)
	}
}

func TestUnack(t *testing.T) {
	l := sample()
	_, _ = l.Ack([]string{"aaaa"}, t0)
	l.Sync([]pluginapi.Action{man("aaaa1111aaaa", "Install Foo yourself", ""), man("bbbb2222bbbb", "Move key", "")}, t0) // aabb... verified

	if got, err := l.Unack([]string{"aaaa"}); err != nil || len(got) != 1 || l.IsDone("aaaa1111aaaa") {
		t.Fatalf("Unack = %+v, %v", got, err)
	}

	var e *Error
	if _, err := l.Unack([]string{"aabb"}); !errors.As(err, &e) {
		t.Errorf("a verified step is not the person's to undo: %v", err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := Path(filepath.Join(t.TempDir(), "state"), "k1")

	missing, err := Load(path)
	if err != nil || len(missing.Steps) != 0 {
		t.Fatalf("a missing file is an empty list: %+v %v", missing, err)
	}

	l := sample()
	_, _ = l.Ack([]string{"bbbb"}, t0)

	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}

	got, err := Load(path)
	if err != nil || len(got.Steps) != 3 || !got.IsDone("bbbb2222bbbb") || got.IsDone("aaaa1111aaaa") || got.Schema != Schema {
		t.Fatalf("round trip: %+v %v", got, err)
	}

	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}

	if err := os.WriteFile(path, []byte(`{"schema":"other"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Error("an unknown schema must be refused, not read as an empty list")
	}
}

func TestViews(t *testing.T) {
	l := sample()
	_, _ = l.Ack([]string{"bbbb"}, t0)

	vs := l.Views(" -bundle /mnt/b")
	if len(vs) != 3 {
		t.Fatalf("%+v", vs)
	}

	open, done := vs[0], vs[1]
	if open.State != "open" || open.Task != "Install Foo yourself" || open.Why != "nobody offers it" ||
		open.HowToVerify != "molt verify -bundle /mnt/b" || open.MarkDone != "molt done -bundle /mnt/b aaaa1111aaaa" {
		t.Errorf("open: %+v", open)
	}

	if done.State != "done" || done.Via != ViaAcknowledged {
		t.Errorf("done: %+v", done)
	}
}
