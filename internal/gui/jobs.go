/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// job is one long task: a scan or an apply. The page polls its snapshot, so
// no connection has to stay open and a reload loses nothing.
type job struct {
	id     string
	kind   string
	cancel context.CancelFunc

	mu     sync.Mutex
	status string // running, done, failed, canceled
	events []any
	result any
	err    string
}

type snapshot struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Events []any  `json:"events"` // events from index "since"
	Next   int    `json:"next"`   // pass as since on the next poll
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (j *job) add(ev any) {
	j.mu.Lock()
	j.events = append(j.events, ev)
	j.mu.Unlock()
}

func (j *job) snapshot(since int) snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()

	if since < 0 || since > len(j.events) {
		since = 0
	}

	return snapshot{ID: j.id, Kind: j.kind, Status: j.status, Events: append([]any{}, j.events[since:]...), Next: len(j.events), Result: j.result, Error: j.err}
}

// start runs fn in the background. Only one job runs at a time, because
// both scan and apply touch the same machine and bundle.
func (s *Server) start(kind string, fn func(ctx context.Context, j *job) (any, error)) (*job, bool) {
	s.mu.Lock()
	if s.busy != "" {
		s.mu.Unlock()

		return nil, false
	}

	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	ctx, cancel := context.WithCancel(s.ctx)
	j := &job{id: hex.EncodeToString(buf), kind: kind, cancel: cancel, status: "running"}
	s.jobs[j.id] = j
	s.busy = j.id
	s.mu.Unlock()

	go func() {
		defer cancel()

		res, err := fn(ctx, j)
		j.mu.Lock()
		switch {
		case ctx.Err() != nil:
			j.status, j.err = "canceled", "stopped"
		case err != nil:
			j.status, j.err = "failed", err.Error()
		default:
			j.status, j.result = "done", res
		}
		j.mu.Unlock()
		s.mu.Lock()
		s.busy = ""
		s.mu.Unlock()
	}()

	return j, true
}
