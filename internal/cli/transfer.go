/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/peer"
	"github.com/leoemaxie/molt/internal/version"
	"github.com/leoemaxie/molt/pkg/manifest"
)

// serveData is the JSON result of molt serve when it starts.
type serveData struct {
	Addresses []string     `json:"addresses"`
	Port      int          `json:"port"`
	Code      string       `json:"code"`
	Shares    []serveShare `json:"shares"`
}

type serveShare struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

func serveCommand() command {
	return command{
		name: "serve",
		summary: "Share the caches and folders recorded in a bundle with your new computer, over the local network.\n" +
			"The new computer connects with \"molt pull\" and the pairing code printed here.",
		usage: "serve [-bundle DIR] [-port N] [-shares a,b] [-no-bundle]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			bundle := fs.String("bundle", defaultBundle, "bundle folder whose shares to offer")
			port := fs.Int("port", 0, "port to listen on (default: any free port)")
			listen := fs.String("listen", "", "address to listen on, such as one network's IP (default: every network; 127.0.0.1 shares with this computer only and turns discovery off)")
			only := fs.String("shares", "", "comma separated share names to offer (default: all)")
			noBundle := fs.Bool("no-bundle", false, "do not offer the bundle itself, only the cache folders")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) > 0 {
					return usagef("serve takes no arguments")
				}

				_, path := resolveBundle(*bundle)

				m, err := manifest.Load(path)
				if err != nil {
					return fmt.Errorf("read bundle: %w (run \"molt scan\" first)", err)
				}

				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}

				shares := peer.SharesFromManifest(m, home, splitList(*only))
				bundleDir, _ := resolveBundle(*bundle)

				if len(shares) == 0 && *noBundle {
					return errors.New("nothing to offer: the bundle has no folders, or -shares matched none")
				}

				host, _ := os.Hostname()

				discovery := peer.DiscoveryPort
				if ip := net.ParseIP(*listen); ip != nil && ip.IsLoopback() {
					discovery = 0 // nobody else could connect anyway
				}

				srv, err := peer.NewServer(peer.ServerOptions{Name: host, Version: version.String(), Shares: shares, Bundle: offerBundle(bundleDir, *noBundle), DiscoveryPort: discovery, Log: a.log})
				if err != nil {
					return err
				}

				ln, err := net.Listen("tcp", net.JoinHostPort(*listen, fmt.Sprint(*port)))
				if err != nil {
					return err
				}
				defer ln.Close()

				p := ln.Addr().(*net.TCPAddr).Port

				d := serveData{Port: p, Code: srv.Code()}
				if *listen != "" {
					d.Addresses = []string{net.JoinHostPort(*listen, fmt.Sprint(p))}
				} else {
					for _, ip := range peer.LANAddresses() {
						d.Addresses = append(d.Addresses, net.JoinHostPort(ip, fmt.Sprint(p)))
					}
				}

				for _, s := range m.Shares {
					if slices.ContainsFunc(shares, func(x peer.Share) bool { return x.Name == s.Name }) {
						d.Shares = append(d.Shares, serveShare{Name: s.Name, Path: s.Path, Files: s.Files, Bytes: s.Bytes})
					}
				}

				if a.g.json {
					a.emitJSON("molt.serve.v1", d, nil)
				} else {
					fmt.Fprintf(a.stdout, "%s\n", a.style.Bold("Sharing the bundle and "+fmt.Sprint(len(shares))+" folders on this network"))

					for _, s := range d.Shares {
						fmt.Fprintf(a.stdout, "  %-18s %s  (%d files, %s)\n", s.Name, s.Path, s.Files, humanBytes(s.Bytes))
					}

					fmt.Fprintf(a.stdout, "\nOn the new computer, run:\n")

					if len(d.Addresses) == 0 {
						d.Addresses = []string{fmt.Sprintf("THIS-COMPUTER:%d", p)}
					}

					fmt.Fprintf(a.stdout, "  molt pull %s\n\nIf it cannot find this computer, give the address too:\n  molt pull %s %s\n\nPairing code: %s\nIf Windows asks about the firewall, choose Private networks and Allow.\nPress Ctrl+C when it is done.\n", d.Code, d.Addresses[0], d.Code, a.style.Bold(d.Code))
				}

				return srv.Serve(ctx, ln)
			}
		},
	}
}

