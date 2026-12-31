/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package gui is Molt's desktop interface: a small local web server that
// serves one embedded page and a JSON API over internal/engine, the same
// engine the CLI uses. It listens on the loopback address only and requires a
// random token on every API call.
package gui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/engine"
	"github.com/leoemaxie/molt/internal/planner"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

//go:embed web
var webFS embed.FS

// Config wires the server to the rest of Molt.
type Config struct {
	// Factory builds an engine whose captured files go to (or come from)
	// bundleDir. The CLI passes the same builder it uses for its commands.
	Factory       func(ctx context.Context, bundleDir string) (*engine.Engine, error)
	DefaultBundle string
	Version       string
}

// Server is the HTTP handler and its state.
type Server struct {
	cfg   Config
	token string
	ctx   context.Context

	manualMu sync.Mutex // serializes reads and writes of the manual steps file

	mu    sync.Mutex
	jobs  map[string]*job
	busy  string      // id of the running job, if any
	share *shareState // the running share server, if any
}

// New creates a server. Jobs stop when ctx is canceled.
func New(ctx context.Context, cfg Config) (*Server, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}

	return &Server{cfg: cfg, token: hex.EncodeToString(buf), ctx: ctx, jobs: map[string]*job{}}, nil
}

// Token is the secret the page must send with every API call.
func (s *Server) Token() string { return s.token }

// Handler returns the routes for a browser on a loopback address.
func (s *Server) Handler() http.Handler { return s.routes(false) }

// NativeHandler returns the routes for a native window. Such a window loads
// pages through an in process handler rather than a network port, under the
// host names wails.localhost (Windows) or wails (macOS and Linux). The page
// receives its token inside index.html, because a window has no address bar
// to carry it.
func (s *Server) NativeHandler() http.Handler { return s.routes(true) }

// tokenMeta matches the empty token tag in index.html however it is formatted.
var tokenMeta = regexp.MustCompile(`<meta name="molt-token" content=""\s*/?>`)

var nativeHosts = []string{"127.0.0.1", "localhost", "::1", "[::1]", "wails.localhost", "wails"}
var browserHosts = []string{"127.0.0.1", "localhost", "::1", "[::1]"}

func (s *Server) routes(native bool) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")

	static := noStore(http.FileServerFS(sub))
	if native {
		index, _ := fs.ReadFile(sub, "index.html")
		index = tokenMeta.ReplaceAllLiteral(index, []byte(`<meta name="molt-token" content="`+s.token+`" />`))
		page := func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(index)
		}
		mux.HandleFunc("GET /{$}", page)
		mux.HandleFunc("GET /index.html", page)
		mux.Handle("GET /", static)
	} else {
		mux.Handle("GET /", static)
	}

	api := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.guard(h)) }
	api("GET /api/info", s.handleInfo)
	api("GET /api/fs", s.handleFS)
	api("GET /api/bundle", s.handleBundle)
	api("PUT /api/bundle/selection", s.handleSelection)
	api("GET /api/doctor", s.handleDoctor)
	api("GET /api/plan", s.handlePlan)
	api("GET /api/manual", s.handleManual)
	api("POST /api/manual/verify", s.handleManualVerify)
	api("POST /api/manual/done", s.handleManualDone)
	api("POST /api/scan", s.handleScan)
	api("POST /api/apply", s.handleApply)
	api("GET /api/share", s.handleShareStatus)
	api("POST /api/share/start", s.handleShareStart)
	api("POST /api/share/stop", s.handleShareStop)
	api("POST /api/pull/find", s.handlePullFind)
	api("POST /api/pull/list", s.handlePullList)
	api("POST /api/pull", s.handlePull)
	api("GET /api/jobs/{id}", s.handleJob)
	api("POST /api/jobs/{id}/cancel", s.handleCancel)

	hosts := browserHosts
	if native {
		hosts = nativeHosts
	}

	return secureHeaders(hostCheck(hosts, mux))
}

func noStore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func secureHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("X-Frame-Options", "DENY")
		h.ServeHTTP(w, r)
	})
}

// hostCheck rejects requests whose Host is not one of hosts, which stops DNS
// rebinding from a page open in the user's browser.
func hostCheck(hosts []string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if hh, _, err := net.SplitHostPort(host); err == nil {
			host = hh
		}

		if !slices.Contains(hosts, host) {
			http.Error(w, "forbidden host", http.StatusForbidden)

			return
		}

		h.ServeHTTP(w, r)
	})
}

// guard requires the token and, for writes, a JSON body type.
func (s *Server) guard(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Molt-Token")), []byte(s.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "missing or wrong token; open the address printed by \"molt gui\"")

			return
		}

		if r.Method != http.MethodGet && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeErr(w, http.StatusUnsupportedMediaType, "send application/json")

			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		h(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	return dec.Decode(v)
}

// bundlePaths resolves a folder or molt.toml path the way the CLI does.
func bundlePaths(p string) (dir, manifestPath string) {
	if strings.EqualFold(filepath.Ext(p), ".toml") {
		return filepath.Dir(p), p
	}

	return p, filepath.Join(p, manifest.FileName)
}

