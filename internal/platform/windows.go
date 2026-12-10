//go:build windows

/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// windows is the Windows adapter. It reads and writes persistent
// environment variables in the registry using only the standard library.
type windows struct{ base }

func current() Platform { return windows{} }

const (
	userEnvKey   = `Environment`
	systemEnvKey = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`

	regSZ       = 1
	regExpandSZ = 2

	errNoMoreItems syscall.Errno = 259

	hwndBroadcast   = 0xffff
	wmSettingChange = 0x001A
	smtoAbortIfHung = 0x0002
	tokenElevation  = 20
	maxValueNameLen = 16384
	maxValueDataLen = 32768 // UTF-16 units; environment values are limited to 32767 characters
)

var (
	advapi32                = syscall.NewLazyDLL("advapi32.dll")
	procRegEnumValueW       = advapi32.NewProc("RegEnumValueW")
	procRegSetValueExW      = advapi32.NewProc("RegSetValueExW")
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procExpandEnvStringsW   = kernel32.NewProc("ExpandEnvironmentStringsW")
)

func (w windows) LocalDataDir() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return d
	}

	return filepath.Join(w.Home(), "AppData", "Local")
}

func (w windows) StateDir() string { return filepath.Join(w.LocalDataDir(), "molt") }

func (w windows) PluginDirs() []string {
	return []string{filepath.Join(w.ConfigDir(), "molt", "plugins")}
}

func (windows) Executables(name string) []string {
	if filepath.Ext(name) != "" {
		return []string{name}
	}

	exts := strings.Split(strings.ToLower(os.Getenv("PATHEXT")), ";")
	if len(exts) == 0 || exts[0] == "" {
		exts = []string{".com", ".exe", ".bat", ".cmd"}
	}

	out := make([]string, 0, len(exts))
	for _, e := range exts {
		if e != "" {
			out = append(out, name+e)
		}
	}

	return out
}

func (windows) UserEnv() ([]EnvVar, error) {
	vals, err := readEnvKey(syscall.HKEY_CURRENT_USER, userEnvKey)
	if err != nil {
		return nil, err
	}

	out := make([]EnvVar, 0, len(vals))
	for _, v := range vals {
		if strings.EqualFold(v.Name, "Path") {
			continue
		}

		out = append(out, v)
	}

	return out, nil
}

func (windows) SetUserEnv(v EnvVar) error {
	if err := writeEnvValue(v); err != nil {
		return err
	}

	broadcastEnvChange()

	return nil
}

func (w windows) PathEntries() ([]PathEntry, error) {
	var out []PathEntry

	for _, scope := range []struct {
		root syscall.Handle
		key  string
		name string
	}{
		{syscall.HKEY_LOCAL_MACHINE, systemEnvKey, "system"},
		{syscall.HKEY_CURRENT_USER, userEnvKey, "user"},
	} {
		vals, err := readEnvKey(scope.root, scope.key)
		if err != nil {
			return nil, fmt.Errorf("read %s PATH: %w", scope.name, err)
		}

		for _, v := range vals {
			if !strings.EqualFold(v.Name, "Path") {
				continue
			}

			for _, d := range strings.Split(v.Value, ";") {
				if d = strings.TrimSpace(d); d != "" {
					out = append(out, PathEntry{Dir: d, Expanded: w.ExpandVars(d), Scope: scope.name})
				}
			}
		}
	}

	return out, nil
}

func (w windows) AddUserPath(dir string) error {
	vals, err := readEnvKey(syscall.HKEY_CURRENT_USER, userEnvKey)
	if err != nil {
		return err
	}

	current := ""

	for _, v := range vals {
		if strings.EqualFold(v.Name, "Path") {
			current = v.Value
		}
	}

	entries := SplitPathWindows(current)
	if slices.ContainsFunc(entries, func(e string) bool { return SamePath("windows", e, dir) }) {
		return nil
	}

	entries = append(entries, dir)

	return w.SetUserEnv(EnvVar{Name: "Path", Value: strings.Join(entries, ";"), Expand: true})
}

// SplitPathWindows splits a registry PATH value on semicolons.
func SplitPathWindows(v string) []string {
	var out []string

	for _, p := range strings.Split(v, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}

func (w windows) RefreshPath() error {
	entries, err := w.PathEntries()
	if err != nil {
		return err
	}

	dirs := make([]string, 0, len(entries))
	for _, e := range entries {
		dirs = append(dirs, e.Expanded)
	}

	return os.Setenv("PATH", strings.Join(dirs, ";"))
}

func (windows) ExpandVars(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}

	src, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return s
	}

	buf := make([]uint16, maxValueDataLen)
	r, _, _ := procExpandEnvStringsW.Call(uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) //nolint:gosec // G103: Win32 calls take pointers through unsafe

	n := int(r)
	if n == 0 || n > len(buf) {
		return s
	}

	return syscall.UTF16ToString(buf[:n])
}

func (windows) Bootstrap(command string) ([]pluginapi.Action, bool) {
	ids := map[string]string{
		"mise": "jdx.mise",
		"git":  "Git.Git",
		"code": "Microsoft.VisualStudioCode",
	}
	if id, ok := ids[command]; ok {
		actions := []pluginapi.Action{{
			Type:        pluginapi.ActionExec,
			Description: fmt.Sprintf("Install %s with winget (needed by later steps)", command),
			Command:     []string{"winget", "install", "--id", id, "--exact", "--source", "winget", "--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"},
			Requires:    []string{"winget"},
			Provides:    []string{command},
		}}
		if command == "mise" {
			// Runtimes installed by mise are reached through its shims folder.
			actions = append(actions, pluginapi.Action{
				Type:        pluginapi.ActionPath,
				Description: "Add the mise shims folder to your PATH",
				Value:       `%LOCALAPPDATA%\mise\shims`,
			})
		}

		return actions, true
	}

	if command == "scoop" {
		return []pluginapi.Action{{
			Type:        pluginapi.ActionManual,
			Description: "Install Scoop from https://scoop.sh (one PowerShell command), then run molt apply again",
			Provides:    []string{"scoop"},
		}}, true
	}

	return nil, false
}

// ElevateCommand returns cmd unchanged: winget and other Windows installers
// show the UAC prompt themselves.
func (windows) ElevateCommand(cmd []string) []string { return cmd }

func (windows) IsElevated() bool {
	var token syscall.Token

	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		return false
	}

	if err := syscall.OpenProcessToken(proc, syscall.TOKEN_QUERY, &token); err != nil {
		return false
	}

	defer func() { _ = token.Close() }()

	var (
		elevated uint32
		size     uint32
	)

	err = syscall.GetTokenInformation(token, tokenElevation, (*byte)(unsafe.Pointer(&elevated)), uint32(unsafe.Sizeof(elevated)), &size) //nolint:gosec // G103: Win32 calls take pointers through unsafe

	return err == nil && elevated != 0
}

func readEnvKey(root syscall.Handle, path string) ([]EnvVar, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}

	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ, &h); err != nil {
		return nil, err
	}
	defer syscall.RegCloseKey(h)

	name := make([]uint16, maxValueNameLen)
	data := make([]uint16, maxValueDataLen+1)

	var out []EnvVar

	for i := uint32(0); ; i++ {
		nameLen := uint32(len(name))     //nolint:gosec // G115: registry value lengths are far below 4 GiB
		dataLen := uint32(len(data) * 2) //nolint:gosec // G115: registry value lengths are far below 4 GiB

		var typ uint32

		r, _, _ := procRegEnumValueW.Call(
			uintptr(h), uintptr(i),
			uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nameLen)), //nolint:gosec // G103: Win32 calls take pointers through unsafe
			0, uintptr(unsafe.Pointer(&typ)), //nolint:gosec // G103: Win32 calls take pointers through unsafe
			uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&dataLen)), //nolint:gosec // G103: Win32 calls take pointers through unsafe
		)
		if syscall.Errno(r) == errNoMoreItems {
			break
		}

		if r != 0 {
			return out, syscall.Errno(r)
		}

		if typ != regSZ && typ != regExpandSZ {
			continue
		}

		out = append(out, EnvVar{
			Name:   syscall.UTF16ToString(name[:nameLen]),
			Value:  syscall.UTF16ToString(data[:dataLen/2]),
			Expand: typ == regExpandSZ,
		})
	}

	return out, nil
}

func writeEnvValue(v EnvVar) error {
	if v.Name == "" {
		return errors.New("environment variable name is empty")
	}

	key, err := syscall.UTF16PtrFromString(userEnvKey)
	if err != nil {
		return err
	}

	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, key, 0, syscall.KEY_SET_VALUE, &h); err != nil {
		return err
	}
	defer syscall.RegCloseKey(h)

	name, err := syscall.UTF16PtrFromString(v.Name)
	if err != nil {
		return err
	}

	data, err := syscall.UTF16FromString(v.Value)
	if err != nil {
		return err
	}

	typ := uint32(regSZ)
	if v.Expand {
		typ = regExpandSZ
	}

	r, _, _ := procRegSetValueExW.Call(
		uintptr(h), uintptr(unsafe.Pointer(name)), 0, uintptr(typ), //nolint:gosec // G103: Win32 calls take pointers through unsafe
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2), //nolint:gosec // G103: Win32 calls take pointers through unsafe
	)
	if r != 0 {
		return syscall.Errno(r)
	}

	return nil
}

// broadcastEnvChange tells Explorer and new terminals that the environment
// changed, the same way the System Properties dialog does.
func broadcastEnvChange() {
	msg, _ := syscall.UTF16PtrFromString("Environment")

	var result uintptr

	_, _, _ = procSendMessageTimeoutW.Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(msg)), //nolint:gosec // G103: Win32 calls take pointers through unsafe
		smtoAbortIfHung, 5000, uintptr(unsafe.Pointer(&result)), //nolint:gosec // G103: Win32 calls take pointers through unsafe
	)
}