func offerBundle(dir string, no bool) string {
	if no {
		return ""
	}

	return dir
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}

	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}

	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

type pullData struct {
	Found   []peer.Found      `json:"found,omitempty"`
	From    string            `json:"from"`
	Shares  []peer.ShareInfo  `json:"shares,omitempty"`
	Results []pullShareResult `json:"results,omitempty"`
}

type pullShareResult struct {
	peer.PullResult
	Dest string `json:"dest"`
}

func pullCommand() command {
	return command{
		name: "pull",
		summary: "Fetch shared caches and folders from your old computer over the local network.\n" +
			"Files already here and identical are skipped, and an interrupted pull resumes.",
		usage: "pull [-find] [-list] [-dry-run] [-shares a,b] [-bundle DIR] [-no-bundle] [-to DIR] [ADDRESS] [PAIRING-CODE]",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			list := fs.Bool("list", false, "only show what the old computer offers")
			dry := fs.Bool("dry-run", false, "show what would be fetched without writing")
			only := fs.String("shares", "", "comma separated share names to fetch (default: all)")
			to := fs.String("to", "", "put each share in DIR/NAME instead of its usual place in your home folder")
			bundle := fs.String("bundle", defaultBundle, "where to put the bundle")
			noBundle := fs.Bool("no-bundle", false, "do not fetch the bundle, only the cache folders")
			find := fs.Bool("find", false, "only look for computers that are sharing on this network")

			return func(ctx context.Context, a *app, args []string) error {
				if *find {
					found, err := peer.Discover(ctx, peer.DiscoverOptions{})
					if err != nil && len(found) == 0 {
						return err
					}

					if a.g.json {
						a.emitJSON("molt.pull.v1", pullData{Found: found}, nil)

						return nil
					}

					if len(found) == 0 {
						return errors.New(noneFound)
					}

					for _, f := range found {
						fmt.Fprintf(a.stdout, "%-24s %s\n", f.Name, f.Addr)
					}

					return nil
				}

				addr, code, err := a.resolvePeer(ctx, args)
				if err != nil {
					return err
				}

				c, err := peer.Dial(addr, code)
				if err != nil {
					return err
				}
				defer c.Close()

				info, err := c.Info(ctx)
				if err != nil {
					return errors.New(peer.Explain(err))
				}

				out := pullData{From: info.Name, Shares: info.Shares}
				want := splitList(*only)

				if *list {
					if a.g.json {
						a.emitJSON("molt.pull.v1", out, nil)

						return nil
					}

					fmt.Fprintf(a.stdout, "%s offers:\n", info.Name)

					for _, s := range info.Shares {
						where := s.Path
						if s.Name == peer.BundleShare {
							where = "(the bundle)"
						}

						fmt.Fprintf(a.stdout, "  %-18s %s  (%d files, %s)\n", s.Name, where, s.Files, humanBytes(s.Bytes))
					}

					return nil
				}

				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}

				// Across operating systems, caches go where this machine's
				// plugins keep them.
				var localShares map[string]string

				if info.OS != "" && info.OS != runtime.GOOS {
					if eng, err := a.engine(ctx, ""); err == nil {
						localShares = eng.LocalShares(ctx)
					}
				}

				out.Shares = nil

				var failed bool

				for _, s := range info.Shares {
					if s.Name == peer.BundleShare {
						if *noBundle {
							continue
						}
					} else if len(want) > 0 && !slices.Contains(want, s.Name) {
						continue
					}

					dest := filepath.Join(*to, s.Name)
					if s.Name == peer.BundleShare && *to == "" {
						dest = *bundle
					} else if *to == "" {
						if dest, err = peer.ResolveShareDest(home, s, info.OS, runtime.GOOS, localShares); err != nil {
							fmt.Fprintf(a.stderr, "%s skipping %s: %v\n", a.style.Yellow("note:"), s.Name, err)

							failed = true

							continue
						}
					}

					if !a.g.json {
						fmt.Fprintf(a.stderr, "%s %s -> %s\n", a.style.Bold("Fetching"), s.Name, dest)
					}

					var last time.Time

					res, err := peer.Pull(ctx, c, peer.PullOptions{Share: s.Name, Dest: dest, DryRun: *dry,
						Progress: func(p peer.Progress) {
							if a.g.json || !a.tty || time.Since(last) < 200*time.Millisecond {
								return
							}

							last = time.Now()

							fmt.Fprintf(a.stderr, "\r  %d/%d files, %s of %s   ", p.FilesDone, p.Files, humanBytes(p.BytesDone), humanBytes(p.Bytes))
						}})

					if a.tty && !a.g.json {
						fmt.Fprint(a.stderr, "\r\033[K")
					}

					if err != nil {
						return err
					}

					out.Results = append(out.Results, pullShareResult{PullResult: res, Dest: dest})
					if len(res.Failures) > 0 {
						failed = true
					}

					if !a.g.json {
						verb := "fetched"
						if *dry {
							verb = "would fetch"
						}

						fmt.Fprintf(a.stdout, "  %s: %s %d files (%s), %d already here, %d failed\n",
							s.Name, verb, res.Fetched, humanBytes(res.Bytes), res.Skipped, len(res.Failures))

						for _, f := range res.Failures {
							fmt.Fprintf(a.stderr, "    %s: %s\n", f.Path, f.Err)
						}
					}
				}

				if len(out.Results) == 0 && !failed {
					return errors.New("nothing to fetch: the old computer offers no matching shares")
				}

				if a.g.json {
					a.emitJSON("molt.pull.v1", out, nil)
				} else if !failed && !*dry && slices.ContainsFunc(out.Results, func(r pullShareResult) bool { return r.Share == peer.BundleShare }) {
					fmt.Fprintf(a.stdout, "\nNext: run %s to see the plan, then %s.\n", a.style.Cyan("molt plan -bundle "+*bundle), a.style.Cyan("molt apply"))
				}

				if failed {
					return exitError{code: ExitPartial}
				}

				return nil
			}
		},
	}
}

