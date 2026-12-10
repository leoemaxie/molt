/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	iofs "io/fs"
	"os"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

func doctorCommand() command {
	return command{
		name:    "doctor",
		summary: "Report problems to fix before or during a move. Without -bundle, scans this machine first (nothing is written).",
		usage:   "doctor [-bundle DIR] [-fail-on error|warning|info|never]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", "", "review an existing bundle instead of scanning")
			failOn := fs.String("fail-on", "error", "exit with code 3 when a finding is at least this severe")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("doctor takes no arguments")
				}

				threshold := pluginapi.Severity(*failOn)
				if threshold.Rank() == 0 && *failOn != "never" {
					return usagef("-fail-on must be error, warning, info or never")
				}

				var (
					m        *manifest.Manifest
					dir      string
					live     = true
					warnings []string
				)

				if *bundle != "" {
					var path string

					dir, path = resolveBundle(*bundle)

					var err error
					if m, err = manifest.Load(path); err != nil {
						if errors.Is(err, iofs.ErrNotExist) {
							return noBundle(path)
						}

						return err
					}

					host, _ := os.Hostname()
					live = m.Machine.Hostname == host
				}

				eng, err := a.engine(ctx, dir)
				if err != nil {
					return err
				}

				if m == nil {
					if !a.g.json {
						fmt.Fprintln(a.stderr, a.style.Bold("Scanning this machine"))
						eng.Observe = a.progress
					}

					res, err := eng.Scan(ctx, engine.ScanOptions{})
					if err != nil {
						return err
					}

					m, warnings = res.Manifest, res.Warnings
				}

				report := eng.Doctor(ctx, m, live)

				report.Warnings = append(warnings, report.Warnings...)
				if a.g.json {
					a.emitJSON("molt.doctor.v1", report, nil)
				} else {
					a.printReport(report.Findings, report.Counts, report.Warnings, live)
				}

				if *failOn != "never" && report.Max().Rank() >= threshold.Rank() && len(report.Findings) > 0 {
					return exitError{ExitFindings}
				}

				return nil
			}
		},
	}
}

func (a *app) printReport(findings []pluginapi.Finding, counts map[string]int, warnings []string, live bool) {
	s := a.style
	for _, w := range warnings {
		fmt.Fprintf(a.stderr, "%s %s\n", s.Yellow("warning:"), w)
	}

	fmt.Fprintln(a.stdout)

	if len(findings) == 0 {
		fmt.Fprintln(a.stdout, s.Green("No problems found."))

		return
	}

	fmt.Fprintf(a.stdout, "%s %d errors, %d warnings, %d info\n\n", s.Bold("Doctor:"), counts["error"], counts["warning"], counts["info"])

	for _, f := range findings {
		label := fmt.Sprintf("%-7s", f.Severity)
		switch f.Severity {
		case pluginapi.SeverityError:
			label = s.Red(label)
		case pluginapi.SeverityWarning:
			label = s.Yellow(label)
		default:
			label = s.Dim(label)
		}

		fmt.Fprintf(a.stdout, "%s %s\n", label, f.Title)

		if f.Detail != "" {
			fmt.Fprintf(a.stdout, "        %s\n", s.Dim(f.Detail))
		}

		if f.Fix != "" {
			fmt.Fprintf(a.stdout, "        %s %s\n", s.Cyan("Fix:"), f.Fix)
		}
	}

	if !live {
		fmt.Fprintln(a.stdout, s.Dim("\nThis bundle was scanned on another machine, so live checks (PATH, unpushed work) were skipped."))
	}
}
