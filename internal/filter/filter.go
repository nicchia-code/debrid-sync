package filter

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/nicchia-code/debrid-sync/internal/realdebrid"
)

// Options defines deterministic criteria for selecting files inside a torrent.
type Options struct {
	IncludeExt []string // Normalized lowercase extensions with leading dot (e.g. ".mkv")
	ExcludeExt []string // Normalized lowercase extensions with leading dot (e.g. ".nfo")
	MinSize    int64    // Minimum file size in bytes (0 = no minimum)
	MaxSize    int64    // Maximum file size in bytes (0 = no maximum)
}

// ParseExtensions parses a comma-separated list of file extensions (e.g. "mkv,.mp4")
// into normalized lowercase extensions with a leading dot.
func ParseExtensions(csv string) []string {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	parts := strings.Split(csv, ",")
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		ext := strings.ToLower(strings.TrimSpace(p))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if _, ok := seen[ext]; !ok {
			seen[ext] = struct{}{}
			out = append(out, ext)
		}
	}
	sort.Strings(out)
	return out
}

// ParseSize parses human-readable byte sizes such as "500", "10KB", "50MB", "1.5GB", "2TiB".
func ParseSize(s string) (int64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, nil
	}

	upper := strings.ToUpper(raw)
	type suffixMult struct {
		suffix string
		mult   float64
	}
	// Ordered longest suffix first to avoid partial matches (e.g. "MIB" before "B").
	units := []suffixMult{
		{"TIB", 1 << 40},
		{"GIB", 1 << 30},
		{"MIB", 1 << 20},
		{"KIB", 1 << 10},
		{"TB", 1 << 40},
		{"GB", 1 << 30},
		{"MB", 1 << 20},
		{"KB", 1 << 10},
		{"T", 1 << 40},
		{"G", 1 << 30},
		{"M", 1 << 20},
		{"K", 1 << 10},
		{"B", 1},
	}

	mult := 1.0
	numStr := upper
	for _, u := range units {
		if strings.HasSuffix(upper, u.suffix) {
			mult = u.mult
			numStr = strings.TrimSpace(strings.TrimSuffix(upper, u.suffix))
			break
		}
	}

	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || val < 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return int64(val * mult), nil
}

// Select deterministically filters torrent files and returns them sorted by file ID.
func Select(files []realdebrid.TorrentFile, opts Options) ([]realdebrid.TorrentFile, error) {
	if len(files) == 0 {
		return nil, errors.New("torrent contains no files")
	}
	if opts.MinSize > 0 && opts.MaxSize > 0 && opts.MinSize > opts.MaxSize {
		return nil, fmt.Errorf("invalid size filter: min-size (%d) > max-size (%d)", opts.MinSize, opts.MaxSize)
	}

	incSet := toSet(opts.IncludeExt)
	excSet := toSet(opts.ExcludeExt)

	sorted := make([]realdebrid.TorrentFile, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].ID < sorted[j].ID
	})

	selected := make([]realdebrid.TorrentFile, 0, len(sorted))
	for _, f := range sorted {
		ext := strings.ToLower(path.Ext(f.Path))
		if len(incSet) > 0 {
			if _, ok := incSet[ext]; !ok {
				continue
			}
		}
		if len(excSet) > 0 {
			if _, ok := excSet[ext]; ok {
				continue
			}
		}
		if opts.MinSize > 0 && f.Bytes < opts.MinSize {
			continue
		}
		if opts.MaxSize > 0 && f.Bytes > opts.MaxSize {
			continue
		}
		selected = append(selected, f)
	}

	if len(selected) == 0 {
		return nil, errors.New("no files matched the configured filter criteria")
	}
	return selected, nil
}

func toSet(items []string) map[string]struct{} {
	if len(items) == 0 {
		return nil
	}
	m := make(map[string]struct{}, len(items))
	for _, it := range items {
		norm := strings.ToLower(strings.TrimSpace(it))
		if norm == "" {
			continue
		}
		if !strings.HasPrefix(norm, ".") {
			norm = "." + norm
		}
		m[norm] = struct{}{}
	}
	return m
}
