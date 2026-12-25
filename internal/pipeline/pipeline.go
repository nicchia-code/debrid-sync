package pipeline

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"time"

	"github.com/nicchia-code/debrid-sync/internal/downloader"
	"github.com/nicchia-code/debrid-sync/internal/filter"
	"github.com/nicchia-code/debrid-sync/internal/input"
	"github.com/nicchia-code/debrid-sync/internal/realdebrid"
)

// Config holds all deterministic parameters for running a debrid-sync job.
type Config struct {
	Input          string
	OutputDir      string
	Filter         filter.Options
	PollInterval   time.Duration
	Timeout        time.Duration
	Concurrency    int
	Overwrite      bool
	Cleanup        bool
	CleanupOnError bool
	DryRun         bool
	HTTPClient     *http.Client
	Log            func(format string, args ...any)
	OnProgress     func(downloader.ProgressEvent)
}

// Report is the structured, JSON-serializable summary of a pipeline run.
type Report struct {
	InputKind     input.Kind                      `json:"input_kind"`
	TorrentID     string                          `json:"torrent_id"`
	TorrentHash   string                          `json:"torrent_hash"`
	TorrentName   string                          `json:"torrent_name"`
	SelectedFiles []realdebrid.TorrentFile        `json:"selected_files"`
	Links         []realdebrid.UnrestrictResponse `json:"links"`
	Downloads     []downloader.Result             `json:"downloads,omitempty"`
	DryRun        bool                            `json:"dry_run"`
	CleanedUp     bool                            `json:"cleaned_up"`
}

