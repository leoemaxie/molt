/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import (
	"os"
	"strconv"
	"strings"
)

// Glyphs are the symbols the terminal views draw with.
type Glyphs struct {
	OK       string // a step finished
	Fail     string // a step failed
	Manual   string // something only the person can do
	Earlier  string // finished in an earlier run
	Bar      string // prefix of a line a step printed
	Ellipsis string // marks a line cut to fit
	Spinner  []string
}

var (
	unicodeGlyphs = Glyphs{
		OK: "✓", Fail: "✗", Manual: "!", Earlier: "↻", Bar: "│", Ellipsis: "…",
		Spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
	}
	asciiGlyphs = Glyphs{
		OK: "+", Fail: "x", Manual: "!", Earlier: "=", Bar: "|", Ellipsis: "...",
		Spinner: []string{"-", "\\", "|", "/"},
	}
)

// GlyphsFor returns Unicode symbols when unicode is true, else ASCII ones.
func GlyphsFor(unicode bool) Glyphs {
	if unicode {
		return unicodeGlyphs
	}

	return asciiGlyphs
}

// Unicode reports whether the terminal can be expected to draw the Unicode
// symbols in GlyphsFor.
func Unicode() bool { return unicodeTerminal(os.Getenv) }

// Width is the width of the terminal f in columns. When the terminal cannot
// say, it falls back to the COLUMNS variable and then to 80.
func Width(f *os.File) int {
	if w := terminalWidth(f); w > 0 {
		return w
	}

	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS"))); err == nil && n > 0 {
		return n
	}

	return 80
}
