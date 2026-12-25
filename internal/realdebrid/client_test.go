package realdebrid

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientLifecycle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad_token","error_code":8}`))
			return
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/torrents/addMagnet":
			if err := r.ParseForm(); err != nil || r.Form.Get("magnet") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"TOR123","uri":"https://api.real-debrid.com/rest/1.0/torrents/info/TOR123"}`))

		case r.Method == http.MethodPut && r.URL.Path == "/torrents/addTorrent":
			body, _ := io.ReadAll(r.Body)
			if len(body) == 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"TOR456","uri":"https://api.real-debrid.com/rest/1.0/torrents/info/TOR456"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/torrents/info/TOR123":
			_, _ = w.Write([]byte(`{
				"id":"TOR123",
				"filename":"Example",
				"hash":"deadbeef",
				"status":"downloaded",
				"files":[{"id":1,"path":"/video.mkv","bytes":1024,"selected":1}],
				"links":["https://real-debrid.com/d/LINK1"]
			}`))

		case r.Method == http.MethodPost && r.URL.Path == "/torrents/selectFiles/TOR123":
			_ = r.ParseForm()
			if r.Form.Get("files") != "1,2" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodPost && r.URL.Path == "/unrestrict/link":
			_ = r.ParseForm()
			if r.Form.Get("link") != "https://real-debrid.com/d/LINK1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{
				"id":"DL1",
				"filename":"video.mkv",
				"filesize":1024,
				"download":"https://download.real-debrid.com/d/DIRECT1"
			}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/torrents/delete/TOR123":
			w.WriteHeader(http.StatusNoContent)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient("test-token", WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	addMag, err := c.AddMagnet(ctx, "magnet:?xt=urn:btih:deadbeef")
	if err != nil || addMag.ID != "TOR123" {
		t.Fatalf("AddMagnet failed: %+v, err=%v", addMag, err)
	}

	addTor, err := c.AddTorrent(ctx, []byte("d4:infod4:name1:aee"))
	if err != nil || addTor.ID != "TOR456" {
		t.Fatalf("AddTorrent failed: %+v, err=%v", addTor, err)
	}

	if err := c.SelectFiles(ctx, "TOR123", []int{1, 2}); err != nil {
		t.Fatalf("SelectFiles failed: %v", err)
	}

	info, err := c.TorrentInfo(ctx, "TOR123")
	if err != nil || !info.IsDownloaded() || len(info.Links) != 1 {
		t.Fatalf("TorrentInfo failed: %+v, err=%v", info, err)
	}

	unres, err := c.UnrestrictLink(ctx, info.Links[0])
	if err != nil || unres.Download != "https://download.real-debrid.com/d/DIRECT1" {
		t.Fatalf("UnrestrictLink failed: %+v, err=%v", unres, err)
	}

	if err := c.DeleteTorrent(ctx, "TOR123"); err != nil {
		t.Fatalf("DeleteTorrent failed: %v", err)
	}
}

func TestClientRetries429(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limited","error_code":34}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"TOR_OK","status":"downloaded","links":[]}`))
	}))
	defer srv.Close()

	c, err := NewClient("tok", WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRetryPolicy(3, 5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}

	info, err := c.TorrentInfo(context.Background(), "TOR_OK")
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if info.ID != "TOR_OK" || attempts.Load() != 3 {
		t.Fatalf("unexpected info=%+v attempts=%d", info, attempts.Load())
	}
}

func TestClientAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad_token","error_code":8}`))
	}))
	defer srv.Close()

	c, err := NewClient("bad", WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRetryPolicy(0, time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.TorrentInfo(context.Background(), "X")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized || apiErr.Code != 8 {
		t.Fatalf("unexpected apiErr: %+v", apiErr)
	}
}
