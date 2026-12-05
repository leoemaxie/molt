/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Share is a folder the server offers, under a name.
type Share struct {
	Name        string
	Description string
	Dir         string
	Path        string // where it lives under the home folder, such as "~/.npm"; sent to the client
}

// ServerOptions configure a Server.
type ServerOptions struct {
	Name          string // shown to the client, usually the computer's name
	Version       string
	Shares        []Share
	DiscoveryPort int    // UDP port to answer "who is sharing?" on; 0 turns discovery off
	Bundle        string // folder of a Molt bundle to offer too, as the share BundleShare
	Log           *slog.Logger
}

// BundleShare is the reserved name of the share that carries the bundle. No
// plugin can use it, because the manifest refuses it as a share name.
const BundleShare = "bundle"

// Entry is one file in a share index.
type Entry struct {
	Path   string `json:"path"` // relative, with forward slashes
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// ShareInfo summarizes a share so a client can choose what to fetch.
type ShareInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path,omitempty"`
	Files       int    `json:"files"`
	Bytes       int64  `json:"bytes"`
}

// Info is what a client learns first.
type Info struct {
	Name     string      `json:"name"`
	Hostname string      `json:"hostname"`
	OS       string      `json:"os"`
	Version  string      `json:"version"`
	Shares   []ShareInfo `json:"shares"`
}

const (
	maxFailures  = 10 // wrong PINs before a pause
	pauseFor     = time.Minute
	abortFailure = 50 // wrong PINs before the server stops
)

// Server serves shares read only. It listens for one pairing: the PIN is
// random per session and wrong guesses are limited.
type Server struct {
	opts ServerOptions
	cert tls.Certificate
	fp   [fpBytes]byte
	pin  string
	log  *slog.Logger

	mu       sync.Mutex
	failures int
	pausedTo time.Time
	indexes  map[string]*shareIndex
	infos    map[string]ShareInfo
	hashes   map[hashKey]string
	abort    context.CancelFunc
}

type hashKey struct {
	path  string
	size  int64
	mtime int64
}

type shareIndex struct {
	once    sync.Once
	entries []Entry
	byPath  map[string]fileMeta
	err     error
}

type fileMeta struct {
	abs   string
	size  int64
	mtime time.Time
}

// NewServer creates a server with a fresh certificate and PIN.
func NewServer(opts ServerOptions) (*Server, error) {
	cert, fp, err := newCertificate()
	if err != nil {
		return nil, err
	}

	pin, err := newPIN()
	if err != nil {
		return nil, err
	}

	for _, s := range opts.Shares {
		if s.Name == "" || strings.ContainsAny(s.Name, "/\\ ") {
			return nil, errors.New("share names must be set and have no spaces or slashes")
		}
	}

	if opts.Bundle != "" {
		opts.Shares = append(slices.Clone(opts.Shares), Share{Name: BundleShare, Description: "Molt bundle: the list of what to install, and captured settings", Dir: opts.Bundle})
	}

	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	return &Server{opts: opts, cert: cert, fp: fp, pin: pin, log: log,
		indexes: map[string]*shareIndex{}, infos: map[string]ShareInfo{}, hashes: map[hashKey]string{}}, nil
}

// Code returns the pairing code to display to the user.
func (s *Server) Code() string { return formatCode(s.fp, s.pin) }

// Serve answers requests on ln over TLS until ctx ends. It stops by itself
// after too many wrong PINs.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	s.abort = cancel
	if s.opts.DiscoveryPort > 0 {
		if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
			go func() {
				if err := announce(ctx, s.opts.DiscoveryPort, s.opts.Name, tcp.Port); err != nil {
					s.log.Info("discovery is off", "reason", err)
				}
			}()
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", s.handleInfo)
	mux.HandleFunc("GET /v1/index/{share}", s.handleIndex)
	mux.HandleFunc("GET /v1/file/{share}/{path...}", s.handleFile)
	hs := &http.Server{
		Handler:           s.auth(mux),
		ReadHeaderTimeout: 15 * time.Second,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS13},
	}

	go func() {
		<-ctx.Done()

		sh, c := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer c()

		_ = hs.Shutdown(sh)
	}()

	if err := hs.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

