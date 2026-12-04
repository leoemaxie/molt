/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package pluginapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/leoemaxie/molt/pkg/manifest"
)

// Handler is implemented by an executable plugin written in Go. Implement
// any of Detector, Collector (or CaptureCollector), Planner, Doctor and
// Sharer to add capabilities.
type Handler interface {
	Info() Info
}

// Detector reports whether the plugin is relevant on this machine.
type Detector interface {
	Detect(ctx context.Context, req Request) (bool, error)
}

// Collector returns the items found on this machine.
type Collector interface {
	Collect(ctx context.Context, req Request) ([]manifest.Item, error)
}

// CaptureCollector is a Collector that also asks the core to copy
// configuration files into the bundle. Implement it instead of Collector.
// Plan copy actions for those items with Source set to the item's
// artifact path and Target starting with "~/".
type CaptureCollector interface {
	CollectWithCaptures(ctx context.Context, req Request) ([]manifest.Item, []Capture, error)
}

// Sharer offers folders, such as package caches, for the local network
// transfer.
type Sharer interface {
	Shares(ctx context.Context, req Request) ([]ShareSpec, error)
}

// Planner proposes actions that recreate req.Items on this machine.
type Planner interface {
	Plan(ctx context.Context, req Request) ([]Action, error)
}

// Doctor reports findings.
type Doctor interface {
	Doctor(ctx context.Context, req Request) ([]Finding, error)
}

// Serve runs h as an executable plugin using os.Args, standard input and
// standard output, then exits. Call it from main.
func Serve(h Handler) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := Run(ctx, os.Args[1:], os.Stdin, os.Stdout, h)

	stop()
	os.Exit(code)
}

// Run handles one protocol request and returns the process exit code. It is
// separate from Serve so plugins can be tested without a subprocess.
func Run(ctx context.Context, args []string, in io.Reader, out io.Writer, h Handler) int {
	enc := json.NewEncoder(out)

	resp, err := handle(ctx, args, in, h)
	if err != nil {
		resp = Response{API: APIVersion, Error: err.Error()}
	}

	if encErr := enc.Encode(resp); encErr != nil {
		fmt.Fprintln(os.Stderr, encErr)

		return 1
	}

	if err != nil {
		return 1
	}

	return 0
}

func handle(ctx context.Context, args []string, in io.Reader, h Handler) (Response, error) {
	if len(args) != 1 {
		return Response{}, errors.New("usage: <plugin> describe|detect|collect|plan|doctor|shares")
	}

	method := args[0]
	resp := Response{API: APIVersion}

	if method == MethodDescribe {
		info := h.Info()
		info.API = APIVersion
		info.Capabilities = capabilities(h)
		resp.Info = &info

		return resp, nil
	}

	var req Request
	if err := json.NewDecoder(in).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		return resp, fmt.Errorf("decode request: %w", err)
	}

	if req.API != 0 && req.API != APIVersion {
		return resp, fmt.Errorf("plugin speaks API %d, core sent %d", APIVersion, req.API)
	}

	var err error

	switch method {
	case MethodDetect:
		d, ok := h.(Detector)
		if !ok {
			return resp, errors.New("detect not supported")
		}

		var found bool

		found, err = d.Detect(ctx, req)
		resp.Detected = &found
	case MethodCollect:
		if c, ok := h.(CaptureCollector); ok {
			resp.Items, resp.Captures, err = c.CollectWithCaptures(ctx, req)

			break
		}

		c, ok := h.(Collector)
		if !ok {
			return resp, errors.New("collect not supported")
		}

		resp.Items, err = c.Collect(ctx, req)
	case MethodShares:
		s, ok := h.(Sharer)
		if !ok {
			return resp, errors.New("shares not supported")
		}

		resp.Shares, err = s.Shares(ctx, req)
	case MethodPlan:
		p, ok := h.(Planner)
		if !ok {
			return resp, errors.New("plan not supported")
		}

		resp.Actions, err = p.Plan(ctx, req)
	case MethodDoctor:
		d, ok := h.(Doctor)
		if !ok {
			return resp, errors.New("doctor not supported")
		}

		resp.Findings, err = d.Doctor(ctx, req)
	default:
		return resp, fmt.Errorf("unknown method %q", method)
	}

	return resp, err
}

func capabilities(h Handler) []Capability {
	var caps []Capability
	if _, ok := h.(Detector); ok {
		caps = append(caps, CapDetect)
	}

	_, collects := h.(Collector)
	if _, captures := h.(CaptureCollector); collects || captures {
		caps = append(caps, CapCollect)
	}

	if _, ok := h.(Planner); ok {
		caps = append(caps, CapPlan)
	}

	if _, ok := h.(Doctor); ok {
		caps = append(caps, CapDoctor)
	}

	if _, ok := h.(Sharer); ok {
		caps = append(caps, CapShare)
	}

	return caps
}
