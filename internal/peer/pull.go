/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// PullOptions control one pull of a share.
type PullOptions struct {
	Share    string
	Dest     string // folder to fill
	DryRun   bool
	Workers  int
	Progress func(Progress) // called from several goroutines; must be safe
}

// Progress reports how far a pull has come.
type Progress struct {
	Files, FilesDone int
	Bytes, BytesDone int64
	Current          string
}

// Failure is one file that could not be fetched.
type Failure struct {
	Path string `json:"path"`
	Err  string `json:"error"`
}

// PullResult says what a pull did.
type PullResult struct {
	Share    string    `json:"share"`
	Fetched  int       `json:"fetched"`
	Skipped  int       `json:"skipped"`
	Bytes    int64     `json:"bytes"`
	Failures []Failure `json:"failures"`
}

// safeJoin maps a server supplied relative path to a path under dest, and
// refuses anything that could land elsewhere.
func safeJoin(dest, rel string) (string, error) {
	if rel == "" || strings.ContainsAny(rel, "\\:\x00") || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("unsafe path %q", rel)
	}

	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("unsafe path %q", rel)
	}

	return filepath.Join(dest, local), nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// Pull fetches the files of a share that are missing or different. Files
// are checked by SHA-256 before they are put in place, and an interrupted
// pull resumes where it stopped.
func Pull(ctx context.Context, c *Client, opts PullOptions) (PullResult, error) {
	res := PullResult{Share: opts.Share, Failures: []Failure{}}

	entries, err := c.Index(ctx, opts.Share)
	if err != nil {
		return res, err
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = min(4, max(2, runtime.NumCPU()))
	}

	var total int64
	for _, e := range entries {
		total += e.Size
	}

	var (
		mu        sync.Mutex
		filesDone atomic.Int64
		bytesDone atomic.Int64
	)

	report := func(cur string) {
		if opts.Progress != nil {
			opts.Progress(Progress{Files: len(entries), FilesDone: int(filesDone.Load()),
				Bytes: total, BytesDone: bytesDone.Load(), Current: cur})
		}
	}
	work := make(chan Entry)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for e := range work {
				target, err := safeJoin(opts.Dest, e.Path)

				var fetched bool
				if err == nil {
					fetched, err = pullOne(ctx, c, opts, e, target, func(n int64) {
						bytesDone.Add(n)
						report(e.Path)
					})
				}

				mu.Lock()
				switch {
				case err != nil:
					res.Failures = append(res.Failures, Failure{Path: e.Path, Err: err.Error()})
				case fetched:
					res.Fetched++
					res.Bytes += e.Size
				default:
					res.Skipped++
				}
				mu.Unlock()
				filesDone.Add(1)
				report(e.Path)
			}
		}()
	}

loop:
	for _, e := range entries {
		select {
		case work <- e:
		case <-ctx.Done():
			break loop
		}
	}

	close(work)
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return res, err
	}

	return res, nil
}

// pullOne returns true when the file had to be fetched (or would be, in a
// dry run).
func pullOne(ctx context.Context, c *Client, opts PullOptions, e Entry, target string, add func(int64)) (bool, error) {
	if info, err := os.Stat(target); err == nil && info.Mode().IsRegular() && info.Size() == e.Size {
		if sum, err := fileSHA(target); err == nil && sum == e.SHA256 {
			add(e.Size)

			return false, nil
		}
	}

	if opts.DryRun {
		return true, nil
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return false, err
	}

	part := target + ".molt-part"

	var lastErr error

	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			_ = os.Remove(part) // start clean after a mismatch
		}

		lastErr = download(ctx, c, opts.Share, e, part, add)
		if lastErr == nil {
			return true, os.Rename(part, target)
		}

		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		var mm *mismatchError
		if !errors.As(lastErr, &mm) {
			return false, lastErr
		}
	}

	return false, lastErr
}

type mismatchError struct{ path string }

func (m *mismatchError) Error() string { return "checksum mismatch for " + m.path }

func download(ctx context.Context, c *Client, share string, e Entry, part string, add func(int64)) error {
	var offset int64

	if info, err := os.Stat(part); err == nil {
		if info.Size() <= e.Size {
			offset = info.Size()
		} else {
			_ = os.Remove(part)
		}
	}

	if offset < e.Size {
		body, ranged, err := c.open(ctx, share, e.Path, offset)
		if err != nil {
			return err
		}
		defer body.Close()

		flags := os.O_CREATE | os.O_WRONLY
		if offset > 0 && ranged {
			flags |= os.O_APPEND

			add(offset)
		} else {
			flags |= os.O_TRUNC
			offset = 0
		}

		f, err := os.OpenFile(part, flags, 0o600)
		if err != nil {
			return err
		}

		n, err := io.Copy(f, &countReader{r: body, add: add})
		cerr := f.Close()

		if err != nil {
			return err
		}

		if cerr != nil {
			return cerr
		}

		if offset+n != e.Size {
			return fmt.Errorf("short download of %s", e.Path)
		}
	}

	sum, err := fileSHA(part)
	if err != nil {
		return err
	}

	if sum != e.SHA256 {
		return &mismatchError{path: e.Path}
	}

	return nil
}

type countReader struct {
	r   io.Reader
	add func(int64)
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.add(int64(n))
	}

	return n, err
}
