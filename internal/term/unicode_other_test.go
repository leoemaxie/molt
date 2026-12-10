//go:build !windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import "testing"

func TestUnicodeFollowsTheLocale(t *testing.T) {
	for name, tt := range map[string]struct {
		env  map[string]string
		want bool
	}{
		"utf-8 lang":         {map[string]string{"LANG": "en_US.UTF-8"}, true},
		"utf8 spelling":      {map[string]string{"LANG": "en_US.utf8"}, true},
		"C locale":           {map[string]string{"LANG": "C"}, false},
		"nothing set":        {map[string]string{}, false},
		"LC_ALL wins":        {map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, false},
		"LC_CTYPE over LANG": {map[string]string{"LC_CTYPE": "en_US.UTF-8", "LANG": "C"}, true},
		"latin1":             {map[string]string{"LANG": "de_DE.ISO-8859-1"}, false},
	} {
		if got := unicodeTerminal(func(k string) string { return tt.env[k] }); got != tt.want {
			t.Errorf("%s: unicodeTerminal = %v, want %v", name, got, tt.want)
		}
	}
}
