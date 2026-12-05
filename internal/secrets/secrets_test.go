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

func TestScanFinds(t *testing.T) {
	cases := map[string]string{ //nolint:gosec // G101: fake credentials that exercise the scanner
		"private key": "-----BEGIN OPENSSH PRIVATE KEY-----",
		"GitHub":      "export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
		"AWS":         "aws_access_key_id = AKIAIOSFODNN7EXAMPLF",
		"assignment":  `password = "Xk9mQ2vL7pRtZ4w"`,
		"Slack":       "token: xoxb-123456789012-abcdefghij",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			ms := Scan([]byte("first line\n" + text + "\n"))
			if len(ms) == 0 {
				t.Fatalf("no match in %q", text)
			}

			if ms[0].Line != 2 {
				t.Errorf("line = %d", ms[0].Line)
			}

			if strings.Contains(ms[0].Masked, text[len(text)-6:]) {
				t.Errorf("mask leaked the secret: %s", ms[0].Masked)
			}
		})
	}
}

func TestScanIgnores(t *testing.T) {
	for _, text := range []string{
		`password = "changeme123"`,
		`token = ${GITHUB_TOKEN}`,
		`api_key = "your_api_key_here"`,
		`secret = aaaaaaaaaaaa`,
		`export PATH=$HOME/bin:$PATH`,
	} {
		if ms := Scan([]byte(text)); len(ms) > 0 {
			t.Errorf("false positive on %q: %v", text, ms)
		}
	}
}

func TestLooksSecret(t *testing.T) {
	if !LooksSecret("NPM_TOKEN", "abc") || LooksSecret("GOPATH", `C:\Users\leo\go`) {
		t.Fatal("LooksSecret")
	}
}
