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
	"io"
	"strings"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/gui"
	"github.com/leoemaxie/molt/internal/version"
)

// GUIConfig returns the settings the desktop interface needs: an engine
// builder that loads the same plugins as the command line. The native window
// in gui/native uses it, so both interfaces see the same machine.
func GUIConfig(defaultBundle string) gui.Config {
	a := &app{stdout: io.Discard, stderr: io.Discard, stdin: strings.NewReader("")}
	a.setup()

	return gui.Config{
		DefaultBundle: defaultBundle,
		Version:       version.String(),
		Factory: func(ctx context.Context, dir string) (*engine.Engine, error) {
			return a.engine(ctx, dir)
		},
	}
}

func guiCommand() command {
	return command{
		name:    "gui",
		summary: "Open Molt in your browser, for people who prefer not to use a terminal.\nIt runs only on this computer and uses the same engine as the other commands.",
		usage:   "gui [-port N] [-bundle DIR] [-no-open]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			port := fs.Int("port", 0, "port to listen on (default: any free port)")
			bundle := fs.String("bundle", defaultBundle, "default bundle folder")
			noOpen := fs.Bool("no-open", false, "print the address instead of opening a browser")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("gui takes no arguments")
				}

				cfg := gui.Config{
					DefaultBundle: *bundle,
					Version:       version.String(),
					Factory: func(ctx context.Context, dir string) (*engine.Engine, error) {
						return a.engine(ctx, dir)
					},
				}

				return gui.Serve(ctx, cfg, *port, func(addr string) {
					fmt.Fprintf(a.stdout, "Molt is running at:\n  %s\nPress Ctrl+C to stop.\n", addr)

					if !*noOpen {
						if err := gui.OpenBrowser(addr); err != nil {
							fmt.Fprintf(a.stderr, "%s could not open a browser (%v); open the address above.\n", a.style.Yellow("note:"), err)
						}
					}
				})
			}
		},
	}
}
