/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package planner_test

import (
	"context"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/internal/plugin/loader"
	"github.com/leoemaxie/molt/internal/plugin/plugintest"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// A package nothing on this machine offers is a manual step, until the person
// installs it by hand and its commands are on PATH.
func TestHandInstalledPackageIsSatisfied(t *testing.T) {
	for name, tt := range map[string]struct {
		paths map[string]string
		want  pluginapi.ActionStatus
	}{
		"not installed":  {nil, pluginapi.StatusManual},
		"installed":      {map[string]string{"code": "/usr/local/bin/code"}, pluginapi.StatusSatisfied},
		"wrong command":  {map[string]string{"codium": "/usr/bin/codium"}, pluginapi.StatusManual},
		"installed, apt": {map[string]string{"code": "/usr/bin/code", "apt-get": "/usr/bin/apt-get"}, pluginapi.StatusSatisfied},
	} {
		t.Run(name, func(t *testing.T) {
			env, _, rn := plugintest.Env(t, "linux")
			for k, v := range tt.paths {
				rn.Paths[k] = v
			}

			reg, warns := loader.Load(context.Background(), loader.Options{})
			if len(warns) > 0 {
				t.Fatal(warns)
			}

			m := manifest.New(manifest.Machine{OS: "windows", Arch: "amd64"})
			m.Items = []manifest.Item{item("winget", "Microsoft.VisualStudioCode")}

			plan, err := planner.Build(context.Background(), reg, env, m, planner.Options{})
			if err != nil {
				t.Fatal(err)
			}

			got, ok := byItem(plan)[m.Items[0].ID]
			if !ok {
				t.Fatalf("no action for VS Code: %+v", plan.Actions)
			}

			if got.Status != tt.want {
				t.Errorf("status = %s, want %s (%q, %q)", got.Status, tt.want, got.Description, got.Reason)
			}

			if tt.want == pluginapi.StatusSatisfied && (!strings.Contains(got.Description, "already installed") || !strings.Contains(got.Reason, "code on PATH")) {
				t.Errorf("explain why it is satisfied: %q %q", got.Description, got.Reason)
			}
		})
	}
}
