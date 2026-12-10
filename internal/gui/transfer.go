/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package gui

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/leoemaxie/molt/internal/peer"
	"github.com/leoemaxie/molt/pkg/manifest"
)

// shareState is the running share server. It is tracked separately from jobs
// because it stays up until stopped, while the other computer fetches.
type shareState struct {
	cancel context.CancelFunc
	done   chan struct{}
	view   shareView
}

type shareView struct {
	Running   bool             `json:"running"`
	Code      string           `json:"code,omitempty"`
	Port      int              `json:"port,omitempty"`
	Addresses []string         `json:"addresses,omitempty"`
	Shares    []manifest.Share `json:"shares,omitempty"`
}

func (s *Server) shareView() shareView {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.share == nil {
		return shareView{}
	}

	return s.share.view
}

func (s *Server) handleShareStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.shareView())
}

func (s *Server) handleShareStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bundle string   `json:"bundle"`
		Only   []string `json:"only"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	if v := s.shareView(); v.Running {
		writeJSON(w, http.StatusOK, v)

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

	m, _, err := loadManifest(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	shares := peer.SharesFromManifest(m, home, req.Only)
	host, _ := os.Hostname()

	srv, err := peer.NewServer(peer.ServerOptions{Name: host, Version: s.cfg.Version, Shares: shares, Bundle: dir, DiscoveryPort: peer.DiscoveryPort})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	ln, err := net.Listen("tcp", ":0") //nolint:gosec // G102: sharing on the local network is the purpose of this listener
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	port := ln.Addr().(*net.TCPAddr).Port

	v := shareView{Running: true, Code: srv.Code(), Port: port}
	for _, ip := range peer.LANAddresses() {
		v.Addresses = append(v.Addresses, net.JoinHostPort(ip, strconv.Itoa(port)))
	}

	for _, sh := range m.Shares {
		for _, x := range shares {
			if x.Name == sh.Name {
				v.Shares = append(v.Shares, sh)
			}
		}
	}

	ctx, cancel := context.WithCancel(s.ctx)
	st := &shareState{cancel: cancel, done: make(chan struct{}), view: v}

	s.mu.Lock()
	s.share = st
	s.mu.Unlock()

	go func() {
		defer close(st.done)

		_ = srv.Serve(ctx, ln)

		cancel()
		s.mu.Lock()
		if s.share == st {
			s.share = nil // the server ended, for example after too many wrong codes
		}
		s.mu.Unlock()
	}()

	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleShareStop(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	st := s.share
	s.mu.Unlock()

	if st != nil {
		st.cancel()

		select {
		case <-st.done:
		case <-time.After(5 * time.Second):
		}
	}

	writeJSON(w, http.StatusOK, shareView{})
}

type pullReq struct {
	Bundle  string   `json:"bundle"` // where the bundle goes; default is the usual bundle folder
	Address string   `json:"address"`
	Code    string   `json:"code"`
	Shares  []string `json:"shares"`
	DryRun  bool     `json:"dry_run"`
}

type pullOffer struct {
	peer.ShareInfo
	Dest  string `json:"dest,omitempty"`
	Error string `json:"error,omitempty"` // why this share cannot be fetched here
}

func (s *Server) handlePullList(w http.ResponseWriter, r *http.Request) {
	var req pullReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	c, err := peer.Dial(req.Address, req.Code)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	info, err := c.Info(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, friendlyPeerError(err))

		return
	}

	home, _ := os.UserHomeDir()
	offers := []pullOffer{}

	for _, sh := range info.Shares {
		o := pullOffer{ShareInfo: sh}
		if sh.Name == peer.BundleShare {
			o.Dest = s.bundleDest(req.Bundle)
		} else if o.Dest, err = peer.ResolveShareDest(home, sh, info.OS, runtime.GOOS, s.localShares(ctx)); err != nil {
			o.Dest, o.Error = "", err.Error()
		}

		offers = append(offers, o)
	}

	writeJSON(w, http.StatusOK, map[string]any{"name": info.Name, "os": info.OS, "shares": offers})
}

func friendlyPeerError(err error) string { return peer.Explain(err) }

func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	var req pullReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	c, err := peer.Dial(req.Address, req.Code)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())

		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())

		return
	}

	j, ok := s.start("pull", func(ctx context.Context, j *job) (any, error) {
		defer c.Close()

		info, err := c.Info(ctx)
		if err != nil {
			return nil, errors.New(friendlyPeerError(err))
		}

		var (
			results []map[string]any
			mu      sync.Mutex
		)

		for _, sh := range info.Shares {
			if len(req.Shares) > 0 && !contains(req.Shares, sh.Name) {
				continue
			}

			var (
				dest string
				err  error
			)

			if sh.Name == peer.BundleShare {
				dest = s.bundleDest(req.Bundle)
			} else {
				dest, err = peer.ResolveShareDest(home, sh, info.OS, runtime.GOOS, s.localShares(ctx))
			}

			if err != nil {
				results = append(results, map[string]any{"share": sh.Name, "error": err.Error()})

				continue
			}

			var last time.Time

			j.add(map[string]any{"kind": "pull.started", "share": sh.Name, "files": sh.Files, "bytes": sh.Bytes})

			res, err := peer.Pull(ctx, c, peer.PullOptions{Share: sh.Name, Dest: dest, DryRun: req.DryRun,
				Progress: func(p peer.Progress) {
					mu.Lock()
					defer mu.Unlock()

					if time.Since(last) < 300*time.Millisecond && p.FilesDone < p.Files {
						return
					}

					last = time.Now()

					j.add(map[string]any{"kind": "pull.progress", "share": sh.Name, "files": p.Files, "files_done": p.FilesDone, "bytes": p.Bytes, "bytes_done": p.BytesDone})
				}})
			if err != nil {
				return nil, err
			}

			results = append(results, map[string]any{"share": sh.Name, "dest": dest, "fetched": res.Fetched, "skipped": res.Skipped, "bytes": res.Bytes, "failures": res.Failures})
		}

		return map[string]any{"from": info.Name, "results": results, "dry_run": req.DryRun}, nil
	})
	if !ok {
		c.Close()
		writeErr(w, http.StatusConflict, "another job is running")

		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"id": j.id})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}

	return false
}

// bundleDest is where a pulled bundle goes.
func (s *Server) bundleDest(requested string) string {
	if requested == "" {
		requested = s.cfg.DefaultBundle
	}

	abs, err := filepath.Abs(requested)
	if err != nil {
		return requested
	}

	dir, _ := bundlePaths(abs)

	return dir
}

func (s *Server) handlePullFind(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	found, err := peer.Discover(ctx, peer.DiscoverOptions{})
	if err != nil && len(found) == 0 {
		writeErr(w, http.StatusBadGateway, peer.Explain(err))

		return
	}

	if found == nil {
		found = []peer.Found{}
	}

	writeJSON(w, http.StatusOK, map[string]any{"found": found})
}
