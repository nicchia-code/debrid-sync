package downloader

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadAllAndSkipExisting(t *testing.T) {
	payload1 := bytes.Repeat([]byte("A"), 128*1024)
	payload2 := bytes.Repeat([]byte("B"), 64*1024)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/f1":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload1)))
			_, _ = w.Write(payload1)
		case "/f2":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload2)))
			_, _ = w.Write(payload2)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	outDir := t.TempDir()
	items := []Item{
		{URL: srv.URL + "/f1", Filename: "../unsafe/file1.bin", ExpectedSize: int64(len(payload1))},
		{URL: srv.URL + "/f2", Filename: "file2.bin", ExpectedSize: int64(len(payload2))},
	}

	res, err := DownloadAll(context.Background(), items, Options{
		OutputDir:   outDir,
		Concurrency: 2,
		HTTPClient:  srv.Client(),
	})
	if err != nil {
		t.Fatalf("DownloadAll failed: %v", err)
	}
	if len(res) != 2 || res[0].Filename != "file1.bin" || res[1].Filename != "file2.bin" {
		t.Fatalf("unexpected results: %+v", res)
	}
	if res[0].Skipped || res[1].Skipped {
		t.Fatalf("expected non-skipped downloads on first run")
	}

	got1, err := os.ReadFile(filepath.Join(outDir, "file1.bin"))
	if err != nil || !bytes.Equal(got1, payload1) {
		t.Fatalf("file1 content mismatch: err=%v", err)
	}

	// Second run without Overwrite should deterministically skip both files.
	res2, err := DownloadAll(context.Background(), items, Options{
		OutputDir:   outDir,
		Concurrency: 2,
		HTTPClient:  srv.Client(),
	})
	if err != nil {
		t.Fatalf("second DownloadAll failed: %v", err)
	}
	if !res2[0].Skipped || !res2[1].Skipped {
		t.Fatalf("expected skipped on second run, got %+v", res2)
	}
}

func TestDownloadResumeFromPart(t *testing.T) {
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	var sawRange string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawRange = r.Header.Get("Range")
		if sawRange == "bytes=10-" {
			rest := payload[10:]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 10-%d/%d", len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(rest)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(rest)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	partPath := filepath.Join(outDir, "resumed.bin.part")
	if err := os.WriteFile(partPath, payload[:10], 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := DownloadAll(context.Background(), []Item{
		{URL: srv.URL + "/resumed", Filename: "resumed.bin", ExpectedSize: int64(len(payload))},
	}, Options{
		OutputDir:  outDir,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if sawRange != "bytes=10-" {
		t.Fatalf("expected Range header 'bytes=10-', got %q", sawRange)
	}
	if len(res) != 1 || res[0].Bytes != int64(len(payload)) {
		t.Fatalf("unexpected result: %+v", res)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "resumed.bin"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("resumed content mismatch: got %q, want %q", string(got), string(payload))
	}
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("expected .part file to be removed after rename")
	}
}