const noneFound = "no computer found sharing on this network. On the old computer run \"molt serve\" or choose Share over Wi-Fi, check that both are on the same Wi-Fi or cable network, and allow Molt through the firewall if Windows asks. You can also give the address that serve prints"

// resolvePeer works out the address and code. A code alone means "find the
// computer yourself"; an address (it has a colon, a code never does) is used
// as given. With nothing, it asks for the code.
func (a *app) resolvePeer(ctx context.Context, args []string) (addr, code string, err error) {
	if len(args) > 0 && strings.Contains(args[0], ":") {
		addr, args = args[0], args[1:]
	}

	code = strings.Join(args, "")
	if code == "" {
		if !a.tty || a.g.json {
			return "", "", usagef("pull needs the pairing code printed by \"molt serve\"")
		}
	}

	rd := bufio.NewReader(a.stdin)
	if addr == "" {
		fmt.Fprintln(a.stderr, "Looking for a computer that is sharing...")

		found, derr := peer.Discover(ctx, peer.DiscoverOptions{})
		if derr != nil && len(found) == 0 {
			return "", "", derr
		}

		switch {
		case len(found) == 0:
			return "", "", errors.New(noneFound)
		case len(found) == 1:
			addr = found[0].Addr
			fmt.Fprintf(a.stderr, "Found %s.\n", found[0].Name)
		case !a.tty || a.g.json:
			var b strings.Builder
			for _, f := range found {
				fmt.Fprintf(&b, "\n  %s  %s", f.Name, f.Addr)
			}

			return "", "", usagef("more than one computer is sharing; give the address:%s", b.String())
		default:
			for i, f := range found {
				fmt.Fprintf(a.stderr, "  %d. %s (%s)\n", i+1, f.Name, f.Addr)
			}

			fmt.Fprint(a.stderr, "Which one? ")

			line, _ := rd.ReadString('\n')

			n, perr := strconv.Atoi(strings.TrimSpace(line))
			if perr != nil || n < 1 || n > len(found) {
				return "", "", usagef("choose a number from the list")
			}

			addr = found[n-1].Addr
		}
	}

	if code == "" {
		fmt.Fprint(a.stderr, "Pairing code: ")

		line, _ := rd.ReadString('\n')

		code = strings.Join(strings.Fields(line), "")
		if code == "" {
			return "", "", usagef("no code given")
		}
	}

	return addr, code, nil
}
