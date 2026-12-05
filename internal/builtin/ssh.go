/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package builtin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// SSH carries SSH client configuration and reminds the user to move private
// keys. Private keys are read only to check for a passphrase; their
// contents never leave the machine.
type SSH struct{}

// Info implements plugin.Plugin.
func (SSH) Info() pluginapi.Info {
	return info("ssh", "SSH client config, known hosts and key reminders", 40, nil,
		pluginapi.CapDetect, pluginapi.CapCollect, pluginapi.CapPlan, pluginapi.CapDoctor)
}

func sshDir(env *plugin.Env) string { return filepath.Join(env.Home(), ".ssh") }

// Detect implements plugin.Detector.
func (SSH) Detect(_ context.Context, env *plugin.Env) (bool, error) {
	return fsutil.IsDir(sshDir(env)), nil
}

// Collect implements plugin.Collector.
func (SSH) Collect(_ context.Context, env *plugin.Env) ([]manifest.Item, error) {
	dir := sshDir(env)

	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var (
		items []manifest.Item
		errs  []error
	)

	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}

		name := e.Name()

		path := filepath.Join(dir, name)
		switch {
		case name == "config" || name == "known_hosts" || name == "authorized_keys":
			it, err := captureItem(env, "ssh", "SSH "+strings.ReplaceAll(name, "_", " "), name, path)
			if err != nil {
				errs = append(errs, err)

				continue
			}

			if name == "authorized_keys" {
				it.Include = false
				it.Note = "Only needed if other machines log in to this one."
			}

			items = append(items, it)
		case strings.HasSuffix(name, ".pub") || strings.HasSuffix(name, ".old") || name == "known_hosts.old":
			continue
		default:
			encrypted, isKey := inspectPrivateKey(path)
			if !isKey {
				continue
			}

			loc := fsutil.ContractHome(path, env.Home())
			it := secretItem("ssh", "SSH key "+name, loc, "Copy this key yourself and keep it private. Molt never copies secrets.")
			it.Attrs["encrypted"] = fmt.Sprint(encrypted)
			items = append(items, it)
		}
	}

	return items, errors.Join(errs...)
}

// Plan implements plugin.Planner.
func (SSH) Plan(_ context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	return fileActions(env, "ssh", items), nil
}

// Doctor implements plugin.Checker: private keys without a passphrase.
func (SSH) Doctor(_ context.Context, _ *plugin.Env, m *manifest.Manifest) ([]pluginapi.Finding, error) {
	var out []pluginapi.Finding

	for _, it := range m.Items {
		if it.Plugin != "ssh" || it.Kind != manifest.KindSecret || it.Attrs["encrypted"] != "false" {
			continue
		}

		loc := it.Attrs["location"]
		out = append(out, pluginapi.Finding{
			Rule: "ssh-key-no-passphrase", Severity: pluginapi.SeverityWarning, Plugin: "ssh", ItemID: it.ID, Location: loc,
			Title:  fmt.Sprintf("%s has no passphrase", it.Name),
			Detail: "Anyone who copies this file can use the key. Moving to a new machine is a good moment to fix that.",
			Fix:    fmt.Sprintf("ssh-keygen -p -f %s", loc),
		})
	}

	return out, nil
}

// inspectPrivateKey reports whether path is a private key and whether it is
// protected by a passphrase. Only the header and the cipher name are read.
func inspectPrivateKey(path string) (encrypted, isKey bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()

	head := make([]byte, 64)

	n, _ := io.ReadFull(f, head)
	if !bytes.HasPrefix(head[:n], []byte("-----BEGIN ")) || !bytes.Contains(head[:n], []byte("PRIVATE KEY")) {
		return false, false
	}

	rest, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return false, true
	}

	data := make([]byte, 0, n+len(rest))
	data = append(data, head[:n]...)
	data = append(data, rest...)

	text := string(data)
	switch {
	case strings.Contains(text, "BEGIN ENCRYPTED PRIVATE KEY"), strings.Contains(text, "Proc-Type: 4,ENCRYPTED"):
		return true, true
	case strings.Contains(text, "BEGIN OPENSSH PRIVATE KEY"):
		return opensshEncrypted(text), true
	}

	return false, true
}

// opensshEncrypted reads the cipher name from an OpenSSH key:
// "openssh-key-v1\0" then a length prefixed cipher name ("none" if open).
func opensshEncrypted(text string) bool {
	var body strings.Builder

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-----") {
			continue
		}

		body.WriteString(line)
	}

	raw, err := base64.StdEncoding.DecodeString(body.String())

	const magic = "openssh-key-v1\x00"
	if err != nil || len(raw) < len(magic)+4 || string(raw[:len(magic)]) != magic {
		return true // unreadable: do not claim it is unprotected
	}

	raw = raw[len(magic):]

	l := binary.BigEndian.Uint32(raw[:4])
	if int(l) > len(raw)-4 {
		return true
	}

	return string(raw[4:4+l]) != "none"
}
