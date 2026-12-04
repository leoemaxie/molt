/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package runner

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// Fake is a Runner for tests. Commands are matched by their full command
// line ("git config --global --list").
type Fake struct {
	mu       sync.Mutex
	Commands map[string]Result
	Errors   map[string]error
	Paths    map[string]string // command name -> path; missing means not on PATH
	Calls    []string
	// Handler, when set, is consulted first. Return handled=false to fall
	// back to Commands.
	Handler func(name string, args []string) (res Result, err error, handled bool)
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{Commands: map[string]Result{}, Errors: map[string]error{}, Paths: map[string]string{}}
}

// Set registers output for a command line and puts the command on PATH.
func (f *Fake) Set(line, stdout string) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Commands[line] = Result{Stdout: []byte(stdout)}
	name, _, _ := strings.Cut(line, " ")
	f.Paths[name] = "/fake/bin/" + name

	return f
}

// Run implements Runner.
func (f *Fake) Run(_ context.Context, name string, args ...string) (Result, error) {
	line := strings.Join(append([]string{name}, args...), " ")

	f.mu.Lock()
	defer f.mu.Unlock()

	f.Calls = append(f.Calls, line)
	if f.Handler != nil {
		if res, err, ok := f.Handler(name, args); ok {
			return res, err
		}
	}

	if err, ok := f.Errors[line]; ok {
		return Result{}, err
	}

	if r, ok := f.Commands[line]; ok {
		if r.ExitCode != 0 {
			return r, &ExitError{Command: append([]string{name}, args...), Code: r.ExitCode, Stderr: string(r.Stderr)}
		}

		return r, nil
	}

	return Result{ExitCode: 127}, &ExitError{Command: append([]string{name}, args...), Code: 127, Stderr: "fake: no such command"}
}

// LookPath implements Runner.
func (f *Fake) LookPath(name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if p, ok := f.Paths[name]; ok {
		return p, nil
	}

	return "", errors.New("not found")
}

// Called reports whether a command line was run.
func (f *Fake) Called(line string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, c := range f.Calls {
		if c == line {
			return true
		}
	}

	return false
}
