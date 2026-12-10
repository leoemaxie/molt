//go:build windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import "testing"

func TestUnicodeNeedsAModernHost(t *testing.T) {
	for name, tt := range map[string]struct {
		env  map[string]string
		want bool
	}{
		"windows terminal": {map[string]string{"WT_SESSION": "abc"}, true},
		"vs code":          {map[string]string{"TERM_PROGRAM": "vscode"}, true},
		"conemu":           {map[string]string{"ConEmuANSI": "ON"}, true},
		"classic console":  {map[string]string{}, false},
	} {
		if got := unicodeTerminal(func(k string) string { return tt.env[k] }); got != tt.want {
			t.Errorf("%s: unicodeTerminal = %v, want %v", name, got, tt.want)
		}
	}
}
