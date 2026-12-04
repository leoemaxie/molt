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
	"strings"
	"time"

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
// whatever the plugin wrote, and artifacts are dropped: only built-in
// plugins may capture files into a bundle.
func (p *Plugin) Collect(ctx context.Context, env *plugin.Env) ([]manifest.Item, error) {
	resp, err := p.call(ctx, request(env, pluginapi.MethodCollect))
	if err != nil {
		return nil, err
	}

	for i := range resp.Items {
		resp.Items[i].Plugin = p.info.Name
		resp.Items[i].Artifact = nil
	}

	return resp.Items, nil
}

// Plan implements plugin.Planner.
func (p *Plugin) Plan(ctx context.Context, env *plugin.Env, items []manifest.Item) ([]pluginapi.Action, error) {
	req := request(env, pluginapi.MethodPlan)
	req.Items = items

	resp, err := p.call(ctx, req)
	if err != nil {
		return nil, err
	}

	for i := range resp.Actions {
		resp.Actions[i].Plugin = p.info.Name
		if resp.Actions[i].Type == pluginapi.ActionCopy {
			// Executable plugins cannot capture files, so they cannot copy them either.
			resp.Actions[i].Type, resp.Actions[i].Status = pluginapi.ActionManual, pluginapi.StatusManual
			resp.Actions[i].Reason = "executable plugins cannot copy files in API 1"
		}
	}

	return resp.Actions, nil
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
