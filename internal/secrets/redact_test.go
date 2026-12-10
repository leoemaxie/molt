/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package secrets

import (
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	ghToken := "ghp_" + strings.Repeat("aB3dE5gH7j", 4)
	aws := "AKIA" + "IOSFODNN7EXAMPLE"

	tests := []struct {
		name, in string
		hides    string // must not survive
	}{
		{"github token", "pushing with " + ghToken + " now", ghToken},
		{"aws key", "key=" + aws, aws},
		{"credential assignment", "login with password=Zx9Qm4Lp8Wv2Rt6Y", "Zx9Qm4Lp8Wv2Rt6Y"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Redact(tt.in)
			if strings.Contains(got, tt.hides) {
				t.Errorf("secret survived: %q", got)
			}

			if !strings.Contains(got, "[redacted]") {
				t.Errorf("no marker in %q", got)
			}
		})
	}
}

func TestRedactLeavesOrdinaryOutputAlone(t *testing.T) {
	for _, line := range []string{
		"Installing git 2.47.1 ...",
		"password = changeme", // too short and low entropy to be a secret
		"token: <your-token-here>",
		"",
	} {
		if got := Redact(line); got != line {
			t.Errorf("Redact(%q) = %q", line, got)
		}
	}
}
