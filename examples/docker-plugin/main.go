/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Command molt-plugin-docker is an example executable plugin. It lists
// Docker images on the old machine and pulls them on the new one.
//
// Build it, name the binary molt-plugin-docker (molt-plugin-docker.exe on
// Windows) and drop it into a Molt plugin directory:
//
//	go build -o ~/.config/molt/plugins/molt-plugin-docker ./examples/docker-plugin
//	molt plugins test ~/.config/molt/plugins/molt-plugin-docker
//
// Any language works: a plugin only has to read one JSON request on standard
// input and write one JSON response on standard output.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type docker struct{}

func (docker) Info() pluginapi.Info {
	return pluginapi.Info{
		Name:        "docker",
		Version:     "0.1.0",
		Description: "Docker images, pulled again on the new machine",
		Priority:    80,
	}
}

func (docker) Detect(context.Context, pluginapi.Request) (bool, error) { //nolint:unparam // fixed by the plugin interface
	_, err := exec.LookPath("docker")

	return err == nil, nil
}

func images(ctx context.Context) (map[string]bool, []string, error) {
	out, err := exec.CommandContext(ctx, "docker", "image", "ls", "--format", "{{.Repository}}:{{.Tag}}").Output()

	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil, nil, fmt.Errorf("docker image ls: %s", strings.TrimSpace(string(ee.Stderr)))
	}

	if err != nil {
		return nil, nil, err
	}

	set := map[string]bool{}

	var order []string

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		ref := strings.TrimSpace(sc.Text())
		if ref == "" || strings.Contains(ref, "<none>") || set[ref] {
			continue
		}

		set[ref] = true
		order = append(order, ref)
	}

	return set, order, sc.Err()
}

func (docker) Collect(ctx context.Context, _ pluginapi.Request) ([]manifest.Item, error) {
	_, refs, err := images(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]manifest.Item, 0, len(refs))
	for _, ref := range refs {
		items = append(items, manifest.Item{
			ID:   manifest.ItemID(manifest.KindTool, "docker", ref),
			Kind: manifest.KindTool, Name: ref, Plugin: "docker",
			// Images are large; let the user opt in.
			Include: false, Note: "Set include = true to pull this image on the new machine.",
		})
	}

	return items, nil
}

// Plan proposes actions only. Molt runs them after the user approves.
func (docker) Plan(ctx context.Context, req pluginapi.Request) ([]pluginapi.Action, error) { //nolint:unparam // fixed by the plugin interface
	have, _, _ := images(ctx)

	out := make([]pluginapi.Action, 0, len(req.Items))
	for _, it := range req.Items {
		a := pluginapi.Action{
			ItemID: it.ID, Type: pluginapi.ActionExec, Status: pluginapi.StatusPending,
			Description: "Pull Docker image " + it.Name,
			Command:     []string{"docker", "pull", it.Name},
			Requires:    []string{"docker"},
		}
		if have[it.Name] {
			a.Status, a.Reason = pluginapi.StatusSatisfied, "image already present"
		}

		out = append(out, a)
	}

	return out, nil
}

func main() { pluginapi.Serve(docker{}) }
