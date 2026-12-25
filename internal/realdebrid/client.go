package realdebrid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the production Real-Debrid REST API v1.0 base URL.
	DefaultBaseURL = "https://api.real-debrid.com/rest/1.0"

	defaultMaxRetries = 4
	defaultBaseDelay  = 500 * time.Millisecond
)

// Client is a deterministic HTTP client for the Real-Debrid REST API v1.0.
type Client struct {
	token      string
	baseURL    string
	httpClient *http.Client
	maxRetries int
	baseDelay  time.Duration
}

// Option customizes a Client.
type Option func(*Client)

// WithBaseURL overrides the Real-Debrid API base URL (useful for tests).
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithHTTPClient sets a custom http.Client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithRetryPolicy configures transient error retries (HTTP 429 and 5xx).
func WithRetryPolicy(maxRetries int, baseDelay time.Duration) Option {
	return func(c *Client) {
		if maxRetries >= 0 {
			c.maxRetries = maxRetries
		}
		if baseDelay > 0 {
			c.baseDelay = baseDelay
		}
	}
}

// NewClient constructs a Real-Debrid API client authenticated with token.
func NewClient(token string, opts ...Option) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("real-debrid API token is required")
	}

	c := &Client{
		token:      token,
		baseURL:    DefaultBaseURL,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		maxRetries: defaultMaxRetries,
		baseDelay:  defaultBaseDelay,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// AddMagnet submits a magnet URI to Real-Debrid.
func (c *Client) AddMagnet(ctx context.Context, magnet string) (*AddResponse, error) {
	form := url.Values{}
	form.Set("magnet", magnet)

	var out AddResponse
	if err := c.doJSON(ctx, http.MethodPost, "/torrents/addMagnet", "application/x-www-form-urlencoded", []byte(form.Encode()), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddTorrent uploads raw .torrent file bytes to Real-Debrid.
func (c *Client) AddTorrent(ctx context.Context, torrentBytes []byte) (*AddResponse, error) {
	var out AddResponse
	if err := c.doJSON(ctx, http.MethodPut, "/torrents/addTorrent", "application/x-bittorrent", torrentBytes, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TorrentInfo retrieves metadata, file list, status, and generated links for a torrent.
func (c *Client) TorrentInfo(ctx context.Context, id string) (*TorrentInfo, error) {
	var out TorrentInfo
	path := "/torrents/info/" + url.PathEscape(id)
	if err := c.doJSON(ctx, http.MethodGet, path, "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SelectFiles selects the given file IDs on Real-Debrid to start/complete processing.
// If fileIDs is empty, "all" is sent.
func (c *Client) SelectFiles(ctx context.Context, id string, fileIDs []int) error {
	filesParam := "all"
	if len(fileIDs) > 0 {
		parts := make([]string, len(fileIDs))
		for i, fid := range fileIDs {
			parts[i] = strconv.Itoa(fid)
		}
		filesParam = strings.Join(parts, ",")
	}

	form := url.Values{}
	form.Set("files", filesParam)
	path := "/torrents/selectFiles/" + url.PathEscape(id)
	return c.doJSON(ctx, http.MethodPost, path, "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
}

// UnrestrictLink converts a restricted Real-Debrid hoster link into a direct download URL.
func (c *Client) UnrestrictLink(ctx context.Context, link string) (*UnrestrictResponse, error) {
	form := url.Values{}
	form.Set("link", link)

	var out UnrestrictResponse
	if err := c.doJSON(ctx, http.MethodPost, "/unrestrict/link", "application/x-www-form-urlencoded", []byte(form.Encode()), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteTorrent deletes a torrent from the user's Real-Debrid account.
func (c *Client) DeleteTorrent(ctx context.Context, id string) error {
	path := "/torrents/delete/" + url.PathEscape(id)
	return c.doJSON(ctx, http.MethodDelete, path, "", nil, nil)
}

func (c *Client) doJSON(ctx context.Context, method, path, contentType string, body []byte, dest any) error {
	endpoint := c.baseURL + path

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}

		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return fmt.Errorf("failed to build request %s %s: %w", method, path, err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = fmt.Errorf("request %s %s failed: %w", method, path, err)
			if attempt < c.maxRetries {
				if waitErr := sleepWithContext(ctx, c.backoff(attempt, "")); waitErr != nil {
					return waitErr
				}
				continue
			}
			return lastErr
		}

		respBody, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("failed reading response from %s %s: %w", method, path, readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if dest != nil && len(respBody) > 0 {
				if err := json.Unmarshal(respBody, dest); err != nil {
					return fmt.Errorf("failed decoding JSON from %s %s: %w", method, path, err)
				}
			}
			return nil
		}

		apiErr := &APIError{StatusCode: resp.StatusCode}
		if len(respBody) > 0 {
			_ = json.Unmarshal(respBody, apiErr)
			if apiErr.Message == "" {
				apiErr.Message = strings.TrimSpace(string(respBody))
			}
		}

		if isRetryableStatus(resp.StatusCode) && attempt < c.maxRetries {
			lastErr = apiErr
			delay := c.backoff(attempt, resp.Header.Get("Retry-After"))
			if waitErr := sleepWithContext(ctx, delay); waitErr != nil {
				return waitErr
			}
			continue
		}

		return apiErr
	}

	return lastErr
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code <= 599)
}

func (c *Client) backoff(attempt int, retryAfter string) time.Duration {
	if retryAfter != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return c.baseDelay << attempt
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
