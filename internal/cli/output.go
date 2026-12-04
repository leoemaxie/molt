/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package cli

import (
	"encoding/json"
	"io"
)

// envelope wraps every JSON response. Schema names the shape of Data and
// changes only with a new version suffix.
type envelope struct {
	Schema   string     `json:"schema"`
	OK       bool       `json:"ok"`
	Data     any        `json:"data,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
	Error    *errorBody `json:"error,omitempty"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (a *app) emitJSON(schema string, data any, warnings []string) {
	writeJSON(a.stdout, envelope{Schema: schema, OK: true, Data: data, Warnings: warnings})
}
