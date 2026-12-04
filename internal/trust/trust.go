/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package trust signs and verifies registry indexes with Ed25519, using only
// the standard library. A registry publishes index.json and index.json.sig;
// Molt installs plugins only from an index signed by a key the user trusts,
// unless they explicitly allow unsigned plugins.
package trust

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	keyPrefix = "molt-ed25519"
	sigPrefix = "molt-sig-v1"
)

//go:embed official.keys
var officialKeys string

// Key is a public key with a short identifier.
type Key struct {
	ID   string
	Name string
	Pub  ed25519.PublicKey
}

// ErrUntrusted means a signature was well formed but made by an unknown key.
var ErrUntrusted = errors.New("signed by a key you do not trust")

// KeyID returns the short identifier of a public key.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)

	return hex.EncodeToString(sum[:8])
}

// Generate makes a key pair. The strings are the portable text forms: the
// public form goes in trusted.keys files, the private form stays secret.
func Generate(name string) (public, private string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}

	public = fmt.Sprintf("%s %s %s", keyPrefix, base64.StdEncoding.EncodeToString(pub), name)
	private = base64.StdEncoding.EncodeToString(priv.Seed())

	return strings.TrimSpace(public), private, nil
}

// ParseKey reads one public key line: "molt-ed25519 BASE64 [name]".
func ParseKey(line string) (Key, error) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != keyPrefix {
		return Key{}, fmt.Errorf("not a Molt public key: want %q BASE64 [name]", keyPrefix)
	}

	raw, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return Key{}, errors.New("public key is not valid base64 of 32 bytes")
	}

	pub := ed25519.PublicKey(raw)

	return Key{ID: KeyID(pub), Name: strings.Join(f[2:], " "), Pub: pub}, nil
}

// ParseKeys reads a keys file: one key per line, "#" starts a comment.
func ParseKeys(data []byte) ([]Key, error) {
	var keys []Key

	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		k, err := ParseKey(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}

		keys = append(keys, k)
	}

	return keys, sc.Err()
}

// Official returns the keys that ship inside Molt. It is empty until the
// project publishes its first signing key.
func Official() []Key {
	keys, err := ParseKeys([]byte(officialKeys))
	if err != nil {
		panic("trust: official.keys: " + err.Error())
	}

	return keys
}

func privateKey(private string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(private))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("private key is not a valid base64 seed")
	}

	return ed25519.NewKeyFromSeed(seed), nil
}

// Sign returns the signature file contents for data.
func Sign(private string, data []byte) (string, error) {
	priv, err := privateKey(private)
	if err != nil {
		return "", err
	}

	id := KeyID(priv.Public().(ed25519.PublicKey))
	sig := ed25519.Sign(priv, data)

	return fmt.Sprintf("%s %s %s\n", sigPrefix, id, base64.StdEncoding.EncodeToString(sig)), nil
}

// Verify checks a signature file against data and returns the key that made
// it. It returns ErrUntrusted when the key is not in keys.
func Verify(keys []Key, data []byte, sigFile string) (Key, error) {
	f := strings.Fields(sigFile)
	if len(f) != 3 || f[0] != sigPrefix {
		return Key{}, errors.New("malformed signature file")
	}

	sig, err := base64.StdEncoding.DecodeString(f[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Key{}, errors.New("malformed signature")
	}

	for _, k := range keys {
		if k.ID != f[1] {
			continue
		}

		if !ed25519.Verify(k.Pub, data, sig) {
			return Key{}, errors.New("signature does not match the content")
		}

		return k, nil
	}

	return Key{}, fmt.Errorf("%w (key %s)", ErrUntrusted, f[1])
}
