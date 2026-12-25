package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nicchia-code/debrid-sync/internal/downloader"
	"github.com/nicchia-code/debrid-sync/internal/filter"
	"github.com/nicchia-code/debrid-sync/internal/pipeline"
	"github.com/nicchia-code/debrid-sync/internal/realdebrid"
	"github.com/nicchia-code/debrid-sync/internal/skill"
)

//go:embed skills/debrid-sync/SKILL.md
var embeddedSkillMD []byte

const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitAPIError = 3
	exitCanceled = 130
)

var version = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "install-skills" {
		return runInstallSkills(args[1:])
	}

	fs := flag.NewFlagSet("debrid-sync", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var (
		token          string
		outputDir      string
		includeExtCSV  string
		excludeExtCSV  string
		minSizeStr     string
		maxSizeStr     string
		concurrency    int
		pollInterval   time.Duration
		timeout        time.Duration
		overwrite      bool
		cleanup        bool
		cleanupOnError bool
		dryRun         bool
		jsonOut        bool
		quiet          bool
		showVersion    bool
	)

	fs.StringVar(&token, "token", "", "Real-Debrid API token (defaults to REALDEBRID_API_KEY or RD_API_KEY env var)")
	fs.StringVar(&outputDir, "output", ".", "Output directory for downloaded files")
	fs.StringVar(&outputDir, "o", ".", "Output directory for downloaded files (shorthand)")
	fs.StringVar(&includeExtCSV, "ext", "", "Comma-separated extensions to include (e.g. .mkv,.mp4)")
	fs.StringVar(&excludeExtCSV, "exclude-ext", "", "Comma-separated extensions to exclude (e.g. .nfo,.txt)")
	fs.StringVar(&minSizeStr, "min-size", "", "Minimum file size to select (e.g. 50MB, 1.5GB)")
	fs.StringVar(&maxSizeStr, "max-size", "", "Maximum file size to select (e.g. 20GB)")
	fs.IntVar(&concurrency, "concurrency", 2, "Maximum number of concurrent file downloads")
	fs.IntVar(&concurrency, "c", 2, "Maximum number of concurrent file downloads (shorthand)")
	fs.DurationVar(&pollInterval, "poll-interval", 2*time.Second, "Polling interval for Real-Debrid torrent status")
	fs.DurationVar(&timeout, "timeout", 30*time.Minute, "Overall operation timeout (0 disables timeout)")
	fs.BoolVar(&overwrite, "overwrite", false, "Overwrite existing files in the output directory")
	fs.BoolVar(&cleanup, "cleanup", false, "Delete the torrent from Real-Debrid after successful download")
	fs.BoolVar(&cleanupOnError, "cleanup-on-error", false, "Delete the torrent from Real-Debrid if the pipeline fails")
	fs.BoolVar(&dryRun, "dry-run", false, "Resolve, select, and unrestrict links without downloading files")
	fs.BoolVar(&jsonOut, "json", false, "Emit structured JSON report to stdout")
	fs.BoolVar(&quiet, "quiet", false, "Suppress progress logs on stderr")
	fs.BoolVar(&quiet, "q", false, "Suppress progress logs on stderr (shorthand)")
	fs.BoolVar(&showVersion, "version", false, "Print version and exit")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  debrid-sync [flags] <magnet | path/to/file.torrent | https://url/to/file.torrent>\n")
		fmt.Fprintf(os.Stderr, "  debrid-sync install-skills [--agent antigravity,agy,omp,agents] [--uninstall] [--dry-run]\n\n")
		fmt.Fprintf(os.Stderr, "Deterministically submits a magnet link, .torrent file, or torrent URL to Real-Debrid and downloads the resulting files.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if showVersion {
		fmt.Printf("debrid-sync %s\n", version)
		return exitOK
	}

	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "error: expected exactly one input argument (<magnet | .torrent file | URL>)")
		fs.Usage()
		return exitUsage
	}
	rawInput := fs.Arg(0)

	if strings.TrimSpace(token) == "" {
		token = os.Getenv("REALDEBRID_API_KEY")
	}
	if strings.TrimSpace(token) == "" {
		token = os.Getenv("RD_API_KEY")
	}
	if strings.TrimSpace(token) == "" {
		fmt.Fprintln(os.Stderr, "error: Real-Debrid API token missing (pass --token or set REALDEBRID_API_KEY)")
		return exitUsage
	}

	minSize, err := filter.ParseSize(minSizeStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid --min-size: %v\n", err)
		return exitUsage
	}
	maxSize, err := filter.ParseSize(maxSizeStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid --max-size: %v\n", err)
		return exitUsage
	}

	client, err := realdebrid.NewClient(token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var logMu sync.Mutex
	logf := func(format string, a ...any) {
		if quiet {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Fprintf(os.Stderr, "[debrid-sync] "+format+"\n", a...)
	}

	onProgress := func(ev downloader.ProgressEvent) {
		if quiet {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		switch {
		case ev.Skipped:
			fmt.Fprintf(os.Stderr, "[debrid-sync] skipped %s (%s already complete)\n", ev.Filename, formatBytes(ev.Total))
		case ev.Done:
			fmt.Fprintf(os.Stderr, "[debrid-sync] completed %s (%s)\n", ev.Filename, formatBytes(ev.Downloaded))
		case ev.Total > 0:
			pct := float64(ev.Downloaded) * 100 / float64(ev.Total)
			fmt.Fprintf(os.Stderr, "[debrid-sync] downloading %s: %.1f%% (%s / %s)\n",
				ev.Filename, pct, formatBytes(ev.Downloaded), formatBytes(ev.Total))
		default:
			fmt.Fprintf(os.Stderr, "[debrid-sync] downloading %s: %s\n", ev.Filename, formatBytes(ev.Downloaded))
		}
	}

	report, err := pipeline.Run(ctx, client, pipeline.Config{
		Input:     rawInput,
		OutputDir: outputDir,
		Filter: filter.Options{
			IncludeExt: filter.ParseExtensions(includeExtCSV),
			ExcludeExt: filter.ParseExtensions(excludeExtCSV),
			MinSize:    minSize,
			MaxSize:    maxSize,
		},
		PollInterval:   pollInterval,
		Timeout:        timeout,
		Concurrency:    concurrency,
		Overwrite:      overwrite,
		Cleanup:        cleanup,
		CleanupOnError: cleanupOnError,
		DryRun:         dryRun,
		Log:            logf,
		OnProgress:     onProgress,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "error: operation canceled")
			return exitCanceled
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		var apiErr *realdebrid.APIError
		if errors.As(err, &apiErr) {
			return exitAPIError
		}
		return exitError
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "error: failed encoding JSON report: %v\n", err)
			return exitError
		}
		return exitOK
	}

	if report.DryRun {
		fmt.Printf("Dry-run complete for %q (id=%s)\n", report.TorrentName, report.TorrentID)
		for _, l := range report.Links {
			fmt.Printf("  - %s (%s) -> %s\n", l.Filename, formatBytes(l.Filesize), l.Download)
		}
		return exitOK
	}

	for _, d := range report.Downloads {
		status := "downloaded"
		if d.Skipped {
			status = "skipped"
		}
		fmt.Printf("%s: %s (%s)\n", status, d.Path, formatBytes(d.Bytes))
	}
	return exitOK
}

