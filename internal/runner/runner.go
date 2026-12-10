/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package runner runs external commands behind an interface, so plugins can
// be tested with a fake and every command gets a deadline.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Result is the captured output of a finished command.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Combined returns stdout followed by stderr. Some tools (java -version)
// print their useful output on stderr.
func (r Result) Combined() string {
	return string(r.Stdout) + string(r.Stderr)
}

// ExitError reports a command that ran and exited with a non-zero code.
type ExitError struct {
	Command []string
	Code    int
	Stderr  string
}

func (e *ExitError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if len(msg) > 400 {
		msg = msg[len(msg)-400:]
	}

	if msg == "" {
		return fmt.Sprintf("%s exited with code %d", strings.Join(e.Command, " "), e.Code)
	}

	return fmt.Sprintf("%s exited with code %d: %s", strings.Join(e.Command, " "), e.Code, msg)
}

// Runner runs commands.
type Runner interface {
	// Run executes name with args. A non-zero exit returns the Result and an
	// *ExitError; failure to start returns an error.
	Run(ctx context.Context, name string, args ...string) (Result, error)
	// LookPath finds a command on PATH.
	LookPath(name string) (string, error)
}

// Exec runs real processes.
type Exec struct {
	// Timeout bounds every command. Zero means only the context's deadline.
	Timeout time.Duration
}

// Run implements Runner.
func (e Exec) Run(ctx context.Context, name string, args ...string) (Result, error) {
	if e.Timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}

	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if fn := sinkFrom(ctx); fn != nil {
		out, errs := &teeLines{stream: StreamStdout, fn: fn}, &teeLines{stream: StreamStderr, fn: fn}
		cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, out), io.MultiWriter(&stderr, errs)

		defer out.close()
		defer errs.close()
	}

	cmd.WaitDelay = 5 * time.Second
	// Output is captured, so an interactive prompt would block forever.
	// Make Git fail instead of prompting for credentials.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	hideWindow(cmd)
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}

	var ee *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case ctx.Err() != nil:
		return res, fmt.Errorf("%s: %w", name, ctx.Err())
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()

		return res, &ExitError{Command: append([]string{name}, args...), Code: res.ExitCode, Stderr: stderr.String()}
	default:
		return res, fmt.Errorf("run %s: %w", name, err)
	}
}

// LookPath implements Runner.
func (Exec) LookPath(name string) (string, error) { return exec.LookPath(name) }

// Has reports whether a command is on PATH.
func Has(r Runner, name string) bool {
	_, err := r.LookPath(name)

	return err == nil
}
