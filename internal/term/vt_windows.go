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
)

const enableVirtualTerminalProcessing = 0x0004

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

// enableVT enables ANSI escape sequence processing in the Windows console.
// Windows Terminal enables it by default; the classic console does not.
func enableVT(f *os.File) bool {
	h := syscall.Handle(f.Fd())

	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err != nil {
		return false
	}

	if mode&enableVirtualTerminalProcessing != 0 {
		return true
	}

	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode|enableVirtualTerminalProcessing))

	return r != 0
}
