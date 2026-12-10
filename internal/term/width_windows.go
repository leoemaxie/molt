//go:build windows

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

type coord struct{ x, y int16 }

type smallRect struct{ left, top, right, bottom int16 }

type consoleScreenBufferInfo struct {
	size              coord
	cursorPosition    coord
	attributes        uint16
	window            smallRect
	maximumWindowSize coord
}

var procGetConsoleScreenBufferInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleScreenBufferInfo")

// terminalWidth is the width of the visible console window, or 0.
func terminalWidth(f *os.File) int {
	var info consoleScreenBufferInfo

	r, _, _ := procGetConsoleScreenBufferInfo.Call(f.Fd(), uintptr(unsafe.Pointer(&info))) //nolint:gosec // G103: Windows API call
	if r == 0 {
		return 0
	}

	return int(info.window.right-info.window.left) + 1
}
