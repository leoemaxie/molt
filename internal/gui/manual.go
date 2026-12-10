/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"net/http"
	"path/filepath"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/manual"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// manualState is the checklist of steps only the person can do. It reads and
// writes the same file the command line does, so a step marked done in one
// shows as done in the other. docs/MANUAL_STEPS.md.
type manualState struct {
	Open     int           `json:"open"`
	Done     int           `json:"done"`
	Resolved []string      `json:"resolved,omitempty"` // steps found done by this check
	Steps    []manual.View `json:"steps"`
}

func stateOf(l *manual.Ledger, resolved []manual.Entry) manualState {
	st := manualState{Open: len(l.Open()), Steps: l.Views("")}
	st.Done = len(st.Steps) - st.Open

	for _, e := range resolved {
		st.Resolved = append(st.Resolved, e.ID)
	}

	return st
}

// manualFile is where the checklist for a bundle is kept.
func manualFile(eng *engine.Engine, data []byte) string {
	return manual.Path(eng.Env.Platform.StateDir(), engine.JournalKeyFor(data))
}

// recordManual writes down a plan's manual steps when an install starts, as
// the command line does, so the list exists even if the install is stopped.
func (s *Server) recordManual(eng *engine.Engine, data []byte, actions []pluginapi.Action) {
	s.manualMu.Lock()
	defer s.manualMu.Unlock()

	path := manualFile(eng, data)

	led, err := manual.Load(path)
	if err != nil {
		return // a list that cannot be read must never stop an install
	}

	if led.Record(actions, time.Now()) {
		_ = led.Save(path)
	}
}

// handleManual shows the checklist for the bundle without changing anything.
func (s *Server) handleManual(w http.ResponseWriter, r *http.Request) {
	dir, path := s.bundleArg(r)

	m, data, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	eng, err := s.cfg.Factory(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	plan, err := eng.Plan(r.Context(), m, planner.Options{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.manualMu.Lock()
	defer s.manualMu.Unlock()

	led, err := manual.Load(manualFile(eng, data))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	// Steps this machine now needs that the list does not have yet are shown
	// as open, but only an install or a check writes them down.
	led.Record(plan.Actions, time.Now())
	writeJSON(w, http.StatusOK, stateOf(led, nil))
}

type manualRequest struct {
	Bundle string   `json:"bundle"`
	IDs    []string `json:"ids"`
	Undo   bool     `json:"undo"`
}

func (s *Server) bundleFromBody(w http.ResponseWriter, r *http.Request, req *manualRequest) (dir, path string, ok bool) {
	if err := decode(r, req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return "", "", false
	}

	if req.Bundle == "" {
		req.Bundle = s.cfg.DefaultBundle
	}

	abs, err := filepath.Abs(req.Bundle)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return "", "", false
	}

	dir, path = bundlePaths(abs)

	return dir, path, true
}

// handleManualVerify checks again: a step Molt can see is done is marked so.
func (s *Server) handleManualVerify(w http.ResponseWriter, r *http.Request) {
	var req manualRequest

	dir, path, ok := s.bundleFromBody(w, r, &req)
	if !ok {
		return
	}

	m, data, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	eng, err := s.cfg.Factory(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	plan, err := eng.Plan(r.Context(), m, planner.Options{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.manualMu.Lock()
	defer s.manualMu.Unlock()

	file := manualFile(eng, data)

	led, err := manual.Load(file)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	resolved := led.Sync(plan.Actions, time.Now())

	if err := led.Save(file); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	writeJSON(w, http.StatusOK, stateOf(led, resolved))
}

// handleManualDone records that the person did a step, or takes it back.
func (s *Server) handleManualDone(w http.ResponseWriter, r *http.Request) {
	var req manualRequest

	dir, path, ok := s.bundleFromBody(w, r, &req)
	if !ok {
		return
	}

	if len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "ids is empty")

		return
	}

	_, data, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	eng, err := s.cfg.Factory(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.manualMu.Lock()
	defer s.manualMu.Unlock()

	file := manualFile(eng, data)

	led, err := manual.Load(file)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	if req.Undo {
		_, err = led.Unack(req.IDs)
	} else {
		_, err = led.Ack(req.IDs, time.Now())
	}

	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	if err := led.Save(file); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	writeJSON(w, http.StatusOK, stateOf(led, nil))
}
