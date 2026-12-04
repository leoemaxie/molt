/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package platform

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/leoemaxie/molt/internal/fsutil"
)

// envFile is the model of the POSIX env file. Molt regenerates the file
// from it on every change; lines it does not recognize are kept at the end
// so a hand edit is never lost.
type envFile struct {
	vars  []EnvVar
	paths []string // in the order they were added; each ends up before the old PATH
	other []string
}

const envFileHeader = `# Managed by Molt: environment variables and PATH entries carried from your
# old computer. Your shell profiles source this file. Lines Molt does not
# recognize are kept below the ones it writes.
`

var (
	singleQuoted = regexp.MustCompile(`^export ([A-Za-z_][A-Za-z0-9_]*)='(.*)'$`)
	doubleQuoted = regexp.MustCompile(`^export ([A-Za-z_][A-Za-z0-9_]*)="(.*)"$`)
	pathLine     = regexp.MustCompile(`^case ":\$PATH:" in \*":(.+)":\*\) ;; \*\) PATH="(.+):\$PATH" ;; esac$`)
)

func readEnvFile(path string) (*envFile, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &envFile{}, nil
	}

	if err != nil {
		return nil, err
	}

	f := &envFile{}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")

		if m := singleQuoted.FindStringSubmatch(line); m != nil {
			f.vars = append(f.vars, EnvVar{Name: m[1], Value: strings.ReplaceAll(m[2], `'\''`, `'`)})

			continue
		}

		if m := doubleQuoted.FindStringSubmatch(line); m != nil {
			f.vars = append(f.vars, EnvVar{Name: m[1], Value: unescapeDouble(m[2]), Expand: true})

			continue
		}

		if m := pathLine.FindStringSubmatch(line); m != nil && m[1] == m[2] {
			f.paths = append(f.paths, unescapeDouble(m[1]))

			continue
		}

		if line == "" || strings.HasPrefix(line, "#") || line == "export PATH" {
			continue
		}

		f.other = append(f.other, line)
	}

	return f, sc.Err()
}

func (f *envFile) set(v EnvVar) {
	for i := range f.vars {
		if f.vars[i].Name == v.Name {
			f.vars[i] = v

			return
		}
	}

	f.vars = append(f.vars, v)
}

// addPath records dir and reports whether it was new.
func (f *envFile) addPath(dir string) bool {
	if slices.Contains(f.paths, dir) {
		return false
	}

	f.paths = append(f.paths, dir)

	return true
}

func (f *envFile) write(path string) error {
	var b strings.Builder

	b.WriteString(envFileHeader)

	for _, v := range f.vars {
		if v.Expand {
			fmt.Fprintf(&b, "export %s=\"%s\"\n", v.Name, escapeDouble(v.Value))
		} else {
			fmt.Fprintf(&b, "export %s='%s'\n", v.Name, strings.ReplaceAll(v.Value, `'`, `'\''`))
		}
	}

	for _, d := range f.paths {
		e := escapeDouble(d)
		fmt.Fprintf(&b, "case \":$PATH:\" in *\":%s\":*) ;; *) PATH=\"%s:$PATH\" ;; esac\n", e, e)
	}

	if len(f.paths) > 0 {
		b.WriteString("export PATH\n")
	}

	for _, l := range f.other {
		b.WriteString(l + "\n")
	}

	return fsutil.WriteFileAtomic(path, []byte(b.String()), 0o644)
}

// escapeDouble keeps $VAR expansion but escapes what would end or alter a
// double-quoted shell string.
func escapeDouble(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`").Replace(s)
}

func unescapeDouble(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`, "\\`", "`").Replace(s)
}
