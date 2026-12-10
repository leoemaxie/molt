//go:build windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

// unicodeTerminal is true in Windows Terminal and other modern hosts that
// announce themselves. The classic console host often lacks the glyphs.
func unicodeTerminal(getenv func(string) string) bool {
	return getenv("WT_SESSION") != "" || getenv("TERM_PROGRAM") != "" || getenv("ConEmuANSI") == "ON"
}
