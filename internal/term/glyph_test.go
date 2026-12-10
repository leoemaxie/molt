/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGlyphsForAreComplete(t *testing.T) {
	for _, unicode := range []bool{true, false} {
		g := GlyphsFor(unicode)

		for name, v := range map[string]string{"OK": g.OK, "Fail": g.Fail, "Manual": g.Manual, "Earlier": g.Earlier, "Bar": g.Bar, "Ellipsis": g.Ellipsis} {
			if v == "" {
				t.Errorf("unicode=%v: %s is empty", unicode, name)
			}
		}

		if len(g.Spinner) < 2 {
			t.Errorf("unicode=%v: spinner needs frames", unicode)
		}
	}

	for _, s := range append(GlyphsFor(false).Spinner, GlyphsFor(false).OK, GlyphsFor(false).Fail, GlyphsFor(false).Earlier, GlyphsFor(false).Bar, GlyphsFor(false).Ellipsis) {
		for _, r := range s {
			if r > 0x7e {
				t.Errorf("ASCII set has %q", r)
			}
		}
	}
}

func TestWidthFallsBackToColumnsThenEighty(t *testing.T) {
	// A regular file is not a terminal, so the terminal cannot answer.
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()

	t.Setenv("COLUMNS", "132")

	if got := Width(f); got != 132 {
		t.Errorf("COLUMNS=132: Width = %d", got)
	}

	t.Setenv("COLUMNS", "not a number")

	if got := Width(f); got != 80 {
		t.Errorf("bad COLUMNS: Width = %d", got)
	}

	t.Setenv("COLUMNS", "")

	if got := Width(f); got != 80 {
		t.Errorf("no COLUMNS: Width = %d", got)
	}
}
