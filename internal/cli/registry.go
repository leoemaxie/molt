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
	"os"
	"path/filepath"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/registry"
	"github.com/leoemaxie/molt/internal/trust"
)

type registryFlags struct {
	out  string
	name string
	key  string
}

func registryCommand() command {
	return command{
		name:    "registry",
		summary: "For plugin publishers: make a signing key, build an index, sign it.",
		usage:   "registry keygen NAME | build SRCDIR [-out DIR] | sign DIR -key FILE | check DIR",
		flags: func(fs *flag.FlagSet) func(context.Context, *app, []string) error {
			var rf registryFlags
			fs.StringVar(&rf.out, "out", "registry", "build: registry folder to write")
			fs.StringVar(&rf.name, "name", "", "build: registry name")
			fs.StringVar(&rf.key, "key", "", "sign: file holding the private key (never share it)")

			return func(ctx context.Context, a *app, args []string) error {
				if len(args) == 0 {
					return usagef("usage: molt registry keygen NAME | build SRCDIR [-out DIR] | sign DIR -key FILE | check DIR")
				}

				sub := args[0]

				rest, err := parseInterleaved(fs, args[1:])
				if err != nil {
					return usagef("%v", err)
				}

				a.setup()

				switch {
				case sub == "keygen" && len(rest) == 1:
					return a.registryKeygen(rest[0])
				case sub == "build" && len(rest) == 1:
					return a.registryBuild(rest[0], &rf)
				case sub == "sign" && len(rest) == 1 && rf.key != "":
					return a.registrySign(rest[0], rf.key)
				case sub == "check" && len(rest) == 1:
					return a.registryCheck(ctx, rest[0])
				}

				return usagef("usage: molt registry keygen NAME | build SRCDIR [-out DIR] | sign DIR -key FILE | check DIR")
			}
		},
	}
}

func (a *app) registryKeygen(name string) error {
	pub, priv, err := trust.Generate(name)
	if err != nil {
		return err
	}

	privFile, pubFile := name+".key", name+".pub"
	if fsutil.Exists(privFile) || fsutil.Exists(pubFile) {
		return fmt.Errorf("%s or %s already exists; refusing to overwrite a key", privFile, pubFile)
	}

	if err := os.WriteFile(privFile, []byte(priv+"\n"), 0o600); err != nil {
		return err
	}

	if err := os.WriteFile(pubFile, []byte(pub+"\n"), 0o600); err != nil {
		return err
	}

	k, _ := trust.ParseKey(pub)
	if a.g.json {
		a.emitJSON("molt.registry-keygen.v1", map[string]string{"private_key_file": privFile, "public_key_file": pubFile, "key_id": k.ID}, nil)

		return nil
	}

	fmt.Fprintf(a.stdout, "wrote %s (keep it secret) and %s (publish it)\nkey id %s\nUsers trust it with: molt plugins install NAME --trust-key %s\n", privFile, pubFile, k.ID, pubFile)

	return nil
}

func (a *app) registryBuild(src string, rf *registryFlags) error {
	name := rf.name
	if name == "" {
		name = filepath.Base(rf.out)
	}

	idx, err := registry.BuildIndex(src, rf.out, name)
	if err != nil {
		return err
	}

	if _, err := registry.WriteIndex(rf.out, idx); err != nil {
		return err
	}

	if a.g.json {
		a.emitJSON("molt.registry-build.v1", idx, nil)

		return nil
	}

	fmt.Fprintf(a.stdout, "wrote %s with %d plugin versions. Sign it: molt registry sign %s -key YOUR.key\n", filepath.Join(rf.out, registry.IndexFile), len(idx.Plugins), rf.out)

	return nil
}

func (a *app) registrySign(dir, keyFile string) error {
	priv, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(filepath.Join(dir, registry.IndexFile))
	if err != nil {
		return err
	}

	if _, err := registry.ParseIndex(data); err != nil {
		return err
	}

	sig, err := trust.Sign(string(priv), data)
	if err != nil {
		return err
	}

	if err := fsutil.WriteFileAtomic(filepath.Join(dir, registry.SignatureFile), []byte(sig), 0o644); err != nil {
		return err
	}

	if a.g.json {
		a.emitJSON("molt.registry-sign.v1", map[string]string{"signature": filepath.Join(dir, registry.SignatureFile)}, nil)

		return nil
	}

	fmt.Fprintf(a.stdout, "signed %s\n", filepath.Join(dir, registry.IndexFile))

	return nil
}

// registryCheck verifies a registry folder the way a client would: the index
// parses, every artifact exists and matches its hash, and the signature (if
// any) is well formed.
func (a *app) registryCheck(ctx context.Context, dir string) error {
	c := registry.NewClient(nil)
	c.AllowUnsigned = true

	l, err := c.Load(ctx, registry.Source{Location: dir})
	if err != nil {
		return err
	}

	var problems []string

	for _, p := range l.Index.Plugins {
		for _, art := range p.Artifacts {
			if _, err := c.Fetch(ctx, l.Source, art); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s: %v", p.Name, p.Version, err))
			}
		}
	}

	signed := fsutil.Exists(filepath.Join(dir, registry.SignatureFile))
	if a.g.json {
		a.emitJSON("molt.registry-check.v1", map[string]any{"plugins": len(l.Index.Plugins), "signed": signed, "problems": problems}, nil)
	} else {
		fmt.Fprintf(a.stdout, "%d plugin versions, signature file present: %v\n", len(l.Index.Plugins), signed)

		for _, p := range problems {
			fmt.Fprintf(a.stdout, "  %s %s\n", a.style.Red("problem:"), p)
		}
	}

	if len(problems) > 0 {
		return errors.New("registry check failed")
	}

	return nil
}
