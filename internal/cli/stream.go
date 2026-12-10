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
	"io"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/executor"
	"github.com/leoemaxie/molt/internal/secrets"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// eventSchema names the shape of every event line. See docs/EVENT_STREAM.md.
const eventSchema = "molt.event.v1"

// streamWriter prints newline delimited JSON for --json-stream. Command
// output arrives from several goroutines, so every line is written under a
// lock and numbered in the order it is written.
type streamWriter struct {
	mu  sync.Mutex
	w   io.Writer
	seq int
	now func() time.Time
}

type streamEvent struct {
	Schema string `json:"schema"`
	Seq    int    `json:"seq"`
	Time   string `json:"time"`
	Type   string `json:"type"`
	Data   any    `json:"data,omitempty"`
}

func (s *streamWriter) event(typ string, data any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++

	s.line(streamEvent{Schema: eventSchema, Seq: s.seq, Time: s.now().UTC().Format(time.RFC3339), Type: typ, Data: data})
}

// final prints the closing envelope: the same document --json would print,
// on one line.
func (s *streamWriter) final(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.line(v)
}

func (s *streamWriter) line(v any) {
	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(v); err != nil {
		return
	}

	_, _ = s.w.Write(buf.Bytes()) // Encode ends the line
}

// emit sends an event when --json-stream is on, and does nothing otherwise.
func (a *app) emit(typ string, data any) {
	if a.stream != nil {
		a.stream.event(typ, data)
	}
}

type applyStartedEvent struct {
	Bundle     string `json:"bundle"`
	PlanID     string `json:"plan_id,omitempty"`
	DryRun     bool   `json:"dry_run"`
	Pending    int    `json:"pending"`
	Manual     int    `json:"manual"`                // steps still open
	ManualDone int    `json:"manual_done,omitempty"` // steps the person already did
	Satisfied  int    `json:"satisfied"`
}

type manualRequiredEvent struct {
	ActionID    string `json:"action_id"`
	Plugin      string `json:"plugin"`
	Description string `json:"description"`
	Reason      string `json:"reason,omitempty"`
	HowToVerify string `json:"how_to_verify"`
	MarkDone    string `json:"mark_done"`
}

type stepStartedEvent struct {
	Index       int    `json:"index"`
	Total       int    `json:"total"`
	ActionID    string `json:"action_id"`
	Plugin      string `json:"plugin"`
	Description string `json:"description"`
	Elevated    bool   `json:"elevated,omitempty"`
}

type stepOutputEvent struct {
	ActionID string `json:"action_id"`
	Stream   string `json:"stream"`
	Line     string `json:"line"`
}

type stepFinishedEvent struct {
	Index      int              `json:"index"`
	Total      int              `json:"total"`
	ActionID   string           `json:"action_id"`
	Outcome    executor.Outcome `json:"outcome"`
	DurationMS int64            `json:"duration_ms"`
	Error      string           `json:"error,omitempty"`
	Backup     string           `json:"backup,omitempty"`
}

type pluginEvent struct {
	Plugin    string `json:"plugin"`
	Items     int    `json:"items,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
	Error     string `json:"error,omitempty"`
}

// announceApply sends apply.started and one manual.required per manual step.
func (a *app) announceApply(bundle, planID string, dryRun bool, actions []pluginapi.Action) {
	if a.stream == nil {
		return
	}

	open, doneByYou := a.manual.split(actions)
	started := applyStartedEvent{Bundle: bundle, PlanID: planID, DryRun: dryRun, Manual: len(open), ManualDone: len(doneByYou)}

	for _, act := range actions {
		switch act.Status {
		case pluginapi.StatusPending:
			started.Pending++
		case pluginapi.StatusSatisfied:
			started.Satisfied++
		}
	}

	a.stream.event("apply.started", started)

	flags := a.manual.flagsOrEmpty()

	for _, act := range open {
		a.stream.event("manual.required", manualRequiredEvent{
			ActionID: act.ID, Plugin: act.Plugin, Description: act.Description, Reason: act.Reason,
			HowToVerify: "molt verify" + flags, MarkDone: "molt done" + flags + " " + act.ID,
		})
	}
}

// applyEvents turns the engine's progress into step events.
func (a *app) applyEvents(ev engine.Event) {
	if ev.Action == nil {
		return
	}

	if ev.Kind == engine.ActionStarted {
		a.emit("step.started", stepStartedEvent{
			Index: ev.Index + 1, Total: ev.Total, ActionID: ev.Action.ID,
			Plugin: ev.Action.Plugin, Description: ev.Action.Description, Elevated: ev.Action.Elevated,
		})

		return
	}

	r := ev.Result
	a.emit("step.finished", stepFinishedEvent{
		Index: ev.Index + 1, Total: ev.Total, ActionID: ev.Action.ID, Outcome: r.Outcome,
		DurationMS: r.Duration.Milliseconds(), Error: r.Error, Backup: r.Backup,
	})
}

// stepOutput reports one line a step printed. It hides credentials the
// scrubber recognizes before the line leaves the machine.
func (a *app) stepOutput(actionID, stream, line string) {
	a.emit("step.output", stepOutputEvent{ActionID: actionID, Stream: stream, Line: secrets.Redact(line)})
}

// pluginEvents turns a scan's progress into plugin events.
func (a *app) pluginEvents(ev engine.Event) {
	e := pluginEvent{Plugin: ev.Plugin, Items: ev.Items, ElapsedMS: ev.Elapsed.Milliseconds(), Error: ev.Error}

	switch ev.Kind {
	case engine.PluginStarted:
		a.emit("plugin.started", pluginEvent{Plugin: ev.Plugin})
	case engine.PluginFinished:
		a.emit("plugin.finished", e)
	case engine.PluginFailed:
		a.emit("plugin.failed", e)
	case engine.PluginSkipped:
		a.emit("plugin.skipped", pluginEvent{Plugin: ev.Plugin})
	}
}
