/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Package execplugin adapts an executable plugin (any language, JSON over
// standard input and output) to the core plugin interfaces.
package execplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/leoemaxie/molt/internal/fsutil"
	"github.com/leoemaxie/molt/internal/plugin"
	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

// maxOutput bounds a plugin response so a broken plugin cannot exhaust memory.
const maxOutput = 32 << 20

// Plugin is a loaded executable plugin.
type Plugin struct {
	path    string
	info    pluginapi.Info
	Timeout time.Duration
}

// Load starts the plugin with "describe" and validates its metadata.
func Load(ctx context.Context, path string) (*Plugin, error) {
	p := &Plugin{path: path, Timeout: 2 * time.Minute}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	resp, err := p.call(ctx, pluginapi.Request{API: pluginapi.APIVersion, Method: pluginapi.MethodDescribe})
	if err != nil {
		return nil, fmt.Errorf("%s: describe: %w", path, err)
	}

	if resp.Info == nil {
		return nil, fmt.Errorf("%s: describe returned no info", path)
	}

	if err := plugin.ValidateInfo(*resp.Info); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	p.info = *resp.Info

	return p, nil
}

// Info implements plugin.Plugin.
func (p *Plugin) Info() pluginapi.Info { return p.info }

// Path returns the plugin executable.
func (p *Plugin) Path() string { return p.path }

func request(env *plugin.Env, method string) pluginapi.Request {
	return pluginapi.Request{
		API:      pluginapi.APIVersion,
		Method:   method,
		Platform: pluginapi.Platform{OS: env.Platform.OS(), Arch: env.Platform.Arch(), Home: env.Home()},
	}
}

// Detect implements plugin.Detector.
func (p *Plugin) Detect(ctx context.Context, env *plugin.Env) (bool, error) {
	resp, err := p.call(ctx, request(env, pluginapi.MethodDetect))
	if err != nil {
		return false, err
	}

	return resp.Detected != nil && *resp.Detected, nil
}

// Collect implements plugin.Collector. Items are attributed to this plugin
// whatever the plugin wrote, and artifacts the plugin wrote are dropped. A
// file reaches the bundle only through a capture, which the core performs
// with the same secret checks as the core pack.
func (p *Plugin) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	resp, err := p.call(ctx, request(env, pluginapi.MethodCollect))
	if err != nil {
		return nil, err
	}

	byID := make(map[string]int, len(resp.Items))

	for i := range resp.Items {
		resp.Items[i].Plugin = p.info.Name
		resp.Items[i].Artifact = nil
		byID[resp.Items[i].ID] = i
	}

	var errs []error

	for _, c := range resp.Captures {
		i, ok := byID[c.ItemID]
		if !ok {
			errs = append(errs, fmt.Errorf("capture for unknown item %q", c.ItemID))

			continue
		}

		if err := p.capture(env, &resp.Items[i], c); err != nil {
			errs = append(errs, err)
		}
	}

	return resp.Items, errors.Join(errs...)
}

// capture copies one requested file into the bundle and attaches it to it.
// A file holding secrets turns the item into a secret reminder instead.
func (p *Plugin) capture(env *plugin.Env, it *manifest.Item, c pluginapi.Capture) error {
	rest, ok := strings.CutPrefix(c.Path, "~/")
	if !ok || rest == "" || !filepath.IsLocal(filepath.FromSlash(rest)) {
		return fmt.Errorf("capture %q: path must be a file under ~/", c.Path)
	}

	name := c.Name
	if name == "" {
		name = rest
	}

	a, err := env.Capture(p.info.Name, name, fsutil.ExpandHome(c.Path, env.Home()))

	var se *plugin.SecretsError

	switch {
	case errors.As(err, &se):
		it.Kind = manifest.KindSecret
		it.ID = manifest.ItemID(manifest.KindSecret, p.info.Name, c.Path)
		it.Note = fmt.Sprintf("Holds %d suspected secret(s), so Molt did not copy it. Move it yourself.", len(se.Matches))
		it.Attrs = map[string]string{"location": c.Path}

		return nil
	case err != nil:
		return fmt.Errorf("capture %s: %w", c.Path, err)
	}

	it.Artifact = a
	if it.Attrs == nil {
		it.Attrs = map[string]string{}
	}

	it.Attrs["target"] = c.Path

	return nil
}

