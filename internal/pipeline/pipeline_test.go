package pipeline

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nicchia-code/debrid-sync/internal/filter"
	"github.com/nicchia-code/debrid-sync/internal/realdebrid"
)

func TestPipelineEndToEndMagnet(t *testing.T) {
	fileContent := []byte("deterministic real-debrid payload")
	var (
		selectedFilesParam string
		infoCalls          atomic.Int32
		deleted            atomic.Bool
		srvURL             string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/torrents/addMagnet":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"TOR1","uri":"https://rd/TOR1"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/torrents/info/TOR1":
			n := infoCalls.Add(1)
			switch n {
			case 1:
				_, _ = w.Write([]byte(`{"id":"TOR1","filename":"Release","hash":"abc","status":"magnet_conversion"}`))
			case 2:
				_, _ = w.Write([]byte(`{
					"id":"TOR1","filename":"Release","hash":"abc","status":"waiting_files_selection",
					"files":[
						{"id":2,"path":"/readme.nfo","bytes":128,"selected":0},
						{"id":1,"path":"/movie.mkv","bytes":33,"selected":0}
					]
				}`))
			case 3:
				_, _ = w.Write([]byte(`{"id":"TOR1","filename":"Release","hash":"abc","status":"downloading","progress":50,"speed":1000,"seeders":5}`))
			default:
				_, _ = w.Write([]byte(`{
					"id":"TOR1","filename":"Release","hash":"abc","status":"downloaded","progress":100,
					"files":[{"id":1,"path":"/movie.mkv","bytes":33,"selected":1}],
					"links":["https://real-debrid.com/d/R1"]
				}`))
			}

		case r.Method == http.MethodPost && r.URL.Path == "/torrents/selectFiles/TOR1":
			_ = r.ParseForm()
			selectedFilesParam = r.Form.Get("files")
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodPost && r.URL.Path == "/unrestrict/link":
			_, _ = fmt.Fprintf(w, `{"id":"U1","filename":"movie.mkv","filesize":%d,"download":"%s/dl/movie.mkv"}`, len(fileContent), srvURL)

		case r.Method == http.MethodGet && r.URL.Path == "/dl/movie.mkv":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(fileContent)))
			_, _ = w.Write(fileContent)

		case r.Method == http.MethodDelete && r.URL.Path == "/torrents/delete/TOR1":
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	rdClient, err := realdebrid.NewClient("tok", realdebrid.WithBaseURL(srv.URL), realdebrid.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}

	outDir := t.TempDir()
	rep, err := Run(context.Background(), rdClient, Config{
		Input:        "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
		OutputDir:    outDir,
		Filter:       filter.Options{ExcludeExt: []string{".nfo"}},
		PollInterval: 5 * time.Millisecond,
		Concurrency:  2,
		Cleanup:      true,
		HTTPClient:   srv.Client(),
	})
	if err != nil {
		t.Fatalf("pipeline failed: %v", err)
	}

	if selectedFilesParam != "1" {
		t.Fatalf("expected selectFiles '1', got %q", selectedFilesParam)
	}
	if !rep.CleanedUp || !deleted.Load() {
		t.Fatalf("expected torrent to be cleaned up")
	}
	if len(rep.Downloads) != 1 || rep.Downloads[0].Filename != "movie.mkv" {
		t.Fatalf("unexpected downloads: %+v", rep.Downloads)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "movie.mkv"))
	if err != nil || string(got) != string(fileContent) {
		t.Fatalf("downloaded file mismatch: got %q, err=%v", string(got), err)
	}
}
