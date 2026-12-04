/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/pkg/manifest"
)

const defaultBundle = "molt-bundle"

// resolveBundle accepts a bundle directory or a path to its molt.toml.
func resolveBundle(p string) (dir, manifestPath string) {
	if strings.EqualFold(filepath.Ext(p), ".toml") {
		return filepath.Dir(p), p
	}

	return p, filepath.Join(p, manifest.FileName)
}

func splitList(s string) []string {
	var out []string

	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}

type scanData struct {
	Bundle   string             `json:"bundle"`
	Path     string             `json:"manifest_path"`
	Items    int                `json:"items"`
	ByKind   map[string]int     `json:"by_kind"`
	ByPlugin map[string]int     `json:"by_plugin"`
	Manifest *manifest.Manifest `json:"manifest"`
}

func scanCommand() command {
	return command{
		name:    "scan",
		summary: "Scan this machine and write a bundle: molt.toml plus captured config files.",
		usage:   "scan [-out DIR] [-only PLUGINS] [-root DIR]...",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			out := fs.String("out", defaultBundle, "bundle directory to write")
			only := fs.String("only", "", "comma separated plugins to run (default: all)")

			var roots stringList
			fs.Var(&roots, "root", "folder to search for repositories (repeatable; default: home)")
			depth := fs.Int("depth", 5, "how many folders deep to search for repositories")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("scan takes no arguments; use -out to choose the bundle")
				}

				dir, path := resolveBundle(*out)
				if fsutil.Exists(path) {
					// Rescanning an existing bundle: drop files captured last time.
					if err := os.RemoveAll(filepath.Join(dir, manifest.FilesDir)); err != nil {
						return err
					}
				}

				eng, err := a.engine(ctx, dir)
				if err != nil {
					return err
				}

				eng.Env.RepoRoots, eng.Env.RepoDepth = roots, *depth

				eng.Observe = a.progress
				if !a.g.json {
					fmt.Fprintln(a.stderr, a.style.Bold("Scanning this machine"))
				}

				res, err := eng.Scan(ctx, engine.ScanOptions{Only: splitList(*only)})
				if err != nil {
					return err
				}

				if err := res.Manifest.Save(path); err != nil {
					return err
				}

				d := scanData{Bundle: dir, Path: path, Items: len(res.Manifest.Items), ByKind: map[string]int{}, ByPlugin: map[string]int{}, Manifest: res.Manifest}
				for _, it := range res.Manifest.Items {
					d.ByKind[string(it.Kind)]++
					d.ByPlugin[it.Plugin]++
				}

				if a.g.json {
					a.emitJSON("molt.scan.v1", d, res.Warnings)

					return nil
				}

				for _, w := range res.Warnings {
					fmt.Fprintf(a.stderr, "%s %s\n", a.style.Yellow("warning:"), w)
				}

				fmt.Fprintf(a.stdout, "\n%s %s: %d items from %d plugins\n", a.style.Green("Wrote"), path, d.Items, len(d.ByPlugin))

				var parts []string
				for _, k := range sortedKeys(d.ByKind) {
					parts = append(parts, fmt.Sprintf("%s %d", k, d.ByKind[k]))
				}

				fmt.Fprintf(a.stdout, "  %s\n\n", strings.Join(parts, ", "))
				fmt.Fprintln(a.stdout, "Next:")
				fmt.Fprintf(a.stdout, "  1. Run %s to see what to fix before you move.\n", a.style.Cyan("molt doctor -bundle "+dir))
				fmt.Fprintf(a.stdout, "  2. Review %s and set include = false on anything to leave behind.\n", path)
				fmt.Fprintf(a.stdout, "  3. Copy the %s folder to the new machine and run %s there.\n", dir, a.style.Cyan("molt plan"))

				return nil
			}
		},
	}
}
