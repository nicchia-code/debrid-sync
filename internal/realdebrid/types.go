package realdebrid

import "fmt"

// Torrent status constants returned by Real-Debrid /torrents/info/{id}.
const (
	StatusMagnetError           = "magnet_error"
	StatusMagnetConversion      = "magnet_conversion"
	StatusWaitingFilesSelection = "waiting_files_selection"
	StatusQueued                = "queued"
	StatusDownloading           = "downloading"
	StatusDownloaded            = "downloaded"
	StatusError                 = "error"
	StatusVirus                 = "virus"
	StatusCompressing           = "compressing"
	StatusUploading             = "uploading"
	StatusDead                  = "dead"
)

// APIError represents an error response returned by the Real-Debrid API.
type APIError struct {
	StatusCode int    `json:"-"`
	Message    string `json:"error"`
	Code       int    `json:"error_code"`
}

func (e *APIError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("real-debrid API error (HTTP %d, code %d): %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("real-debrid API error (HTTP %d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("real-debrid API error (HTTP %d)", e.StatusCode)
}

// AddResponse is returned by POST /torrents/addMagnet and PUT /torrents/addTorrent.
type AddResponse struct {
	ID  string `json:"id"`
	URI string `json:"uri"`
}

// TorrentFile describes a single file entry inside a torrent.
type TorrentFile struct {
	ID       int    `json:"id"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Selected int    `json:"selected"`
}

// TorrentInfo is returned by GET /torrents/info/{id}.
type TorrentInfo struct {
	ID               string        `json:"id"`
	Filename         string        `json:"filename"`
	OriginalFilename string        `json:"original_filename"`
	Hash             string        `json:"hash"`
	Bytes            int64         `json:"bytes"`
	OriginalBytes    int64         `json:"original_bytes"`
	Host             string        `json:"host"`
	Split            int           `json:"split"`
	Progress         float64       `json:"progress"`
	Status           string        `json:"status"`
	Added            string        `json:"added"`
	Files            []TorrentFile `json:"files"`
	Links            []string      `json:"links"`
	Ended            string        `json:"ended,omitempty"`
	Speed            int64         `json:"speed,omitempty"`
	Seeders          int           `json:"seeders,omitempty"`
}

// IsTerminalError returns true if the torrent has reached an unrecoverable error status.
func (t *TorrentInfo) IsTerminalError() bool {
	switch t.Status {
	case StatusMagnetError, StatusError, StatusVirus, StatusDead:
		return true
	default:
		return false
	}
}

// IsReadyForSelection returns true if the torrent is waiting for file selection.
func (t *TorrentInfo) IsReadyForSelection() bool {
	return t.Status == StatusWaitingFilesSelection
}

// IsDownloaded returns true if Real-Debrid has finished processing the torrent.
func (t *TorrentInfo) IsDownloaded() bool {
	return t.Status == StatusDownloaded
}

// UnrestrictResponse is returned by POST /unrestrict/link.
type UnrestrictResponse struct {
	ID         string `json:"id"`
	Filename   string `json:"filename"`
	MimeType   string `json:"mimeType"`
	Filesize   int64  `json:"filesize"`
	Link       string `json:"link"`
	Host       string `json:"host"`
	Chunks     int    `json:"chunks"`
	CRC        int    `json:"crc"`
	Download   string `json:"download"`
	Streamable int    `json:"streamable"`
}
