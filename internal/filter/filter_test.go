package filter

import (
	"testing"

	"github.com/nicchia-code/debrid-sync/internal/realdebrid"
)

func TestSelectAllSorted(t *testing.T) {
	files := []realdebrid.TorrentFile{
		{ID: 3, Path: "/readme.txt", Bytes: 100},
		{ID: 1, Path: "/movie.mkv", Bytes: 2_000_000_000},
		{ID: 2, Path: "/sample.mkv", Bytes: 50_000_000},
	}

	got, err := Select(files, Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 3 || got[0].ID != 1 || got[1].ID != 2 || got[2].ID != 3 {
		t.Fatalf("expected deterministic ID order [1,2,3], got %+v", got)
	}
}

func TestSelectWithExtAndSize(t *testing.T) {
	files := []realdebrid.TorrentFile{
		{ID: 1, Path: "/movie.MKV", Bytes: 2 << 30},
		{ID: 2, Path: "/sample.mkv", Bytes: 20 << 20},
		{ID: 3, Path: "/subs.srt", Bytes: 50 << 10},
		{ID: 4, Path: "/info.nfo", Bytes: 1024},
	}

	got, err := Select(files, Options{
		IncludeExt: ParseExtensions("mkv,srt"),
		ExcludeExt: ParseExtensions(".srt"),
		MinSize:    100 << 20,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("expected only file ID 1, got %+v", got)
	}
}

func TestParseSize(t *testing.T) {
	tests := []struct {
		in   string
		want int64
	}{
		{"", 0},
		{"1024", 1024},
		{"10KB", 10 << 10},
		{"50mb", 50 << 20},
		{"1.5GB", int64(1.5 * float64(1<<30))},
	}
	for _, tc := range tests {
		got, err := ParseSize(tc.in)
		if err != nil {
			t.Fatalf("ParseSize(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseSize(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
