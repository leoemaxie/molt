/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package runner

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
)

type captured struct {
	mu    sync.Mutex
	lines []string
}

func (c *captured) add(stream, line string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.lines = append(c.lines, stream+": "+line)
}

func TestTeeLinesSplitsAndTrims(t *testing.T) {
	var c captured

	w := &teeLines{stream: StreamStdout, fn: c.add}

	// A line split across writes, CRLF, a progress bar redrawn with \r, a
	// blank line, and a last line with no newline.
	for _, chunk := range []string{"hel", "lo\r\nsecond\n", "10%\r50%\r100%\n\n", "tail"} {
		if n, err := w.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatalf("Write(%q) = %d, %v", chunk, n, err)
		}
	}

	w.close()

	want := []string{"stdout: hello", "stdout: second", "stdout: 10%50%100%", "stdout: tail"}
	if !slices.Equal(c.lines, want) {
		t.Errorf("lines = %q, want %q", c.lines, want)
	}
}

func TestTeeLinesCapsLongLines(t *testing.T) {
	var c captured

	w := &teeLines{stream: StreamStderr, fn: c.add}
	_, _ = w.Write([]byte(strings.Repeat("x", MaxLine*3) + "\nnext\n"))

	if len(c.lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(c.lines))
	}

	// "stderr: " + MaxLine bytes + "..."
	if got := len(c.lines[0]); got != len("stderr: ")+MaxLine+3 || !strings.HasSuffix(c.lines[0], "...") {
		t.Errorf("long line not cut as expected: %d bytes", got)
	}

	if c.lines[1] != "stderr: next" {
		t.Errorf("line after a cut line = %q", c.lines[1])
	}
}

func TestTeeLinesReplacesInvalidUTF8(t *testing.T) {
	var c captured

	w := &teeLines{stream: StreamStdout, fn: c.add}
	_, _ = w.Write([]byte("bad \xff byte\n"))

	if len(c.lines) != 1 || !strings.Contains(c.lines[0], "�") {
		t.Errorf("lines = %q", c.lines)
	}
}

func TestExecReportsOutputWhileCapturingIt(t *testing.T) {
	var c captured

	ctx := WithOutput(context.Background(), c.add)

	// "go version" prints one line to stdout; an unknown subcommand prints to
	// stderr and exits non-zero. Both work on every platform the tests run on.
	res, err := Exec{}.Run(ctx, "go", "version")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(string(res.Stdout), "go version") {
		t.Fatalf("output no longer captured: %q", res.Stdout)
	}

	if len(c.lines) != 1 || !strings.HasPrefix(c.lines[0], "stdout: go version") {
		t.Fatalf("sink lines = %q", c.lines)
	}

	c.lines = nil

	res, err = Exec{}.Run(ctx, "go", "no-such-subcommand")
	if err == nil {
		t.Fatal("expected a failure")
	}

	if len(res.Stderr) == 0 || len(c.lines) == 0 || !strings.HasPrefix(c.lines[0], "stderr: ") {
		t.Fatalf("stderr not reported: captured %q, sink %q", res.Stderr, c.lines)
	}
}

func TestExecWithoutSinkIsUnchanged(t *testing.T) {
	res, err := Exec{}.Run(context.Background(), "go", "version")
	if err != nil || !strings.HasPrefix(string(res.Stdout), "go version") {
		t.Fatalf("%q %v", res.Stdout, err)
	}
}
