/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/pkg/manifest"
)

// protectedHomeDirs are never filled by a pull, whatever a server asks.
var protectedHomeDirs = []string{".ssh", ".gnupg", ".aws", ".kube", ".config"}

// ShareDest decides where a share lands on this computer. The server only
// suggests a home relative path; anything outside the home folder, or inside
// a place that holds credentials, is refused.
func ShareDest(home, path string) (string, error) {
	rel, ok := strings.CutPrefix(path, "~/")
	if !ok || rel == "" {
		return "", fmt.Errorf("share path %q is not inside the home folder", path)
	}

	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("share path %q is not allowed", path)
	}

	if slices.Contains(protectedHomeDirs, strings.SplitN(rel, "/", 2)[0]) {
		return "", fmt.Errorf("share path %q is in a protected folder", path)
	}

	return filepath.Join(home, local), nil
}

// SharesFromManifest turns the shares recorded in a bundle into folders to
// serve from this computer. only limits it to the named shares.
func SharesFromManifest(m *manifest.Manifest, home string, only []string) []Share {
	var out []Share

	for _, s := range m.Shares {
		if len(only) > 0 && !slices.Contains(only, s.Name) {
			continue
		}

		out = append(out, Share{Name: s.Name, Description: s.Description, Dir: fsutil.ExpandHome(s.Path, home), Path: s.Path})
	}

	return out
}

// LANAddresses lists this computer's private IPv4 addresses.
func LANAddresses() []string {
	var out []string

	addrs, _ := net.InterfaceAddrs()
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok && n.IP.IsPrivate() && n.IP.To4() != nil {
			out = append(out, n.IP.String())
		}
	}

	return out
}

// ResolveShareDest decides where a share lands when the sharing computer may
// run another operating system. On the same system the recorded path is
// used. Across systems the share goes where this machine's own plugin keeps
// it (local maps share names to "~/" paths); a share with no local
// counterpart is refused, because its files would mean nothing here.
func ResolveShareDest(home string, s ShareInfo, serverOS, localOS string, local map[string]string) (string, error) {
	if serverOS == "" || serverOS == localOS {
		return ShareDest(home, s.Path)
	}

	p, ok := local[s.Name]
	if !ok {
		return "", fmt.Errorf("share %s comes from %s and has no place on %s", s.Name, serverOS, localOS)
	}

	return ShareDest(home, p)
}
