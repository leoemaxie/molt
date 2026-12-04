/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package pluginapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/leoemaxie/molt/pkg/manifest"
	"github.com/leoemaxie/molt/pkg/pluginapi"
)

type hello struct{}

func (hello) Info() pluginapi.Info {
	return pluginapi.Info{Name: "hello", Version: "1.0.0", Description: "test"}
}

func (hello) Collect(_ context.Context, req pluginapi.Request) ([]manifest.Item, error) {
	return []manifest.Item{{ID: "tool:hello:hi", Kind: manifest.KindTool, Name: "hi", Plugin: "hello", Include: true, Note: req.Platform.OS}}, nil
}

func run(t *testing.T, method, body string) (pluginapi.Response, int) {
	t.Helper()

	var out bytes.Buffer

	code := pluginapi.Run(context.Background(), []string{method}, strings.NewReader(body), &out, hello{})

	var resp pluginapi.Response
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}

	return resp, code
}

func TestDescribeListsCapabilities(t *testing.T) {
	resp, code := run(t, "describe", "")
	if code != 0 || resp.Info == nil {
		t.Fatalf("code %d, resp %+v", code, resp)
	}

	if resp.Info.API != pluginapi.APIVersion || !resp.Info.Has(pluginapi.CapCollect) || resp.Info.Has(pluginapi.CapPlan) {
		t.Errorf("info: %+v", resp.Info)
	}
}

func TestCollect(t *testing.T) {
	resp, code := run(t, "collect", `{"api":1,"method":"collect","platform":{"os":"windows"}}`)
	if code != 0 || len(resp.Items) != 1 || resp.Items[0].Note != "windows" {
		t.Fatalf("code %d, resp %+v", code, resp)
	}
}

func TestUnsupportedAndWrongAPI(t *testing.T) {
	if resp, code := run(t, "plan", `{}`); code == 0 || resp.Error == "" {
		t.Error("plan should be unsupported")
	}

	if resp, code := run(t, "collect", `{"api":7}`); code == 0 || !strings.Contains(resp.Error, "API") {
		t.Errorf("wrong API should fail, got %+v", resp)
	}
}

func TestSeverityRank(t *testing.T) {
	if pluginapi.SeverityError.Rank() <= pluginapi.SeverityWarning.Rank() || pluginapi.SeverityWarning.Rank() <= pluginapi.SeverityInfo.Rank() {
		t.Fatal("severity order")
	}
}
