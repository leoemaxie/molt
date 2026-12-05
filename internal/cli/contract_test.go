/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestAgentsDocListsEverySchema keeps AGENTS.md, which agents read to parse
// Molt's output, in step with the JSON schemas the commands emit.
func TestAgentsDocListsEverySchema(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}

	files, _ := filepath.Glob("*.go")
	pattern := regexp.MustCompile(`"(molt\.[a-z-]+\.v\d+)"`)

	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}

		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
			if !strings.Contains(string(doc), "`"+m[1]+"`") {
				t.Errorf("%s emits %s, which AGENTS.md does not list", f, m[1])
			}
		}
	}
}
