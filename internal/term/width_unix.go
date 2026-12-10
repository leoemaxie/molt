//go:build linux || darwin || freebsd

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package term

import (
	"os"
	"syscall"
	"unsafe"
)

type winsize struct{ rows, cols, xpixel, ypixel uint16 }

// terminalWidth is the width of the terminal in columns, or 0.
func terminalWidth(f *os.File) int {
	var ws winsize

	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws))) //nolint:gosec // G103: ioctl needs a pointer
	if errno != 0 {
		return 0
	}

	return int(ws.cols)
}