// Plan implements plugin.Planner. A copy action is kept only when it copies
// the file captured for its own item to a place under the home folder;
// anything else becomes a manual step.
func (p *Plugin) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	req := request(env, pluginapi.MethodPlan)
	req.Items = items

	resp, err := p.call(ctx, req)
	if err != nil {
		return nil, err
	}

	captured := map[string]string{}

	for _, it := range items {
		if it.Artifact != nil && it.Artifact.Path != "" {
			captured[it.ID] = it.Artifact.Path
		}
	}

	for i := range resp.Actions {
		a := &resp.Actions[i]
		a.Plugin = p.info.Name

		if a.Type != pluginapi.ActionCopy {
			continue
		}

		rest, home := strings.CutPrefix(a.Target, "~/")

		switch {
		case captured[a.ItemID] == "" || captured[a.ItemID] != a.Source:
			a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, "the plugin may copy only the file captured for this item"
		case !home || rest == "" || !filepath.IsLocal(filepath.FromSlash(rest)):
			a.Type, a.Status, a.Reason = pluginapi.ActionManual, pluginapi.StatusManual, "the plugin may copy files only to a place under ~/"
		case a.Status == pluginapi.StatusPending && fsutil.SameContent(env.BundlePath(a.Source), fsutil.ExpandHome(a.Target, env.Home())):
			a.Status, a.Reason = pluginapi.StatusSatisfied, "identical file already in place"
		}
	}

	return resp.Actions, nil
}

// Shares implements plugin.Sharer.
func (p *Plugin) Shares(ctx context.Context, env *plugin.Env) ([]pluginapi.ShareSpec, error) {
	resp, err := p.call(ctx, request(env, pluginapi.MethodShares))
	if err != nil {
		return nil, err
	}

	return resp.Shares, nil
}

// Doctor implements plugin.Checker.
func (p *Plugin) Doctor(ctx context.Context, env *plugin.Env, m *manifest.Manifest) ([]pluginapi.Finding, error) {
	req := request(env, pluginapi.MethodDoctor)
	req.Manifest = m

	resp, err := p.call(ctx, req)
	if err != nil {
		return nil, err
	}

	for i := range resp.Findings {
		resp.Findings[i].Plugin = p.info.Name
	}

	return resp.Findings, nil
}

func (p *Plugin) call(ctx context.Context, req pluginapi.Request) (pluginapi.Response, error) {
	var resp pluginapi.Response

	if p.Timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, p.Timeout)
		defer cancel()
	}

	body, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}

	var (
		stdout limitedBuffer
		stderr bytes.Buffer
	)

	stdout.limit = maxOutput
	cmd := exec.CommandContext(ctx, p.path, req.Method)
	cmd.Stdin = bytes.NewReader(body)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()

	if stdout.overflow {
		return resp, errors.New("response larger than 32 MiB")
	}

	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		if runErr != nil {
			return resp, fmt.Errorf("%w: %s", runErr, strings.TrimSpace(stderr.String()))
		}

		return resp, fmt.Errorf("invalid response: %w", err)
	}

	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}

	if runErr != nil {
		return resp, runErr
	}

	if resp.API != pluginapi.APIVersion {
		return resp, fmt.Errorf("plugin answered with API %d, want %d", resp.API, pluginapi.APIVersion)
	}

	return resp, nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		b.overflow = true

		return 0, io.ErrShortWrite
	}

	return b.Buffer.Write(p)
}