func (s *Server) bundleArg(r *http.Request) (dir, path string) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = s.cfg.DefaultBundle
	}

	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}

	return bundlePaths(p)
}

// loadManifest reads a bundle's manifest and its raw bytes.
func loadManifest(path string) (*manifest.Manifest, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	m, err := manifest.Parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}

	return m, data, nil
}

type pluginRow struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	eng, err := s.cfg.Factory(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	host, _ := os.Hostname()
	cwd, _ := os.Getwd()

	var plugins []pluginRow

	for _, e := range eng.Registry.For(eng.Env.Platform.OS()) {
		i := e.Plugin.Info()
		plugins = append(plugins, pluginRow{Name: i.Name, Version: i.Version, Description: i.Description, Source: string(e.Source)})
	}

	def, _ := filepath.Abs(s.cfg.DefaultBundle)
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.cfg.Version, "os": eng.Env.Platform.OS(), "arch": eng.Env.Platform.Arch(),
		"hostname": host, "home": eng.Env.Home(), "cwd": cwd, "default_bundle": def, "plugins": plugins,
	})
}

type dirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Bundle bool   `json:"bundle"` // the folder holds a molt.toml
}

// handleFS lists subdirectories so the page can offer a directory picker.
// It returns directory names only, never file contents. When resolve=1 is set,
// non-existent paths fall back to their nearest existing parent directory and
// a leading "~" expands to the user's home directory.
func (s *Server) handleFS(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	resolve := r.URL.Query().Get("resolve") == "1"

	var home string
	if p == "" || resolve {
		eng, err := s.cfg.Factory(r.Context(), "")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())

			return
		}

		home = eng.Env.Home()
	}

	if p == "" {
		p = home
	} else if resolve {
		var err error

		p, err = resolveBrowseDir(p, home)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())

			return
		}
	}

	p = filepath.Clean(p)

	entries, err := os.ReadDir(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	out := []dirEntry{}

	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 || !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		full := filepath.Join(p, e.Name())
		_, statErr := os.Stat(filepath.Join(full, manifest.FileName)) //nolint:gosec // G703: a folder the person picked in the GUI
		out = append(out, dirEntry{Name: e.Name(), Path: full, Bundle: statErr == nil})
	}

	_, statErr := os.Stat(filepath.Join(p, manifest.FileName)) //nolint:gosec // G703: a folder the person picked in the GUI

	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}

	writeJSON(w, http.StatusOK, map[string]any{"path": p, "parent": parent, "is_bundle": statErr == nil, "dirs": out})
}

func resolveBrowseDir(raw, home string) (string, error) {
	target := expandHomePrefix(raw, home)
	if target == "" {
		target = home
	}

	abs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve browse path: %w", err)
	}

	return nearestExistingDir(abs, home), nil
}

func expandHomePrefix(p, home string) string {
	if home == "" {
		return p
	}

	if p == "~" {
		return home
	}

	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}

	return p
}

func nearestExistingDir(abs, fallback string) string {
	cur := abs
	for {
		info, err := os.Stat(cur) //nolint:gosec // G703: resolving user-supplied path in GUI picker
		if err == nil && info.IsDir() {
			return cur
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			if fallback != "" {
				return fallback
			}

			return cur
		}

		cur = parent
	}
}

type itemRow struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	Version  string     `json:"version,omitempty"`
	Plugin   string     `json:"plugin"`
	Include  bool       `json:"include"`
	Note     string     `json:"note,omitempty"`
	LastUsed *time.Time `json:"last_used,omitempty"`
}

func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	dir, path := s.bundleArg(r)

	m, _, err := loadManifest(path)
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, http.StatusOK, map[string]any{"exists": false, "dir": dir, "path": path})

		return
	}

	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	items := make([]itemRow, 0, len(m.Items))
	for _, it := range m.Items {
		items = append(items, itemRow{ID: it.ID, Kind: string(it.Kind), Name: it.Name, Version: it.Version, Plugin: it.Plugin, Include: it.Include, Note: it.Note, LastUsed: it.LastUsed})
	}

	host, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"exists": true, "dir": dir, "path": path, "machine": m.Machine, "plugins": m.Plugins,
		"items": items, "scanned_here": m.Machine.Hostname == host,
	})
}

