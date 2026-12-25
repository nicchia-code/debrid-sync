package input

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const sampleMagnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Sample"

var sampleTorrent = []byte("d8:announce15:http://test.com4:infod4:name4:teste4:size1:1ee")

func TestResolveMagnet(t *testing.T) {
	res, err := Resolve(context.Background(), "  "+sampleMagnet+"  ", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Kind != KindMagnet {
		t.Fatalf("expected kind %q, got %q", KindMagnet, res.Kind)
	}
	if res.Magnet != sampleMagnet {
		t.Fatalf("expected magnet %q, got %q", sampleMagnet, res.Magnet)
	}
}

func TestResolveInvalidMagnet(t *testing.T) {
	if _, err := Resolve(context.Background(), "magnet:?dn=NoHash", nil); err == nil {
		t.Fatal("expected error for magnet without xt=urn:btih:")
	}
}

func TestResolveLocalTorrentFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.torrent")
	if err := os.WriteFile(p, sampleTorrent, 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Resolve(context.Background(), p, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Kind != KindTorrentBytes {
		t.Fatalf("expected kind %q, got %q", KindTorrentBytes, res.Kind)
	}
	if string(res.TorrentBytes) != string(sampleTorrent) {
		t.Fatalf("torrent bytes mismatch")
	}
}

func TestResolveLocalMagnetFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.magnet")
	if err := os.WriteFile(p, []byte(sampleMagnet+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Resolve(context.Background(), p, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Kind != KindMagnet || res.Magnet != sampleMagnet {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestResolveURLTorrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-bittorrent")
		_, _ = w.Write(sampleTorrent)
	}))
	defer srv.Close()

	res, err := Resolve(context.Background(), srv.URL+"/file.torrent", srv.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Kind != KindTorrentBytes {
		t.Fatalf("expected kind %q, got %q", KindTorrentBytes, res.Kind)
	}
}

func TestResolveURLRedirectToMagnet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", sampleMagnet)
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	res, err := Resolve(context.Background(), srv.URL+"/redirect", srv.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Kind != KindMagnet || res.Magnet != sampleMagnet {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestResolveURLInvalidPayload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not a torrent</html>"))
	}))
	defer srv.Close()

	if _, err := Resolve(context.Background(), srv.URL, srv.Client()); err == nil {
		t.Fatal("expected error for HTML response")
	}
}
