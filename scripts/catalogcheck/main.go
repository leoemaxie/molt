/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Command catalogcheck checks the names in the package catalog against the
// live repositories, so a renamed or removed package is caught before a
// move fails on it.
//
//	go run ./scripts/catalogcheck                    # every manager it can check from here
//	go run ./scripts/catalogcheck -manager apt,dnf   # inside a Debian or Fedora container
//
// Homebrew, casks, Flathub, Snapcraft, Scoop and Arch are checked over their
// public web APIs. winget, apt, dnf and zypper are checked with their own
// commands, so run it where they are installed. Names are sent to those
// services and nothing else.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/catalog"
)

const userAgent = "molt-catalogcheck"

type checker func(ctx context.Context, name string) (bool, error)

func main() { os.Exit(run()) }

func run() int {
	only := flag.String("manager", "", "comma separated managers to check (default: all that can be checked here)")
	jobs := flag.Int("jobs", 8, "parallel checks")

	flag.Parse()

	checkers := map[string]checker{
		"brew":      webJSON("https://formulae.brew.sh/api/formula/%s.json", nil),
		"brew-cask": webJSON("https://formulae.brew.sh/api/cask/%s.json", nil),
		"flatpak":   webJSON("https://flathub.org/api/v2/appstream/%s", nil),
		"snap":      webJSON("https://api.snapcraft.io/v2/snaps/info/%s", map[string]string{"Snap-Device-Series": "16"}),
		"scoop":     scoop,
		"pacman":    pacman,
		"winget":    command("winget", "show", "--id", "{}", "--exact", "--accept-source-agreements", "--disable-interactivity"),
		"apt":       command("apt-cache", "show", "--no-all-versions", "{}"),
		"dnf":       command("dnf", "info", "--quiet", "{}"),
		"zypper":    command("zypper", "--non-interactive", "--no-refresh", "info", "{}"),
	}

	cat := catalog.Default()

	var managers []string

	for _, m := range cat.Managers {
		if *only != "" && !slices.Contains(strings.Split(*only, ","), m.Name) {
			continue
		}

		if bin := requiredCommand(m.Name); bin != "" {
			if _, err := exec.LookPath(bin); err != nil {
				if *only != "" {
					fmt.Fprintf(os.Stderr, "%s: %s is not installed here\n", m.Name, bin)

					return 2
				}

				continue
			}
		}

		managers = append(managers, m.Name)
	}

	type job struct{ manager, name, pkg string }

	var work []job

	// Only the name Molt installs must exist today; aliases recognize what
	// older machines recorded and may be gone from the repositories.
	for _, p := range cat.Packages {
		for _, m := range managers {
			if n, ok := p.In(m); ok {
				work = append(work, job{m, n, p.ID})
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	var (
		mu      sync.Mutex
		missing []string
		errs    []string
		wg      sync.WaitGroup
	)

	sem := make(chan struct{}, *jobs)

	for _, j := range work {
		wg.Add(1)

		go func() {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			// Repositories and package manager commands time out or fail
			// under load. Ask again before reporting a name as missing.
			var (
				ok  bool
				err error
			)

			for attempt := 0; attempt < 3; attempt++ {
				if attempt > 0 {
					time.Sleep(time.Duration(attempt) * 3 * time.Second)
				}

				ok, err = checkers[j.manager](ctx, j.name)
				if ok && err == nil {
					break
				}
			}

			mu.Lock()
			defer mu.Unlock()

			switch {
			case err != nil:
				errs = append(errs, fmt.Sprintf("%s %s (%s): %v", j.manager, j.name, j.pkg, err))
			case !ok:
				missing = append(missing, fmt.Sprintf("%s %s (%s)", j.manager, j.name, j.pkg))
			}
		}()
	}

	wg.Wait()
	sort.Strings(missing)
	sort.Strings(errs)

	fmt.Printf("checked %d names with %s\n", len(work), strings.Join(managers, ", "))

	for _, e := range errs {
		fmt.Println("error  ", e)
	}

	for _, m := range missing {
		fmt.Println("missing", m)
	}

	if len(missing) > 0 || len(errs) > 0 {
		return 1
	}

	return 0
}

// requiredCommand is the program a checker runs, or "" for web checks.
func requiredCommand(manager string) string {
	switch manager {
	case "winget":
		return "winget"
	case "apt":
		return "apt-cache"
	case "dnf":
		return "dnf"
	case "zypper":
		return "zypper"
	}

	return ""
}

var client = &http.Client{Timeout: 30 * time.Second}

func get(ctx context.Context, u string, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, err
	}

	req.Header.Set("User-Agent", userAgent)

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	for attempt := 0; ; attempt++ {
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			time.Sleep(time.Duration(attempt+1) * 5 * time.Second)

			continue
		}

		return resp.StatusCode, body, nil
	}
}

// webJSON checks that a URL answers 200. Formulae from a tap (tap/name) are
// not in the core API and are skipped.
func webJSON(pattern string, headers map[string]string) checker {
	return func(ctx context.Context, name string) (bool, error) {
		if strings.Count(name, "/") == 2 {
			return true, nil
		}

		code, _, err := get(ctx, fmt.Sprintf(pattern, url.PathEscape(name)), headers)
		if err != nil {
			return false, err
		}

		switch code {
		case http.StatusOK:
			return true, nil
		case http.StatusNotFound:
			return false, nil
		}

		return false, fmt.Errorf("HTTP %d", code)
	}
}

// scoopBuckets are the buckets Scoop users add most; a name in any counts.
var scoopBuckets = []string{"ScoopInstaller/Main", "ScoopInstaller/Extras", "ScoopInstaller/Java", "ScoopInstaller/Versions"}

func scoop(ctx context.Context, name string) (bool, error) {
	for _, b := range scoopBuckets {
		code, _, err := get(ctx, fmt.Sprintf("https://raw.githubusercontent.com/%s/master/bucket/%s.json", b, url.PathEscape(name)), nil)
		if err != nil {
			return false, err
		}

		if code == http.StatusOK {
			return true, nil
		}
	}

	return false, nil
}

func pacman(ctx context.Context, name string) (bool, error) {
	code, body, err := get(ctx, "https://archlinux.org/packages/search/json/?name="+url.QueryEscape(name), nil)
	if err != nil {
		return false, err
	}

	if code != http.StatusOK {
		return false, fmt.Errorf("HTTP %d", code)
	}

	var res struct {
		Results []json.RawMessage `json:"results"`
	}

	if err := json.Unmarshal(body, &res); err != nil {
		return false, err
	}

	return len(res.Results) > 0, nil
}

// commandMu runs one package manager lookup at a time: zypper and dnf take
// a system lock, and a second process fails instead of waiting.
var commandMu sync.Mutex

// command checks a name by running a manager's own lookup; "{}" is replaced
// by the name and exit status 0 means it exists.
func command(name string, args ...string) checker {
	return func(ctx context.Context, pkg string) (bool, error) {
		commandMu.Lock()
		defer commandMu.Unlock()

		a := slices.Clone(args)
		for i := range a {
			a[i] = strings.ReplaceAll(a[i], "{}", pkg)
		}

		out, err := exec.CommandContext(ctx, name, a...).CombinedOutput()
		if err == nil {
			// apt-cache show and zypper info exit 0 with a notice for
			// names they do not have.
			text := strings.ToLower(string(out))

			return !strings.Contains(text, "no packages found") && !strings.Contains(text, "not found") && strings.TrimSpace(text) != "", nil
		}

		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return false, nil
		}

		return false, err
	}
}
