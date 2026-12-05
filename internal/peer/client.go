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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to a Server it has been paired with by a code.
type Client struct {
	base string
	pin  string
	http *http.Client
}

// Dial prepares a client for addr (host:port) using the pairing code. The
// server certificate is accepted only if it matches the code.
func Dial(addr, pairing string) (*Client, error) {
	c, err := parseCode(pairing)
	if err != nil {
		return nil, err
	}

	tr := &http.Transport{
		TLSClientConfig:       pinnedTLS(c.fp),
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost:   8,
	}

	return &Client{
		base: "https://" + addr,
		pin:  c.pin,
		http: &http.Client{Transport: tr},
	}, nil
}

// Close releases idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// ErrWrongCode means the server refused the PIN part of the code.
var ErrWrongCode = errors.New("the server did not accept the pairing code")

func (c *Client) get(ctx context.Context, path string, header map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.pin)

	for k, v := range header {
		req.Header.Set(k, v)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		_ = resp.Body.Close()

		return nil, ErrWrongCode
	case resp.StatusCode == http.StatusTooManyRequests:
		_ = resp.Body.Close()

		return nil, errors.New("the server is pausing after wrong codes; wait a minute and try again")
	case resp.StatusCode >= 300:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()

		return nil, fmt.Errorf("server answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	return resp, nil
}

// Info asks what the server offers.
func (c *Client) Info(ctx context.Context) (Info, error) {
	resp, err := c.get(ctx, "/v1/info", nil)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()

	var info Info
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return Info{}, fmt.Errorf("read server info: %w", err)
	}

	return info, nil
}

// Index lists the files of one share.
func (c *Client) Index(ctx context.Context, share string) ([]Entry, error) {
	resp, err := c.get(ctx, "/v1/index/"+url.PathEscape(share), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out []Entry

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)

	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("read index: %w", err)
		}

		out = append(out, e)
	}

	return out, sc.Err()
}

// open starts a download of one file from offset. The returned flag tells
// whether the server honored the offset.
func (c *Client) open(ctx context.Context, share, rel string, offset int64) (io.ReadCloser, bool, error) {
	segs := strings.Split(rel, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}

	var h map[string]string
	if offset > 0 {
		h = map[string]string{"Range": fmt.Sprintf("bytes=%d-", offset)}
	}

	resp, err := c.get(ctx, "/v1/file/"+url.PathEscape(share)+"/"+strings.Join(segs, "/"), h)
	if err != nil {
		return nil, false, err
	}

	return resp.Body, resp.StatusCode == http.StatusPartialContent, nil
}
