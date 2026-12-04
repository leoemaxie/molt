/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package eol

import (
	"testing"
	"time"
)

func TestLookup(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		product, version, cycle string
		ended                   bool
	}{
		{"node", "v16.20.2", "16", true},
		{"node", "22.1.0", "22", false},
		{"python", "3.10.12", "3.10", true}, // not 3.1
		{"python3", "3.12.1", "3.12", false},
		{"go", "1.27.2", "1.27", false},
		{"go", "1.24", "1.24", true},
	}
	for _, tt := range tests {
		st := Lookup(tt.product, tt.version)
		if !st.Known || st.Cycle != tt.cycle || st.Ended(now) != tt.ended {
			t.Errorf("%s %s: got %+v ended=%v", tt.product, tt.version, st, st.Ended(now))
		}
	}

	if Lookup("cobol", "1").Known {
		t.Error("unknown product should not be known")
	}

	if !Lookup("node", "24.0.0").EndsWithin(time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), 90*24*time.Hour) {
		t.Error("EndsWithin")
	}
}
