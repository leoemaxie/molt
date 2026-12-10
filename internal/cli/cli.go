/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package cli is Molt's command line frontend. It parses flags, calls the
// engine and prints either readable text or one JSON document per command.
// It uses only the standard library flag package.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/platform"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/internal/plugin/loader"
	"github.com/leoemaxie/molt/internal/runner"
	"github.com/leoemaxie/molt/internal/term"
)

// Exit codes. They are part of Molt's public contract for scripts and
// other programs that drive the CLI.
const (
	ExitOK       = 0 // success
	ExitError    = 1 // something failed
	ExitUsage    = 2 // invalid command line, or apply refused to run without approval
	ExitFindings = 3 // doctor found problems at or above --fail-on
	ExitPartial  = 4 // apply finished with failed actions; run it again to resume
)

// usageError marks errors caused by the command line.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

// codedError is a failure with its own machine readable code in the
// molt.error.v1 body, for callers that act on the reason.
//
// reason is a finer stable slug, next the command to run to continue, and
// exit overrides the exit code (zero means ExitError).
type codedError struct {
	code, reason, next, msg string
	exit                    int
}

func (e codedError) Error() string { return e.msg }

// exitError carries a non-zero exit code that is not a failure message.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

// globals are flags every command accepts.
type globals struct {
	json      bool
	stream    bool
	verbose   bool
	noColor   bool
	pluginDir stringList
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)

	return nil
}

func (g *globals) register(fs *flag.FlagSet) {
	fs.BoolVar(&g.json, "json", false, "print one JSON document to stdout (for scripts and agents)")
	fs.BoolVar(&g.stream, "json-stream", false, "print progress as one JSON event per line, then the result (implies -json)")
	fs.BoolVar(&g.verbose, "verbose", false, "show commands and debug logs")
	fs.BoolVar(&g.noColor, "no-color", false, "disable color")
	fs.Var(&g.pluginDir, "plugin-dir", "extra plugin directory (repeatable)")
}

// app is the state shared by commands during one invocation.
type app struct {
	g      globals
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	style  term.Style
	log    *slog.Logger
	tty    bool // stdin and stdout are terminals

	stream *streamWriter // non-nil with --json-stream
	sym    term.Glyphs   // symbols for the terminal views

	manual *manualTracker // the bundle's manual steps, once a command has loaded it
}

type command struct {
	name    string
	summary string
	usage   string
	flags   func(fs *flag.FlagSet) func(ctx context.Context, a *app, args []string) error
}

func commands() []command {
	return []command{
		scanCommand(), doctorCommand(), planCommand(), applyCommand(), verifyCommand(), doneCommand(),
		guiCommand(), serveCommand(), pullCommand(), pluginsCommand(), registryCommand(), schemaCommand(), versionCommand(),
	}
}

// Main runs the CLI and returns the process exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	return MainContext(ctx, args, stdin, stdout, stderr)
}

// MainContext is Main with a context the caller can cancel, which stops
// long running commands such as serve and gui.
func MainContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// A bare "molt" in a terminal says where you are and what to do next.
	// Anywhere else it prints the help, as scripts expect.
	if len(args) == 0 {
		a := &app{stdin: stdin, stdout: stdout, stderr: stderr}
		if a.setup(); a.tty {
			a.showHome()

			return ExitOK
		}
	}

	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		if len(args) > 1 {
			return MainContext(ctx, []string{args[1], "-h"}, stdin, stdout, stderr)
		}

		printHelp(stdout)

		return ExitOK
	}

	if args[0] == "--version" || args[0] == "-v" {
		args = []string{"version"}
	}

	var cmd *command

	for _, c := range commands() {
		if c.name == args[0] {
			cmd = &c

			break
		}
	}

	a := &app{stdin: stdin, stdout: stdout, stderr: stderr}
	if cmd == nil {
		return a.fail(usagef("unknown command %q; run \"molt help\"", args[0]))
	}

	fs := flag.NewFlagSet("molt "+cmd.name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	a.g.register(fs)
	run := cmd.flags(fs)

	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: molt %s\n\n%s\n\nFlags:\n", cmd.usage, cmd.summary)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}

		return ExitUsage
	}

	a.setup()

	err := run(ctx, a, fs.Args())
	if err == nil {
		return ExitOK
	}

	return a.fail(err)
}