// Run executes the full deterministic pipeline:
//  1. Resolve input (magnet / local .torrent or .magnet / HTTP(S) URL)
//  2. Submit to Real-Debrid (addMagnet or addTorrent)
//  3. Poll until waiting_files_selection or downloaded
//  4. Filter files deterministically and call selectFiles
//  5. Poll until downloaded (failing fast on terminal errors)
//  6. Unrestrict every generated link in order
//  7. Download all files atomically (unless DryRun)
//  8. Optionally delete the torrent from Real-Debrid
func Run(ctx context.Context, client *realdebrid.Client, cfg Config) (report *Report, retErr error) {
	if client == nil {
		return nil, errors.New("real-debrid client is nil")
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 2
	}
	if cfg.OutputDir == "" {
		cfg.OutputDir = "."
	}
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	logf := cfg.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}

	// Step 1: Resolve input
	logf("Resolving input...")
	resolved, err := input.Resolve(ctx, cfg.Input, httpClient)
	if err != nil {
		return nil, fmt.Errorf("input resolution failed: %w", err)
	}
	logf("Resolved input as %s", resolved.Kind)

	// Step 2: Submit to Real-Debrid
	var addResp *realdebrid.AddResponse
	switch resolved.Kind {
	case input.KindMagnet:
		logf("Adding magnet to Real-Debrid...")
		addResp, err = client.AddMagnet(ctx, resolved.Magnet)
	case input.KindTorrentBytes:
		logf("Uploading .torrent (%d bytes) to Real-Debrid...", len(resolved.TorrentBytes))
		addResp, err = client.AddTorrent(ctx, resolved.TorrentBytes)
	default:
		return nil, fmt.Errorf("unsupported input kind %q", resolved.Kind)
	}
	if err != nil {
		return nil, fmt.Errorf("failed adding torrent to Real-Debrid: %w", err)
	}
	if addResp.ID == "" {
		return nil, errors.New("real-debrid returned an empty torrent ID")
	}
	logf("Torrent added: id=%s", addResp.ID)

	defer func() {
		if retErr != nil && cfg.CleanupOnError {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if delErr := client.DeleteTorrent(cleanCtx, addResp.ID); delErr != nil {
				logf("Warning: cleanup-on-error failed for torrent %s: %v", addResp.ID, delErr)
			} else {
				logf("Cleaned up torrent %s from Real-Debrid after error", addResp.ID)
			}
		}
	}()

	// Step 3: Wait until waiting_files_selection or downloaded
	info, err := pollUntil(ctx, client, addResp.ID, cfg.PollInterval, logf, func(ti *realdebrid.TorrentInfo) bool {
		return ti.IsReadyForSelection() || ti.IsDownloaded()
	})
	if err != nil {
		return nil, err
	}

	// Step 4: Deterministic file selection
	var selectedFiles []realdebrid.TorrentFile
	if info.IsReadyForSelection() {
		selectedFiles, err = filter.Select(info.Files, cfg.Filter)
		if err != nil {
			return nil, fmt.Errorf("file selection failed: %w", err)
		}
		ids := make([]int, len(selectedFiles))
		for i, f := range selectedFiles {
			ids[i] = f.ID
		}
		logf("Selecting %d/%d file(s)...", len(selectedFiles), len(info.Files))
		if err := client.SelectFiles(ctx, addResp.ID, ids); err != nil {
			return nil, fmt.Errorf("failed selecting files on Real-Debrid: %w", err)
		}

		// Step 5: Wait until downloaded
		info, err = pollUntil(ctx, client, addResp.ID, cfg.PollInterval, logf, func(ti *realdebrid.TorrentInfo) bool {
			return ti.IsDownloaded()
		})
		if err != nil {
			return nil, err
		}
	} else {
		for _, f := range info.Files {
			if f.Selected == 1 {
				selectedFiles = append(selectedFiles, f)
			}
		}
	}

	if len(info.Links) == 0 {
		return nil, fmt.Errorf("torrent %s is downloaded but Real-Debrid returned no links", addResp.ID)
	}

	// Step 6: Unrestrict all links deterministically in order
	logf("Unrestricting %d link(s)...", len(info.Links))
	unrestricted := make([]realdebrid.UnrestrictResponse, 0, len(info.Links))
	items := make([]downloader.Item, 0, len(info.Links))
	for i, rawLink := range info.Links {
		unres, err := client.UnrestrictLink(ctx, rawLink)
		if err != nil {
			return nil, fmt.Errorf("failed unrestricting link %d/%d: %w", i+1, len(info.Links), err)
		}
		if unres.Download == "" {
			return nil, fmt.Errorf("real-debrid returned empty download URL for link %d/%d", i+1, len(info.Links))
		}
		filename := unres.Filename
		if filename == "" {
			filename = fallbackFilename(unres.Download, i+1)
		}
		unrestricted = append(unrestricted, *unres)
		items = append(items, downloader.Item{
			URL:          unres.Download,
			Filename:     filename,
			ExpectedSize: unres.Filesize,
		})
	}

	rep := &Report{
		InputKind:     resolved.Kind,
		TorrentID:     info.ID,
		TorrentHash:   info.Hash,
		TorrentName:   info.Filename,
		SelectedFiles: selectedFiles,
		Links:         unrestricted,
		DryRun:        cfg.DryRun,
	}

	// Step 7: Download files (unless DryRun)
	if !cfg.DryRun {
		logf("Downloading %d file(s) to %s (concurrency=%d)...", len(items), cfg.OutputDir, cfg.Concurrency)
		// Use a download HTTP client without a short per-request timeout so large files don't time out;
		// overall cancellation is controlled by ctx.
		dlClient := &http.Client{}
		if cfg.HTTPClient != nil && cfg.HTTPClient.Transport != nil {
			dlClient.Transport = cfg.HTTPClient.Transport
		}
		results, err := downloader.DownloadAll(ctx, items, downloader.Options{
			OutputDir:   cfg.OutputDir,
			Concurrency: cfg.Concurrency,
			Overwrite:   cfg.Overwrite,
			HTTPClient:  dlClient,
			OnProgress:  cfg.OnProgress,
		})
		if err != nil {
			return nil, fmt.Errorf("download failed: %w", err)
		}
		rep.Downloads = results

		// Step 8: Optional cleanup
		if cfg.Cleanup {
			logf("Deleting torrent %s from Real-Debrid...", addResp.ID)
			if err := client.DeleteTorrent(ctx, addResp.ID); err != nil {
				return nil, fmt.Errorf("download succeeded, but failed deleting torrent %s from Real-Debrid: %w", addResp.ID, err)
			}
			rep.CleanedUp = true
		}
	}

	return rep, nil
}

func pollUntil(
	ctx context.Context,
	client *realdebrid.Client,
	id string,
	interval time.Duration,
	logf func(string, ...any),
	done func(*realdebrid.TorrentInfo) bool,
) (*realdebrid.TorrentInfo, error) {
	lastStatus := ""
	lastProgress := -1.0

	for {
		info, err := client.TorrentInfo(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("failed querying torrent info for %s: %w", id, err)
		}
		if info.IsTerminalError() {
			return nil, fmt.Errorf("torrent %s entered terminal error state %q", id, info.Status)
		}
		if info.Status != lastStatus || info.Progress != lastProgress {
			if info.Status == realdebrid.StatusDownloading {
				logf("Torrent %s: status=%s progress=%.1f%% speed=%d B/s seeders=%d",
					id, info.Status, info.Progress, info.Speed, info.Seeders)
			} else {
				logf("Torrent %s: status=%s", id, info.Status)
			}
			lastStatus = info.Status
			lastProgress = info.Progress
		}
		if done(info) {
			return info, nil
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("timed out or canceled waiting for torrent %s (last status: %s): %w", id, info.Status, ctx.Err())
		case <-timer.C:
		}
	}
}

func fallbackFilename(rawURL string, idx int) string {
	if u, err := url.Parse(rawURL); err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return fmt.Sprintf("file-%d", idx)
}
