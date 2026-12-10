/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package secrets finds credentials in text so Molt never copies them into a
// bundle. Matches are reported masked; the secret itself is never returned.
package secrets

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Match is one suspected secret.
type Match struct {
	Rule   string `json:"rule"`
	Line   int    `json:"line"`
	Masked string `json:"masked"`
}

func (m Match) String() string { return fmt.Sprintf("line %d: %s (%s)", m.Line, m.Rule, m.Masked) }

type rule struct {
	name    string
	re      *regexp.Regexp
	group   int     // capture group holding the secret; 0 means the whole match
	entropy float64 // minimum Shannon entropy of the secret, 0 to skip
}

var rules = []rule{
	{name: "private key", re: regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )*PRIVATE KEY-----`)},
	{name: "AWS access key ID", re: regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{name: "GitHub token", re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})\b`)},
	{name: "GitLab token", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}\b`)},
	{name: "Slack token", re: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}\b`)},
	{name: "Stripe live key", re: regexp.MustCompile(`\b[rs]k_live_[A-Za-z0-9]{20,}\b`)},
	{name: "Google API key", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	{name: "API key with sk- prefix", re: regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{32,}\b`)},
	{name: "npm token", re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{
		name:    "credential assignment",
		re:      regexp.MustCompile(`(?i)\b(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|auth)[A-Za-z0-9_]*\s*[:=]\s*["']?([^\s"'#]{8,})`),
		group:   1,
		entropy: 3.0,
	},
}

// Scan returns every suspected secret in data. Lines longer than 64 KiB are
// skipped, since generated files rarely hold hand written credentials.
func Scan(data []byte) []Match {
	var out []Match

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024)

	line := 0
	for sc.Scan() {
		line++

		text := sc.Text()
		for _, r := range rules {
			for _, m := range r.re.FindAllStringSubmatch(text, -1) {
				secret := m[r.group]
				if r.entropy > 0 && (Entropy(secret) < r.entropy || looksLikePlaceholder(secret)) {
					continue
				}

				out = append(out, Match{Rule: r.name, Line: line, Masked: Mask(secret)})
			}
		}
	}

	return out
}

// Redact hides what Scan would report in one line of text, for output that
// leaves the machine such as an event stream. It is best effort: a secret the
// rules do not recognize passes through.
func Redact(s string) string {
	for _, r := range rules {
		s = r.re.ReplaceAllStringFunc(s, func(m string) string {
			sub := r.re.FindStringSubmatch(m)
			if sub == nil {
				return m
			}

			secret := sub[r.group]
			if secret == "" || r.entropy > 0 && (Entropy(secret) < r.entropy || looksLikePlaceholder(secret)) {
				return m
			}

			return strings.Replace(m, secret, "[redacted]", 1)
		})
	}

	return s
}

// LooksSecret reports whether a single value (an environment variable, for
// example) looks like a credential.
func LooksSecret(name, value string) bool {
	upper := strings.ToUpper(name)
	for _, word := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "API_KEY", "APIKEY", "ACCESS_KEY", "PRIVATE_KEY", "CREDENTIAL", "AUTH"} {
		if strings.Contains(upper, word) && value != "" {
			return true
		}
	}

	return len(Scan([]byte(value))) > 0
}

// Mask keeps the first four characters and the length.
func Mask(s string) string {
	if len(s) <= 4 {
		return "****"
	}

	return fmt.Sprintf("%s... (%d chars)", s[:4], len(s))
}

// Entropy returns the Shannon entropy of s in bits per character.
func Entropy(s string) float64 {
	if s == "" {
		return 0
	}

	counts := make(map[rune]int)
	for _, r := range s {
		counts[r]++
	}

	n := float64(len([]rune(s)))

	var h float64

	for _, c := range counts {
		p := float64(c) / n
		h -= p * math.Log2(p)
	}

	return h
}

func looksLikePlaceholder(s string) bool {
	lower := strings.ToLower(s)
	for _, p := range []string{"example", "changeme", "placeholder", "your_", "xxxx", "<", "${", "$(", "%"} {
		if strings.Contains(lower, p) {
			return true
		}
	}

	return false
}
