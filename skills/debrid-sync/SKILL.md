---
name: debrid-sync
description: >-
  Deterministic CLI for submitting magnet links, local .torrent/.magnet files,
  or HTTP(S) torrent URLs to Real-Debrid and reliably downloading the resulting
  files. Use this skill whenever the user asks to download a torrent or magnet
  link via Real-Debrid, unrestrict torrent links, filter torrent files by
  extension or size, or automate Real-Debrid downloads from the command line.
---

# debrid-sync

`debrid-sync` is a deterministic, zero-dependency CLI that resolves a magnet
link, local `.torrent`/`.magnet` file, or HTTP(S) torrent URL, submits it to
Real-Debrid API v1.0, selects files deterministically, unrestricts the
resulting links, and downloads them atomically with HTTP `Range` resume.

## When to use

Use `debrid-sync` whenever the user wants to:
- Download files from a `magnet:?xt=...` URI, a local `.torrent` / `.magnet` file, or an `http(s)://` torrent URL through Real-Debrid.
- Inspect or unrestrict direct Real-Debrid download links without downloading (`--dry-run`).
- Filter torrent contents by extension (`--ext`, `--exclude-ext`) or file size (`--min-size`, `--max-size`).
- Script or automate Real-Debrid downloads with structured JSON output (`-q --json`).

Do **not** manually call `curl` against `api.real-debrid.com` when `debrid-sync` is available.

## Pre-flight checks

Before running a download:
1. Verify the binary is installed:
   ```bash
   debrid-sync --version
   ```
   If missing, install it with:
   ```bash
   go install github.com/nicchia-code/debrid-sync@latest
   ```
2. Verify the Real-Debrid API token is present in the environment (`REALDEBRID_API_KEY` or `RD_API_KEY`) **without printing its value**:
   ```bash
   test -n "${REALDEBRID_API_KEY:-${RD_API_KEY:-}}" && echo "token: set" || echo "token: missing"
   ```
   If missing, ask the user to export `REALDEBRID_API_KEY` (from https://real-debrid.com/apitoken). Never log, echo, or commit the token.

## Recommended agent usage

Always prefer `-q --json` when invoking `debrid-sync` from an agent so stdout contains a single clean JSON report and stderr stays quiet:

```bash
# Download all files into a target directory with JSON report
debrid-sync -q --json -o ./downloads "magnet:?xt=urn:btih:..."

# Dry-run: resolve, select files, and return direct unrestricted links without downloading
debrid-sync -q --json --dry-run "magnet:?xt=urn:btih:..."

# Filter video + subtitle files >= 50MB and remove torrent from Real-Debrid afterwards
debrid-sync -q --json -o ./downloads --ext .mkv,.mp4,.srt --min-size 50MB --cleanup "magnet:?xt=urn:btih:..."

# From a local .torrent file or HTTP(S) URL
debrid-sync -q --json -o ./downloads ./file.torrent
debrid-sync -q --json -o ./downloads "https://example.com/file.torrent"
```

Note: Go's `flag` parser requires all flags **before** the positional `<input>` argument.

## Flags reference

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-o`, `--output <dir>` | `.` | Destination directory for downloaded files |
| `--ext <csv>` | `""` | Include only these extensions (e.g. `.mkv,.srt`) |
| `--exclude-ext <csv>` | `""` | Exclude these extensions (e.g. `.nfo,.txt,.exe`) |
| `--min-size <size>` | `""` | Minimum file size (e.g. `50MB`, `1.5GB`) |
| `--max-size <size>` | `""` | Maximum file size (e.g. `20GB`) |
| `-c`, `--concurrency <n>` | `2` | Max concurrent file downloads |
| `--poll-interval <dur>` | `2s` | Polling interval for Real-Debrid status |
| `--timeout <dur>` | `30m` | Overall operation timeout (`0` disables timeout) |
| `--overwrite` | `false` | Overwrite existing complete files instead of skipping |
| `--cleanup` | `false` | Delete torrent from Real-Debrid after successful download |
| `--cleanup-on-error` | `false` | Delete torrent from Real-Debrid if the pipeline fails |
| `--dry-run` | `false` | Resolve, select, and unrestrict links without downloading |
| `--json` | `false` | Emit structured JSON report to stdout |
| `-q`, `--quiet` | `false` | Suppress progress logs on stderr |
| `--token <key>` | env | Override `REALDEBRID_API_KEY` / `RD_API_KEY` (prefer env var) |
| `--version` | `false` | Print version and exit |

## JSON output schema (`--json`)

```json
{
  "input_kind": "magnet",
  "torrent_id": "RD_TORRENT_ID",
  "torrent_hash": "sha1_or_btmh",
  "torrent_name": "Torrent Name",
  "selected_files": [{ "id": 1, "path": "/file.mkv", "bytes": 123456, "selected": 1 }],
  "links": [{ "id": "...", "filename": "file.mkv", "filesize": 123456, "download": "https://..." }],
  "downloads": [{ "filename": "file.mkv", "path": "./downloads/file.mkv", "bytes": 123456, "skipped": false }],
  "dry_run": false,
  "cleaned_up": false
}
```

## Exit codes and troubleshooting

| Code | Meaning | Action |
| :--- | :--- | :--- |
| `0` | Success | Parse stdout JSON and report downloaded paths or unrestricted links |
| `1` | Runtime / network / download error | Check stderr; re-running is safe (atomic `.part` files + HTTP `Range` resume + idempotent skip) |
| `2` | Invalid CLI args or missing API token | Check flag placement (flags must precede `<input>`) and `REALDEBRID_API_KEY` |
| `3` | Real-Debrid API error | Report the API error (e.g. invalid token, quota/hoster issue, bad torrent) |
| `130` | Canceled (`SIGINT` / `SIGTERM`) | Safe to re-run later to resume partial downloads |

## Managing installed agent skills

To install or update this skill across Antigravity, AGY CLI, OMP, and `~/.agents/skills`:

```bash
debrid-sync install-skills
```