func (s *Server) handleSelection(w http.ResponseWriter, r *http.Request) {
	_, path := s.bundleArg(r)

	var req struct {
		Include map[string]bool `json:"include"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	if s.isBusy() {
		writeErr(w, http.StatusConflict, "another job is running")

		return
	}

	m, _, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	changed := 0

	for i := range m.Items {
		if v, ok := req.Include[m.Items[i].ID]; ok && m.Items[i].Include != v {
			m.Items[i].Include = v
			changed++
		}
	}

	if changed > 0 {
		if err := m.Save(path); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())

			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]int{"changed": changed, "included": len(m.Included())})
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	dir, path := s.bundleArg(r)

	m, _, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	eng, err := s.cfg.Factory(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	host, _ := os.Hostname()
	live := m.Machine.Hostname == host
	rep := eng.Doctor(r.Context(), m, live)
	writeJSON(w, http.StatusOK, map[string]any{"report": rep, "live": live})
}

type planItem struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version string `json:"version,omitempty"`
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	dir, path := s.bundleArg(r)

	m, _, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	eng, err := s.cfg.Factory(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	eng.Env.ExactVersions = r.URL.Query().Get("exact") == "1"

	plan, err := eng.Plan(r.Context(), m, planner.Options{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	items := map[string]planItem{}
	for _, it := range m.Items {
		items[it.ID] = planItem{Name: it.Name, Kind: string(it.Kind), Version: it.Version}
	}

	admin := false
	for _, a := range plan.Actions {
		admin = admin || (a.Elevated && a.Status == pluginapi.StatusPending)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"actions": plan.Actions, "counts": plan.Counts(), "warnings": plan.Warnings, "items": items,
		"needs_admin": admin, "is_admin": eng.Env.Platform.IsElevated(), "os": eng.Env.Platform.OS(),
		"machine_os": m.Machine.OS,
	})
}

func (s *Server) isBusy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.busy != ""
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bundle string   `json:"bundle"`
		Only   []string `json:"only"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	if req.Bundle == "" {
		req.Bundle = s.cfg.DefaultBundle
	}

	abs, err := filepath.Abs(req.Bundle)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	dir, path := bundlePaths(abs)

	j, ok := s.start("scan", func(ctx context.Context, j *job) (any, error) {
		if _, err := os.Stat(path); err == nil {
			// Rescanning: drop files captured last time.
			if err := os.RemoveAll(filepath.Join(dir, manifest.FilesDir)); err != nil {
				return nil, err
			}
		}

		eng, err := s.cfg.Factory(ctx, dir)
		if err != nil {
			return nil, err
		}

		eng.Env.RepoDepth = 5
		eng.Observe = func(ev engine.Event) { j.add(ev) }

		res, err := eng.Scan(ctx, engine.ScanOptions{Only: req.Only})
		if err != nil {
			return nil, err
		}

		if err := res.Manifest.Save(path); err != nil {
			return nil, err
		}

		byKind, byPlugin := map[string]int{}, map[string]int{}
		for _, it := range res.Manifest.Items {
			byKind[string(it.Kind)]++
			byPlugin[it.Plugin]++
		}

		return map[string]any{"dir": dir, "path": path, "items": len(res.Manifest.Items), "by_kind": byKind, "by_plugin": byPlugin, "warnings": res.Warnings}, nil
	})
	if !ok {
		writeErr(w, http.StatusConflict, "another job is running")

		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"id": j.id})
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bundle string `json:"bundle"`
		DryRun bool   `json:"dry_run"`
		Exact  bool   `json:"exact"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	if req.Bundle == "" {
		req.Bundle = s.cfg.DefaultBundle
	}

	abs, err := filepath.Abs(req.Bundle)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	dir, path := bundlePaths(abs)
	// Read and plan on the server from the bundle itself; the page never
	// sends the list of things to run.
	m, data, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	j, ok := s.start("apply", func(ctx context.Context, j *job) (any, error) {
		eng, err := s.cfg.Factory(ctx, dir)
		if err != nil {
			return nil, err
		}

		eng.Observe = func(ev engine.Event) { j.add(ev) }
		eng.Env.ExactVersions = req.Exact

		plan, err := eng.Plan(ctx, m, planner.Options{})
		if err != nil {
			return nil, err
		}

		if !req.DryRun {
			s.recordManual(eng, data, plan.Actions)
		}

		res, err := eng.Apply(ctx, plan, engine.ApplyOptions{DryRun: req.DryRun, JournalKey: engine.JournalKeyFor(data)})
		if err != nil {
			return nil, err
		}

		return map[string]any{"result": res, "manual": plan.Counts()[pluginapi.StatusManual], "dry_run": req.DryRun}, nil
	})
	if !ok {
		writeErr(w, http.StatusConflict, "another job is running")

		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"id": j.id})
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	j := s.jobs[r.PathValue("id")]
	s.mu.Unlock()

	if j == nil {
		writeErr(w, http.StatusNotFound, "no such job")

		return
	}

	var since int

	_, _ = fmt.Sscanf(r.URL.Query().Get("since"), "%d", &since)
	writeJSON(w, http.StatusOK, j.snapshot(since))
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	j := s.jobs[r.PathValue("id")]
	s.mu.Unlock()

	if j == nil {
		writeErr(w, http.StatusNotFound, "no such job")

		return
	}

	j.cancel()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Serve listens on the loopback address and blocks until ctx ends. It calls
// ready with the full address, including the token, once it is listening.
func Serve(ctx context.Context, cfg Config, port int, ready func(addr string)) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}

	srv, err := New(ctx, cfg)
	if err != nil {
		return err
	}

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}

	go func() {
		<-ctx.Done()

		sh, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()

		_ = hs.Shutdown(sh)
	}()
	// The token travels in the URL fragment, which browsers never send over
	// the network or in a Referer header.
	u := url.URL{Scheme: "http", Host: ln.Addr().String(), Path: "/", Fragment: srv.Token()}
	if ready != nil {
		ready(u.String())
	}

	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
