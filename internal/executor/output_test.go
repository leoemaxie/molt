/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package executor

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func TestOutputReachesTheCallbackWithTheActionID(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	env.Runner = runner.Exec{} // a real process, so there is real output

	var (
		mu    sync.Mutex
		lines []string
	)

	act := pluginapi.Action{
		ID: "act1", Plugin: "t", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
		Description: "print the Go version", Command: []string{"go", "version"},
	}

	res, err := Run(context.Background(), env, []pluginapi.Action{act}, Options{
		Output: func(id, stream, line string) {
			mu.Lock()
			defer mu.Unlock()

			lines = append(lines, id+"/"+stream+"/"+line)
		},
	})
	if err != nil || res.Done != 1 {
		t.Fatalf("run: %+v %v", res, err)
	}

	if len(lines) != 1 || !strings.HasPrefix(lines[0], "act1/stdout/go version") {
		t.Fatalf("output = %q", lines)
	}
}

func TestNoOutputCallbackNeedsNoSink(t *testing.T) {
	env, _, _ := plugintest.Env(t, "linux")
	env.Runner = runner.Exec{}

	act := pluginapi.Action{
		ID: "act1", Plugin: "t", Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
		Description: "print the Go version", Command: []string{"go", "version"},
	}

	if res, err := Run(context.Background(), env, []pluginapi.Action{act}, Options{}); err != nil || res.Done != 1 {
		t.Fatalf("run: %+v %v", res, err)
	}
}
