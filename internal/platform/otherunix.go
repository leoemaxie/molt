//go:build !windows && !linux && !darwin

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

// current returns the generic Unix adapter (FreeBSD and others): XDG
// folders and the env file, with no bootstrap rules of its own. Commands a
// plan needs come from the package catalog when a manager is present.
func current() Platform {
	return posix{installDirs: []string{"$HOME/.local/bin", miseShims, "/usr/local/bin"}}
}
