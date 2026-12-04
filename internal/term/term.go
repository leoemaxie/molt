/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package term handles terminal detection and minimal ANSI styling without
// third party dependencies. Color is disabled when output is not a terminal,
// when NO_COLOR is set, or when the terminal cannot show it.
package term

import "os"

// IsTerminal reports whether f is an interactive terminal.
func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()

	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// ColorEnabled decides whether to color output written to f.
func ColorEnabled(f *os.File) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}

	return IsTerminal(f) && enableVT(f)
}

// Style applies ANSI styles when enabled.
type Style struct{ On bool }

func (s Style) wrap(code, text string) string {
	if !s.On {
		return text
	}

	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// Bold text.
func (s Style) Bold(t string) string { return s.wrap("1", t) }

// Dim text.
func (s Style) Dim(t string) string { return s.wrap("2", t) }

// Red text.
func (s Style) Red(t string) string { return s.wrap("31", t) }

// Green text.
func (s Style) Green(t string) string { return s.wrap("32", t) }

// Yellow text.
func (s Style) Yellow(t string) string { return s.wrap("33", t) }

// Cyan text.
func (s Style) Cyan(t string) string { return s.wrap("36", t) }
