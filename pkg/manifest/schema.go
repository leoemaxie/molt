/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package manifest

import _ "embed"

// JSONSchema is the JSON Schema (draft 2020-12) of the manifest, for editors
// and tools that validate a manifest before applying it.
//
//go:embed schema.json
var JSONSchema []byte
