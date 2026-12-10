/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package fsutil holds small file system helpers shared across Molt.
package fsutil

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WriteFileAtomic writes data to a temporary file in the same directory and
// renames it into place, so readers never see a half written file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".molt-*")
	if err != nil {
		return err
	}

	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename

	if _, err := f.Write(data); err != nil {
		_ = f.Close()

		return err
	}

	_ = f.Chmod(perm) // best effort: Windows ignores most permission bits
	if err := f.Close(); err != nil {
		return err
	}

	return os.Rename(tmp, path)
}

// SHA256 returns the hex SHA-256 of data.
func SHA256(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// SHA256File returns the hex SHA-256 and size of a file.
func SHA256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()

	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}

	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// ExpandHome turns a leading "~/" (or "~\") into the given home directory and
// converts forward slashes to the OS separator.
func ExpandHome(p, home string) string {
	if p == "~" {
		return home
	}

	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, filepath.FromSlash(p[2:]))
	}

	return filepath.FromSlash(p)
}

// ContractHome turns an absolute path under home into "~/rel" with forward
// slashes, which is portable between machines and user names. Paths outside
// home are returned with forward slashes.
func ContractHome(p, home string) string {
	if home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && filepath.IsLocal(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}

	return filepath.ToSlash(p)
}

// Exists reports whether a path exists.
func Exists(p string) bool {
	_, err := os.Stat(p)

	return err == nil
}

// IsDir reports whether a path is an existing directory.
func IsDir(p string) bool {
	fi, err := os.Stat(p)

	return err == nil && fi.IsDir()
}

// CopyFile copies src to dst atomically. If dst exists with different
// content, it is first renamed to dst.molt-backup-<timestamp>, and that
// backup path is returned.
func CopyFile(src, dst string, now time.Time) (backup string, err error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}

	if old, err := os.ReadFile(dst); err == nil {
		if SHA256(old) == SHA256(data) {
			return "", nil
		}

		backup = fmt.Sprintf("%s.molt-backup-%s", dst, now.UTC().Format("20060102T150405Z"))
		if err := os.Rename(dst, backup); err != nil {
			return "", fmt.Errorf("back up %s: %w", dst, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := WriteFileAtomic(dst, data, 0o644); err != nil {
		return backup, err
	}

	return backup, nil
}

// SameContent reports whether two files exist and have identical bytes.
func SameContent(a, b string) bool {
	ha, _, err := SHA256File(a)
	if err != nil {
		return false
	}

	hb, _, err := SHA256File(b)

	return err == nil && ha == hb
}
