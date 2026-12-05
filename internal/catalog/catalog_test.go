/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package catalog

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/internal/plugin/declarative"
	"github.com/leoemaxie/molt/plugins"
)

func TestBundledCatalogParses(t *testing.T) {
	c, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	if len(c.Packages) < 100 {
		t.Errorf("catalog has %d packages; the v2 gate asks for the top tools on each OS", len(c.Packages))
	}

	// Every operating system Molt supports must be able to receive a move.
	for _, goos := range []string{"windows", "darwin", "linux"} {
		if len(c.Preferred(goos)) == 0 {
			t.Errorf("no preferred managers for %s", goos)
		}

		n := 0

		for _, p := range c.Packages {
			if _, ok := c.Choose(p, goos, nil); ok {
				n++
			}
		}

		if n < 80 {
			t.Errorf("only %d packages can be installed on %s", n, goos)
		}
	}
}

// TestEveryManagerHasAPlugin makes sure translation always lands on a plugin
// that can install the package.
func TestEveryManagerHasAPlugin(t *testing.T) {
	bundled := map[string]bool{"winget": true, "scoop": true} // core pack, in Go

	entries, _ := fs.ReadDir(plugins.Bundled, ".")
	for _, e := range entries {
		raw, _ := fs.ReadFile(plugins.Bundled, e.Name())

		p, err := declarative.Parse(raw)
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}

		bundled[p.Info().Name] = true
	}

	for _, m := range Default().Managers {
		if !bundled[m.Name] {
			t.Errorf("manager %q has no bundled plugin", m.Name)
		}
	}
}

func TestLookupChooseAndCommands(t *testing.T) {
	c := Default()

	p, ok := c.Lookup("winget", "git.git") // winget IDs ignore case
	if !ok || p.ID != "git" {
		t.Fatalf("lookup = %+v %v", p, ok)
	}

	if got, _ := c.Lookup("winget", "Python.Python.3.12"); got.ID != "python" {
		t.Errorf("aliases must resolve: %+v", got)
	}

	if name, _ := p.In("pacman"); name != "git" {
		t.Errorf("distro shorthand: pacman = %q", name)
	}

	onlyFlatpak := func(m string) bool { return m == "flatpak" }

	vs, _ := c.Lookup("winget", "Microsoft.VisualStudioCode")
	if ch, ok := c.Choose(vs, "linux", onlyFlatpak); !ok || ch.Name != "com.visualstudio.code" {
		t.Errorf("choose = %+v %v", ch, ok)
	}

	if ch, ok := c.Choose(vs, "darwin", nil); !ok || ch.Manager != "brew-cask" || ch.Name != "visual-studio-code" {
		t.Errorf("choose on darwin = %+v %v", ch, ok)
	}

	if _, ok := c.Choose(vs, "linux", func(string) bool { return false }); ok {
		t.Error("no usable manager must mean no choice")
	}

	if p, ok := c.ForCommand("rg"); !ok || p.ID != "ripgrep" {
		t.Errorf("ForCommand(rg) = %+v", p)
	}

	for _, name := range []string{"Microsoft.VCRedist.2015+.x64", "microsoft.windowsappruntime.1.8", "Microsoft.AppInstaller"} {
		if os, ok := c.OnlyOn("winget", name); !ok || os != "windows" {
			t.Errorf("OnlyOn(winget, %s) = %q %v", name, os, ok)
		}
	}

	if _, ok := c.OnlyOn("winget", "Microsoft.AppInstallerX"); ok {
		t.Error("an exact name must not match a longer one")
	}
}

func TestParseRejects(t *testing.T) {
	head := "[[manager]]\nname = \"apt\"\ncommand = \"apt-get\"\nos = [\"linux\"]\n"
	for name, body := range map[string]string{
		"unknown manager":  head + "[[package]]\nid = \"a\"\nname = \"A\"\nbrew = \"a\"\n",
		"bad id":           head + "[[package]]\nid = \"A B\"\nname = \"A\"\napt = \"a\"\n",
		"no names":         head + "[[package]]\nid = \"a\"\nname = \"A\"\n",
		"duplicate name":   head + "[[package]]\nid = \"a\"\nname = \"A\"\napt = \"x\"\n[[package]]\nid = \"b\"\nname = \"B\"\napt = \"X\"\n",
		"duplicate cmd":    head + "[[package]]\nid = \"a\"\nname = \"A\"\napt = \"x\"\ncommands = [\"c\"]\n[[package]]\nid = \"b\"\nname = \"B\"\napt = \"y\"\ncommands = [\"c\"]\n",
		"prefer wrong os":  head + "[prefer]\nwindows = [\"apt\"]\n",
		"prefer unknown":   head + "[prefer]\nlinux = [\"yum\"]\n",
		"not a name":       head + "[[package]]\nid = \"a\"\nname = \"A\"\napt = 3\n",
		"empty alias list": head + "[[package]]\nid = \"a\"\nname = \"A\"\napt = []\n",
	} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPreferenceOrderPutsNativeLinuxManagersFirst(t *testing.T) {
	linux := Default().Preferred("linux")
	if !slices.Equal(linux[:4], []string{"apt", "dnf", "pacman", "zypper"}) {
		t.Errorf("linux preference = %s", strings.Join(linux, ","))
	}
}
