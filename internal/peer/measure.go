/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package peer moves files between two computers on the same network. The
// old computer serves a bundle and a few folders (package caches); the new
// one pulls only what it does not already have. Transport is HTTPS with the
// server certificate pinned by a pairing code, and every file is checked
// against its SHA-256 before it is kept.
package peer

import (
	"io/fs"
	"os"
	"path/filepath"
)

// Measure counts the regular files under dir and their total size. Symbolic
// links and special files are not followed or counted, because they are not
// transferred either.
func Measure(dir string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if os.IsPermission(werr) {
				return nil // unreadable entries are skipped, not fatal
			}

			return werr
		}

		if !d.Type().IsRegular() {
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			return nil //nolint:nilerr // a file that vanished is not counted
		}

		files++
		bytes += info.Size()

		return nil
	})

	return files, bytes, err
}
