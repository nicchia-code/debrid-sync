package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Item describes a single file to download.
type Item struct {
	URL          string
	Filename     string
	ExpectedSize int64
}

// Result describes the outcome of a single file download.
type Result struct {
	Filename string `json:"filename"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Skipped  bool   `json:"skipped"`
}

// ProgressEvent reports download progress for a file.
type ProgressEvent struct {
	Filename   string
	Downloaded int64
	Total      int64
	Done       bool
	Skipped    bool
}

// Options configures DownloadAll.
type Options struct {
	OutputDir   string
	Concurrency int
	Overwrite   bool
	HTTPClient  *http.Client
	OnProgress  func(ProgressEvent)
}

// DownloadAll downloads all items concurrently (bounded by Concurrency) using
// atomic .part files with HTTP Range resume support and size verification.
// Results are returned in the exact deterministic order of items.
func DownloadAll(ctx context.Context, items []Item, opts Options) ([]Result, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if opts.OutputDir == "" {
		opts.OutputDir = "."
	}
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create output directory %q: %w", opts.OutputDir, err)
	}

	concurrency := opts.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > len(items) {
		concurrency = len(items)
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	results := make([]Result, len(items))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type job struct {
		index int
		item  Item
	}
	jobs := make(chan job)
	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				res, err := downloadOne(ctx, httpClient, j.item, opts)
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				results[j.index] = res
			}
		}()
	}

enqueueLoop:
	for i, it := range items {
		select {
		case <-ctx.Done():
			break enqueueLoop
		case jobs <- job{index: i, item: it}:
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func downloadOne(ctx context.Context, client *http.Client, item Item, opts Options) (Result, error) {
	safeName := sanitizeFilename(item.Filename)
	if safeName == "" {
		return Result{}, errors.New("download item has empty filename")
	}

	destPath := filepath.Join(opts.OutputDir, safeName)
	partPath := destPath + ".part"

	if !opts.Overwrite {
		if info, err := os.Stat(destPath); err == nil && !info.IsDir() {
			if item.ExpectedSize <= 0 || info.Size() == item.ExpectedSize {
				emitProgress(opts.OnProgress, ProgressEvent{
					Filename:   safeName,
					Downloaded: info.Size(),
					Total:      info.Size(),
					Done:       true,
					Skipped:    true,
				})
				return Result{
					Filename: safeName,
					Path:     destPath,
					Bytes:    info.Size(),
					Skipped:  true,
				}, nil
			}
		}
	} else {
		_ = os.Remove(partPath)
	}

	var offset int64
	if info, err := os.Stat(partPath); err == nil && !info.IsDir() {
		offset = info.Size()
		if item.ExpectedSize > 0 && offset > item.ExpectedSize {
			_ = os.Remove(partPath)
			offset = 0
		}
	}

	// If .part already has the exact expected size, promote it directly.
	if item.ExpectedSize > 0 && offset == item.ExpectedSize {
		if err := os.Rename(partPath, destPath); err != nil {
			return Result{}, fmt.Errorf("failed finalizing %q: %w", safeName, err)
		}
		emitProgress(opts.OnProgress, ProgressEvent{
			Filename:   safeName,
			Downloaded: offset,
			Total:      offset,
			Done:       true,
		})
		return Result{
			Filename: safeName,
			Path:     destPath,
			Bytes:    offset,
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return Result{}, fmt.Errorf("invalid download URL for %q: %w", safeName, err)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("failed downloading %q: %w", safeName, err)
	}
	defer resp.Body.Close()

	var (
		fileFlags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		totalSize = item.ExpectedSize
		written   int64
	)

	switch resp.StatusCode {
	case http.StatusOK:
		// Server sent the full file; restart from 0.
		offset = 0
		if resp.ContentLength > 0 && totalSize <= 0 {
			totalSize = resp.ContentLength
		}
	case http.StatusPartialContent:
		if offset == 0 {
			return Result{}, fmt.Errorf("unexpected 206 Partial Content without Range request for %q", safeName)
		}
		fileFlags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		written = offset
		if totalSize <= 0 {
			if parsed := parseContentRangeTotal(resp.Header.Get("Content-Range")); parsed > 0 {
				totalSize = parsed
			} else if resp.ContentLength > 0 {
				totalSize = offset + resp.ContentLength
			}
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if item.ExpectedSize > 0 && offset == item.ExpectedSize {
			if err := os.Rename(partPath, destPath); err != nil {
				return Result{}, fmt.Errorf("failed finalizing %q: %w", safeName, err)
			}
			return Result{Filename: safeName, Path: destPath, Bytes: offset}, nil
		}
		return Result{}, fmt.Errorf("server returned HTTP 416 for %q at offset %d", safeName, offset)
	default:
		return Result{}, fmt.Errorf("download of %q failed with HTTP %d", safeName, resp.StatusCode)
	}

	f, err := os.OpenFile(partPath, fileFlags, 0o644)
	if err != nil {
		return Result{}, fmt.Errorf("failed opening %q: %w", partPath, err)
	}

	buf := make([]byte, 64*1024)
	lastEmit := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				f.Close()
				return Result{}, fmt.Errorf("failed writing %q: %w", partPath, wErr)
			}
			written += int64(n)
			if opts.OnProgress != nil && time.Since(lastEmit) >= 250*time.Millisecond {
				emitProgress(opts.OnProgress, ProgressEvent{
					Filename:   safeName,
					Downloaded: written,
					Total:      totalSize,
				})
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close()
			return Result{}, fmt.Errorf("stream interrupted while downloading %q: %w", safeName, readErr)
		}
	}

	if err := f.Sync(); err != nil {
		f.Close()
		return Result{}, fmt.Errorf("failed syncing %q: %w", partPath, err)
	}
	if err := f.Close(); err != nil {
		return Result{}, fmt.Errorf("failed closing %q: %w", partPath, err)
	}

	if totalSize > 0 && written != totalSize {
		return Result{}, fmt.Errorf("size mismatch for %q: got %d bytes, expected %d bytes", safeName, written, totalSize)
	}

	if err := os.Rename(partPath, destPath); err != nil {
		return Result{}, fmt.Errorf("failed moving %q to %q: %w", partPath, destPath, err)
	}

	emitProgress(opts.OnProgress, ProgressEvent{
		Filename:   safeName,
		Downloaded: written,
		Total:      written,
		Done:       true,
	})

	return Result{
		Filename: safeName,
		Path:     destPath,
		Bytes:    written,
	}, nil
}

func sanitizeFilename(name string) string {
	// Normalize Windows-style separators as well before taking Base.
	cleaned := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	base := filepath.Base(cleaned)
	if base == "." || base == "/" || base == ".." {
		return ""
	}
	return base
}

func parseContentRangeTotal(hdr string) int64 {
	// Format: "bytes 100-199/200"
	idx := strings.LastIndex(hdr, "/")
	if idx < 0 || idx+1 >= len(hdr) {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(hdr[idx+1:]), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func emitProgress(cb func(ProgressEvent), ev ProgressEvent) {
	if cb != nil {
		cb(ev)
	}
}
