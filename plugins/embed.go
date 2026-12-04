/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package plugins holds the declarative plugins bundled with Molt and the
// fixtures that test them. Each plugin file is an ordinary plugin; the same
// file dropped into a plugin directory, or published to a registry, works the
// same way. The registry/ folder at the repository root is generated from
// these files with "molt registry build".
package plugins

import "embed"

// Bundled holds the *.toml plugin specs.
//
//go:embed *.toml
var Bundled embed.FS

// Fixtures holds the conformance fixtures, fixtures/*.toml.
//
//go:embed fixtures/*.toml
var Fixtures embed.FS
