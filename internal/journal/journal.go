/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package journal records every action apply runs, one JSON line per event,
// so an interrupted or failed run can resume where it stopped.
package journal

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Status of an action in the journal.
type Status string

// Journal statuses.
const (
	Started Status = "started"
	Done    Status = "done"
	Failed  Status = "failed"
)

// Entry is one journal line.
type Entry struct {
	Time        time.Time `json:"time"`
	ActionID    string    `json:"action_id"`
	Status      Status    `json:"status"`
	Description string    `json:"description,omitempty"`
	Error       string    `json:"error,omitempty"`
	Backup      string    `json:"backup,omitempty"` // file replaced by a copy action
}

// Journal is an append only log file.
type Journal struct {
	mu   sync.Mutex
	path string
	last map[string]Entry
}

// Open reads an existing journal or starts a new one.
func Open(path string) (*Journal, error) {
	j := &Journal{path: path, last: map[string]Entry{}}

	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return j, nil
	}

	if err != nil {
		return nil, err
	}

	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)

	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ActionID != "" {
			j.last[e.ActionID] = e // a torn last line is ignored
		}
	}

	return j, sc.Err()
}

// Path returns the journal file.
func (j *Journal) Path() string { return j.path }

// Done reports whether an action finished successfully in an earlier run.
func (j *Journal) Done(id string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()

	return j.last[id].Status == Done
}

// Append writes an entry and syncs it to disk before returning, so a crash
// right after an action still leaves an accurate record.
func (j *Journal) Append(e Entry) error {
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}

	line, err := json.Marshal(e)
	if err != nil {
		return err
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(j.path), 0o750); err != nil {
		return err
	}

	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()

		return err
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()

		return err
	}

	j.last[e.ActionID] = e

	return f.Close()
}
