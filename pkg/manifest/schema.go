package manifest

import _ "embed"

// JSONSchema is the JSON Schema (draft 2020-12) of the manifest, for editors
// and tools that validate a manifest before applying it.
//
//go:embed schema.json
var JSONSchema []byte
