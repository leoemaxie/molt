/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
)

// A pairing code is 24 letters and digits shown in groups of four. The first
// 16 characters are the first 10 bytes of the server certificate's SHA-256
// fingerprint (80 bits, so an attacker cannot make a look alike certificate);
// the last 8 are a secret PIN (40 bits) the client must present. The user
// carries the code from one screen to the other, so a stranger on the same
// network can neither impersonate the old computer nor read from it.
const (
	fpBytes   = 10
	pinBytes  = 5
	codeChars = 24
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// code is the decoded form of a pairing code.
type code struct {
	fp  [fpBytes]byte
	pin string // canonical text of the PIN, as sent in the Authorization header
}

func newPIN() (string, error) {
	b := make([]byte, pinBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return b32.EncodeToString(b), nil
}

func fingerprint(der []byte) [fpBytes]byte {
	sum := sha256.Sum256(der)

	var fp [fpBytes]byte
	copy(fp[:], sum[:fpBytes])

	return fp
}

// formatCode builds the pairing code displayed to the user.
func formatCode(fp [fpBytes]byte, pin string) string {
	raw := b32.EncodeToString(fp[:]) + pin

	var parts []string
	for i := 0; i < len(raw); i += 4 {
		parts = append(parts, raw[i:i+4])
	}

	return strings.Join(parts, "-")
}

// parseCode reads a pairing code typed or pasted by the user. Case, spaces
// and dashes are ignored.
func parseCode(s string) (code, error) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\t", "", "\n", "").Replace(s))
	if len(s) != codeChars {
		return code{}, fmt.Errorf("a pairing code has %d letters and digits, this one has %d", codeChars, len(s))
	}

	fpRaw, err := b32.DecodeString(s[:16])
	if err != nil || len(fpRaw) != fpBytes {
		return code{}, errors.New("the pairing code has characters it should not; letters A to Z and digits 2 to 7 only")
	}

	if _, err := b32.DecodeString(s[16:]); err != nil {
		return code{}, errors.New("the pairing code has characters it should not; letters A to Z and digits 2 to 7 only")
	}

	var c code
	copy(c.fp[:], fpRaw)
	c.pin = s[16:]

	return c, nil
}

// pinnedTLS returns a client TLS configuration that accepts exactly the
// certificate named by the pairing code. Ordinary chain checking cannot work
// for a self signed certificate on a private address, so it is replaced by
// the pin, which is stricter.
func pinnedTLS(want [fpBytes]byte) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The certificate is verified below, by fingerprint.
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the other computer sent no certificate")
			}

			got := fingerprint(cs.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
				return errors.New("this is not the computer the pairing code belongs to")
			}

			return nil
		},
	}
}
