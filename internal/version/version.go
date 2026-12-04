/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package version reports the Molt build version. Release builds set the
// variables with -ldflags "-X".
package version

import "runtime/debug"

// Set at build time by GoReleaser.
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// String returns the version, falling back to module build info for
// "go install" builds.
func String() string {
	if Version != "dev" {
		return Version
	}

	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}

	return Version
}
