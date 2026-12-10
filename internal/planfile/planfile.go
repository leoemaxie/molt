/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package planfile saves a reviewed plan to disk and checks, before apply,
// that the machine still matches what was reviewed. See docs/PLAN_ARTIFACTS.md.
package planfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// Schema names the shape of a saved plan.
const Schema = "molt.planfile.v1"

// Dir is the folder inside a bundle that holds saved plans.
const Dir = "plans"

var idPattern = regexp.MustCompile(`^plan-[0-9a-f]{8}$`)

// File is a saved plan.
type File struct {
	Schema   string             `json:"schema"`
	ID       string             `json:"id"`
	Created  time.Time          `json:"created"`
	Manifest string             `json:"manifest_sha256"`
	HostOS   string             `json:"host_os"`
	Only     []string           `json:"only,omitempty"`
	Exact    bool               `json:"exact,omitempty"`
	Actions  []pluginapi.Action `json:"actions"`
	Warnings []string           `json:"warnings,omitempty"`
}

// Reasons carried by Error, stable so callers can branch on them.
const (
	ReasonNotFound = "plan_not_found"
	ReasonInvalid  = "plan_invalid"
)

// Error is a failure to load a saved plan. Reason is one of the Reason
// constants.
type Error struct{ Reason, Msg string }

func (e *Error) Error() string { return e.Msg }

func notFound(format string, a ...any) error {
	return &Error{ReasonNotFound, fmt.Sprintf(format, a...)}
}

func invalid(format string, a ...any) error {
	return &Error{ReasonInvalid, fmt.Sprintf(format, a...)}
}

// ValidID reports whether s looks like a plan ID. It keeps an ID from being
// used to reach files outside the plans folder.
func ValidID(s string) bool { return idPattern.MatchString(s) }

// HashManifest is the hash recorded for a molt.toml.
func HashManifest(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// New builds a saved plan and gives it its ID.
func New(manifestData []byte, hostOS string, only []string, exact bool, actions []pluginapi.Action, warnings []string, now time.Time) *File {
	f := &File{
		Schema:   Schema,
		Created:  now.UTC().Truncate(time.Second),
		Manifest: HashManifest(manifestData),
		HostOS:   hostOS,
		Only:     only,
		Exact:    exact,
		Actions:  actions,
		Warnings: warnings,
	}
	f.ID = f.computeID()

	return f
}

// computeID derives the ID from the content that decides what apply does.
func (f *File) computeID() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%t", f.Manifest, f.HostOS, strings.Join(f.Only, ","), f.Exact)

	for _, a := range f.Actions {
		fmt.Fprintf(h, "\x00%s\x00%s\x00%t", a.ID, a.Status, a.Elevated)
	}

	return "plan-" + hex.EncodeToString(h.Sum(nil))[:8]
}

// Path is where a plan with this ID is kept in a bundle.
func Path(bundleDir, id string) string {
	return filepath.Join(bundleDir, Dir, id+".json")
}

// Save writes the plan into the bundle and returns the file's path.
func Save(bundleDir string, f *File) (string, error) {
	path := Path(bundleDir, f.ID)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	if err := enc.Encode(f); err != nil {
		return "", err
	}

	// Write to a temporary name first so a reader never sees half a file.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plan-*.tmp")
	if err != nil {
		return "", err
	}

	_, werr := tmp.Write(buf.Bytes())
	cerr := tmp.Close()

	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())

		return "", err
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())

		return "", err
	}

	return path, nil
}

// Load reads a saved plan and checks it still matches its own ID, so a file
// edited by hand or damaged is refused.
func Load(bundleDir, id string) (*File, error) {
	if !ValidID(id) {
		return nil, invalid("%q is not a plan ID; they look like plan-7f3a91c2", id)
	}

	path := Path(bundleDir, id)

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound("no saved plan %s in %s; run \"molt plan -save\" to make one", id, filepath.Join(bundleDir, Dir))
	}

	if err != nil {
		return nil, err
	}

	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, invalid("%s: %v", path, err)
	}

	if f.Schema != Schema {
		return nil, invalid("%s: unknown schema %q", path, f.Schema)
	}

	if f.ID != id || f.computeID() != id {
		return nil, invalid("%s was changed after it was saved (its content does not match %s); run \"molt plan -save\" again", path, id)
	}

	return &f, nil
}

// Drift lists the ways the machine or bundle no longer matches the saved
// plan. It is empty when applying is safe. current is a fresh plan for this
// machine, made with the saved options.
//
// Steps the plan listed as pending that are satisfied or gone now are not
// drift: that is what a resumed run looks like, and fewer steps than approved
// is always safe. A step that is pending now but was not approved, or whose
// content changed, is drift.
func (f *File) Drift(manifestData []byte, hostOS string, current []pluginapi.Action) []string {
	var out []string

	if HashManifest(manifestData) != f.Manifest {
		out = append(out, "molt.toml changed after the plan was saved")
	}

	if hostOS != f.HostOS {
		out = append(out, fmt.Sprintf("the plan was made for %s, this machine runs %s", f.HostOS, hostOS))
	}

	saved := make(map[string]pluginapi.Action, len(f.Actions))
	for _, a := range f.Actions {
		saved[a.ID] = a
	}

	for _, a := range current {
		if a.Status != pluginapi.StatusPending {
			continue
		}

		was, ok := saved[a.ID]

		switch {
		case !ok:
			out = append(out, "new step: "+a.Description)
		case was.Status != pluginapi.StatusPending:
			out = append(out, "step was not pending when approved: "+a.Description)
		case !sameAction(was, a):
			out = append(out, "step changed: "+a.Description)
		}
	}

	return out
}

// sameAction compares two actions by their JSON form, which covers every
// field a plugin can set.
func sameAction(a, b pluginapi.Action) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)

	return errA == nil && errB == nil && bytes.Equal(x, y)
}