// auth checks the PIN on every request and limits wrong guesses.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if time.Now().Before(s.pausedTo) {
			s.mu.Unlock()
			http.Error(w, "too many wrong codes; wait a minute", http.StatusTooManyRequests)

			return
		}
		s.mu.Unlock()

		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.pin)) != 1 {
			s.mu.Lock()

			s.failures++
			if s.failures%maxFailures == 0 {
				s.pausedTo = time.Now().Add(pauseFor)
			}

			abort := s.failures >= abortFailure
			s.mu.Unlock()
			s.log.Warn("wrong pairing code", "from", r.RemoteAddr)

			if abort && s.abort != nil {
				s.abort()
			}

			http.Error(w, "wrong pairing code", http.StatusUnauthorized)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) share(name string) (Share, bool) {
	i := slices.IndexFunc(s.opts.Shares, func(x Share) bool { return x.Name == name })
	if i < 0 {
		return Share{}, false
	}

	return s.opts.Shares[i], true
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	host, _ := os.Hostname()

	info := Info{Name: s.opts.Name, Hostname: host, OS: runtime.GOOS, Version: s.opts.Version, Shares: []ShareInfo{}}
	for _, sh := range s.opts.Shares {
		s.mu.Lock()
		si, ok := s.infos[sh.Name]
		s.mu.Unlock()

		if !ok {
			files, bytes, _ := Measure(sh.Dir)
			si = ShareInfo{Name: sh.Name, Description: sh.Description, Path: sh.Path, Files: files, Bytes: bytes}

			s.mu.Lock()
			s.infos[sh.Name] = si
			s.mu.Unlock()
		}

		info.Shares = append(info.Shares, si)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// index builds, once, the list of files in a share with their SHA-256.
func (s *Server) index(ctx context.Context, sh Share) (*shareIndex, error) {
	s.mu.Lock()

	ix, ok := s.indexes[sh.Name]
	if !ok {
		ix = &shareIndex{}
		s.indexes[sh.Name] = ix
	}
	s.mu.Unlock()
	ix.once.Do(func() { ix.entries, ix.byPath, ix.err = s.buildIndex(ctx, sh) })

	if ix.err != nil {
		s.mu.Lock()
		delete(s.indexes, sh.Name) // let the next request try again
		s.mu.Unlock()
	}

	return ix, ix.err
}

func (s *Server) buildIndex(ctx context.Context, sh Share) ([]Entry, map[string]fileMeta, error) {
	type job struct {
		rel  string
		meta fileMeta
	}

	var jobs []job

	err := filepath.WalkDir(sh.Dir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if os.IsPermission(werr) {
				return nil
			}

			return werr
		}

		if !d.Type().IsRegular() || strings.HasSuffix(d.Name(), ".molt-part") {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // a file that vanished is not offered
		}

		rel, err := filepath.Rel(sh.Dir, p)
		if err != nil {
			return err
		}

		jobs = append(jobs, job{filepath.ToSlash(rel), fileMeta{abs: p, size: info.Size(), mtime: info.ModTime()}})

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	entries := make([]Entry, len(jobs))

	var wg sync.WaitGroup

	work := make(chan int)
	errs := make(chan error, 1)

	for w := 0; w < max(2, runtime.NumCPU()); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for i := range work {
				j := jobs[i]

				sum, err := s.hashFile(ctx, j.meta)
				if err != nil {
					select {
					case errs <- err:
					default:
					}

					continue
				}

				entries[i] = Entry{Path: j.rel, Size: j.meta.size, SHA256: sum}
			}
		}()
	}

loop:
	for i := range jobs {
		select {
		case work <- i:
		case <-ctx.Done():
			break loop
		}
	}

	close(work)
	wg.Wait()

	select {
	case err := <-errs:
		return nil, nil, err
	default:
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })

	by := make(map[string]fileMeta, len(jobs))
	for _, j := range jobs {
		by[j.rel] = j.meta
	}

	return entries, by, nil
}

func (s *Server) hashFile(ctx context.Context, m fileMeta) (string, error) {
	key := hashKey{m.abs, m.size, m.mtime.UnixNano()}

	s.mu.Lock()
	sum, ok := s.hashes[key]
	s.mu.Unlock()

	if ok {
		return sum, nil
	}

	f, err := os.Open(m.abs)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, &ctxReader{ctx: ctx, r: f}); err != nil {
		return "", err
	}

	sum = hex.EncodeToString(h.Sum(nil))

	s.mu.Lock()
	s.hashes[key] = sum
	s.mu.Unlock()

	return sum, nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}

	return c.r.Read(p)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.share(r.PathValue("share"))
	if !ok {
		http.NotFound(w, r)

		return
	}

	ix, err := s.index(r.Context(), sh)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	bw := bufio.NewWriter(w)

	enc := json.NewEncoder(bw)
	for _, e := range ix.entries {
		if err := enc.Encode(e); err != nil {
			return
		}
	}

	_ = bw.Flush()
}

// handleFile serves only files that are in the index, looked up by exact
// name, so no request can reach anything else on the disk.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.share(r.PathValue("share"))
	if !ok {
		http.NotFound(w, r)

		return
	}

	ix, err := s.index(r.Context(), sh)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	meta, ok := ix.byPath[r.PathValue("path")]
	if !ok {
		http.NotFound(w, r)

		return
	}

	f, err := os.Open(meta.abs)
	if err != nil {
		http.NotFound(w, r)

		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.Size() != meta.size || !info.ModTime().Equal(meta.mtime) {
		http.Error(w, "file changed after it was indexed; pull again", http.StatusConflict)

		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
