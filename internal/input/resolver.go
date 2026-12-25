package input

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Kind identifies the normalized torrent source type.
type Kind string

const (
	KindMagnet       Kind = "magnet"
	KindTorrentBytes Kind = "torrent"
)

// MaxTorrentBytes caps the size of a fetched or read .torrent file (50 MiB).
const MaxTorrentBytes = 50 << 20

// ResolvedInput is the deterministic output of input classification.
type ResolvedInput struct {
	Kind         Kind
	Magnet       string
	TorrentBytes []byte
	Source       string
}

// Resolve deterministically classifies raw input as a magnet URI, a local
// .torrent/.magnet file, or an HTTP(S) URL pointing to a .torrent file or
// redirecting to a magnet URI.
func Resolve(ctx context.Context, raw string, httpClient *http.Client) (*ResolvedInput, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("input is empty")
	}

	if isMagnetURI(trimmed) {
		if err := validateMagnet(trimmed); err != nil {
			return nil, err
		}
		return &ResolvedInput{
			Kind:   KindMagnet,
			Magnet: trimmed,
			Source: trimmed,
		}, nil
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return resolveURL(ctx, trimmed, httpClient)
	}

	path := trimmed
	if strings.HasPrefix(lower, "file://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid file URL: %w", err)
		}
		path = u.Path
	}

	return resolveLocalFile(path)
}

func resolveLocalFile(path string) (*ResolvedInput, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat local input %q: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("input path %q is a directory, expected a .torrent or .magnet file", path)
	}
	if info.Size() > MaxTorrentBytes {
		return nil, fmt.Errorf("file %q exceeds maximum size of %d bytes", path, MaxTorrentBytes)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %q: %w", path, err)
	}

	return classifyBytes(data, path)
}

func resolveURL(ctx context.Context, rawURL string, baseClient *http.Client) (*ResolvedInput, error) {
	client := cloneClientWithoutMagnetRedirect(baseClient)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", rawURL, err)
	}
	req.Header.Set("Accept", "application/x-bittorrent, application/octet-stream, text/plain, */*")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL %q: %w", rawURL, err)
	}
	defer resp.Body.Close()

	// Check if server redirected directly to a magnet URI.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if isMagnetURI(loc) {
			if err := validateMagnet(loc); err != nil {
				return nil, fmt.Errorf("URL redirected to invalid magnet: %w", err)
			}
			return &ResolvedInput{
				Kind:   KindMagnet,
				Magnet: loc,
				Source: rawURL,
			}, nil
		}
		return nil, fmt.Errorf("unexpected redirect (%d) to %q", resp.StatusCode, loc)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("URL %q returned HTTP %d", rawURL, resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, MaxTorrentBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("failed reading response from %q: %w", rawURL, err)
	}
	if len(data) > MaxTorrentBytes {
		return nil, fmt.Errorf("response from %q exceeds maximum torrent size of %d bytes", rawURL, MaxTorrentBytes)
	}

	return classifyBytes(data, rawURL)
}

func cloneClientWithoutMagnetRedirect(base *http.Client) *http.Client {
	var c http.Client
	if base != nil {
		c = *base
	}
	origCheck := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if strings.EqualFold(req.URL.Scheme, "magnet") {
			return http.ErrUseLastResponse
		}
		if origCheck != nil {
			return origCheck(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &c
}

func classifyBytes(data []byte, source string) (*ResolvedInput, error) {
	trimmed := strings.TrimSpace(string(data))
	if isMagnetURI(trimmed) {
		if err := validateMagnet(trimmed); err != nil {
			return nil, fmt.Errorf("source %q contains invalid magnet: %w", source, err)
		}
		return &ResolvedInput{
			Kind:   KindMagnet,
			Magnet: trimmed,
			Source: source,
		}, nil
	}

	if looksLikeTorrent(data) {
		return &ResolvedInput{
			Kind:         KindTorrentBytes,
			TorrentBytes: data,
			Source:       source,
		}, nil
	}

	return nil, fmt.Errorf("source %q is neither a valid magnet URI nor a bencoded .torrent file", source)
}

func isMagnetURI(s string) bool {
	return strings.HasPrefix(strings.ToLower(s), "magnet:?")
}

func validateMagnet(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("malformed magnet URI: %w", err)
	}
	q := u.Query()
	xts := q["xt"]
	for _, xt := range xts {
		lower := strings.ToLower(xt)
		if strings.HasPrefix(lower, "urn:btih:") && len(lower) > len("urn:btih:") {
			return nil
		}
		if strings.HasPrefix(lower, "urn:btmh:") && len(lower) > len("urn:btmh:") {
			return nil
		}
	}
	return errors.New("magnet URI is missing a valid BitTorrent xt parameter (urn:btih: or urn:btmh:)")
}

// looksLikeTorrent performs a lightweight deterministic check that the payload
// is a bencoded dictionary containing an "info" key.
func looksLikeTorrent(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	if data[0] != 'd' || data[len(data)-1] != 'e' {
		return false
	}
	return bytes.Contains(data, []byte("4:info"))
}