func runInstallSkills(args []string) int {
	fs := flag.NewFlagSet("debrid-sync install-skills", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var (
		agentCSV  string
		uninstall bool
		dryRun    bool
	)

	fs.StringVar(&agentCSV, "agent", "", "Comma-separated agents to target (antigravity,agy,omp,agents; default: all)")
	fs.BoolVar(&uninstall, "uninstall", false, "Remove installed debrid-sync skills from target agent directories")
	fs.BoolVar(&dryRun, "dry-run", false, "Show what would be changed without modifying disk")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: debrid-sync install-skills [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Installs (or removes) the embedded debrid-sync agent skill for Antigravity, AGY CLI, OMP, and ~/.agents/skills.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "error: install-skills does not accept positional arguments")
		fs.Usage()
		return exitUsage
	}

	agents, err := skill.ParseAgents(agentCSV)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitUsage
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: could not determine home directory: %v\n", err)
		return exitError
	}

	opts := skill.Options{
		Agents: agents,
		DryRun: dryRun,
	}

	var results []skill.Result
	if uninstall {
		results, err = skill.Uninstall(homeDir, opts)
	} else {
		results, err = skill.Install(homeDir, embeddedSkillMD, opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	for _, r := range results {
		fmt.Printf("[%s] %s: %s\n", r.Agent, r.Action, r.Dir)
	}

	if !uninstall && !dryRun {
		if strings.TrimSpace(os.Getenv("REALDEBRID_API_KEY")) == "" && strings.TrimSpace(os.Getenv("RD_API_KEY")) == "" {
			fmt.Fprintln(os.Stderr, "\nNote: REALDEBRID_API_KEY is not set in your current environment.")
			fmt.Fprintln(os.Stderr, "Export your token from https://real-debrid.com/apitoken before using debrid-sync:")
			fmt.Fprintln(os.Stderr, "  export REALDEBRID_API_KEY=\"YOUR_TOKEN\"")
		}
	}

	return exitOK
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