func (a *app) setup() {
	if a.g.stream {
		a.g.json = true
		a.stream = &streamWriter{w: a.stdout, now: time.Now}
	}

	a.sym = term.GlyphsFor(term.Unicode())

	outFile, _ := a.stdout.(*os.File)
	inFile, _ := a.stdin.(*os.File)
	a.tty = outFile != nil && inFile != nil && term.IsTerminal(outFile) && term.IsTerminal(inFile)
	a.style = term.Style{On: !a.g.noColor && !a.g.json && outFile != nil && term.ColorEnabled(outFile)}

	level := slog.LevelWarn
	if a.g.verbose {
		level = slog.LevelDebug
	}

	a.log = slog.New(slog.NewTextHandler(a.stderr, &slog.HandlerOptions{Level: level}))
}

// fail reports err in the chosen output format and returns its exit code.
func (a *app) fail(err error) int {
	var ee exitError
	if errors.As(err, &ee) {
		return ee.code
	}

	code, kind := ExitError, "error"

	var ue usageError
	if errors.As(err, &ue) {
		code, kind = ExitUsage, "usage"
	}

	if errors.Is(err, context.Canceled) {
		kind = "canceled"
	}

	var reason, next string

	var ce codedError
	if errors.As(err, &ce) {
		kind, reason, next = ce.code, ce.reason, ce.next
		if ce.exit != 0 {
			code = ce.exit
		}
	}

	if a.g.json {
		a.write(envelope{Schema: "molt.error.v1", OK: false, Error: &errorBody{Code: kind, Reason: reason, Message: err.Error(), Next: next}})
	} else {
		fmt.Fprintf(a.stderr, "%s %v\n", a.style.Red("error:"), err)

		if next != "" {
			fmt.Fprintf(a.stderr, "%s %s\n", a.style.Dim("Next:"), a.style.Cyan(next))
		}
	}

	return code
}

// engine builds an engine with plugins loaded from the bundled set, the
// user plugin directories and --plugin-dir.
func (a *app) engine(ctx context.Context, bundleDir string) (*engine.Engine, error) {
	pf := platform.Current()
	dirs := append(pf.PluginDirs(), a.g.pluginDir...)

	reg, warns := loader.Load(ctx, loader.Options{Managed: a.store(pf), Dirs: dirs, Log: a.log})
	for _, w := range warns {
		a.log.Warn("plugin not loaded", "err", w)
	}

	env := &plugin.Env{
		Platform:  pf,
		Runner:    runner.Exec{Timeout: 10 * time.Minute},
		Log:       a.log,
		BundleDir: bundleDir,
	}
	eng := &engine.Engine{Registry: reg, Env: env}

	return eng, nil
}

func (a *app) progress(ev engine.Event) {
	if a.stream != nil {
		a.pluginEvents(ev)

		return
	}

	if a.g.json || !a.g.verbose && ev.Kind == engine.PluginSkipped {
		return
	}

	switch ev.Kind {
	case engine.PluginFinished:
		fmt.Fprintf(a.stderr, "  %-10s %5d items  %s\n", ev.Plugin, ev.Items, a.style.Dim(ev.Elapsed.Round(time.Millisecond).String()))
	case engine.PluginFailed:
		fmt.Fprintf(a.stderr, "  %-10s %s %s\n", ev.Plugin, a.style.Yellow("failed:"), ev.Error)
	case engine.PluginSkipped:
		fmt.Fprintf(a.stderr, "  %-10s %s\n", ev.Plugin, a.style.Dim("not found on this machine"))
	}
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `Molt moves your developer environment to a new machine, and leaves the mistakes behind.

Usage:
  molt <command> [flags]

On the old machine:
  scan      Scan this machine and write a bundle (molt-bundle/molt.toml)
  doctor    Report problems: outdated runtimes, broken PATH, unpushed work

On the new machine:
  plan      Show what apply would do; changes nothing
  apply     Carry out the plan, with approval, journal and resume
  verify    Check the steps only you can do, and show what is left
  done      Say you did one of those steps

For people who prefer not to use a terminal:
  gui       Open Molt in your browser (runs only on this computer)

Other:
  plugins   List, search, install, update, verify and test plugins
  registry  Publish a plugin registry: build the index, make keys, sign
  schema    Print the JSON Schema of the manifest
  version   Print the version

Every command accepts --json for scripts and agents, and --json-stream for
progress as it happens, one JSON event per line. See AGENTS.md.
Run "molt <command> -h" for a command's flags.
`)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}

// parseInterleaved parses flags that may appear before, between or after
// positional arguments, so "molt plugins install ruby --yes" works.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string

	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}

		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}

		pos = append(pos, args[0])
		args = args[1:]
	}
}
