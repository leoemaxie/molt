/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package runner

import (
	"context"
	"io"
	"strings"
	"sync"
)

// MaxLine is the longest line reported to an output sink. Longer lines are
// cut, so one command cannot make an unbounded event.
const MaxLine = 4096

// Output stream names passed to a sink.
const (
	StreamStdout = "stdout"
	StreamStderr = "stderr"
)

type sinkKey struct{}

// WithOutput returns a context that makes Exec report each line a command
// prints, while it runs, to fn. Output is still captured into the Result.
// fn may be called from several goroutines at once. Runners that do not run
// real processes ignore it.
func WithOutput(ctx context.Context, fn func(stream, line string)) context.Context {
	return context.WithValue(ctx, sinkKey{}, fn)
}

func sinkFrom(ctx context.Context) func(stream, line string) {
	fn, _ := ctx.Value(sinkKey{}).(func(stream, line string))

	return fn
}

// teeLines copies what is written to it, line by line, to a sink.
type teeLines struct {
	stream string
	fn     func(stream, line string)

	mu      sync.Mutex
	buf     []byte
	skipped bool // inside a line already cut at MaxLine
}

var _ io.Writer = (*teeLines)(nil)

func (t *teeLines) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for _, b := range p {
		switch {
		case b == '\n':
			t.flush()
		case b == '\r':
			// A progress bar redraws with \r; drop it so it is not one huge line.
		case t.skipped:
		case len(t.buf) >= MaxLine:
			t.skipped = true
		default:
			t.buf = append(t.buf, b)
		}
	}

	return len(p), nil
}

// flush reports the buffered line. Empty lines are not reported.
func (t *teeLines) flush() {
	line := strings.ToValidUTF8(string(t.buf), "�")
	if t.skipped {
		line += "..."
	}

	t.buf, t.skipped = t.buf[:0], false

	if strings.TrimSpace(line) != "" {
		t.fn(t.stream, line)
	}
}

// close reports a last line that had no newline.
func (t *teeLines) close() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.flush()
}
