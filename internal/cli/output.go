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

// errorBody describes a failure. Code is coarse and stable. Reason, when
// present, is a finer stable slug an agent can branch on, and Next is the
// exact command to run to continue. See docs/EVENT_STREAM.md.
type errorBody struct {
	Code    string `json:"code"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
	Next    string `json:"next,omitempty"`
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// write prints a final JSON document: indented for --json, one line for
// --json-stream.
func (a *app) write(v any) {
	if a.stream != nil {
		a.stream.final(v)

		return
	}

	writeJSON(a.stdout, v)
}

func (a *app) emitJSON(schema string, data any, warnings []string) {
	a.write(envelope{Schema: schema, OK: true, Data: data, Warnings: warnings})
}
