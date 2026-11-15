package interactiontransfer

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var (
	ErrRetryable = errors.New("interaction relay retryable failure")
	ErrPermanent = errors.New("interaction relay permanent failure")
)

// BatchStatus is the small, authenticated status response exposed by the relay.
// It intentionally contains no endpoint, peer, credential, or payload fields.
type BatchStatus struct {
	SourceID string `json:"source_id,omitempty"`
	BatchID  string `json:"batch_id,omitempty"`
	Status   string `json:"status"`
	State    string `json:"state,omitempty"`
	SHA256   string `json:"archive_sha256,omitempty"`
	Size     int64  `json:"archive_size,omitempty"`
}

func (s BatchStatus) normalized() string {
	if s.Status != "" {
		return strings.ToLower(strings.TrimSpace(s.Status))
	}
	return strings.ToLower(strings.TrimSpace(s.State))
}

func (s BatchStatus) accepted() bool {
	switch s.normalized() {
	case "accepted", "ready", "pending", "confirmed", "uploaded", "upload_confirmed", "b2_confirmed":
		return true
	default:
		return false
	}
}

func (s BatchStatus) confirmed() bool {
	switch s.normalized() {
	case "confirmed", "uploaded", "upload_confirmed", "b2_confirmed":
		return true
	default:
		return false
	}
}

func classifyHTTP(code int) error {
	if code >= 500 || code == http.StatusRequestTimeout || code == http.StatusTooEarly || code == http.StatusTooManyRequests {
		return fmt.Errorf("%w: %d", ErrRetryable, code)
	}
	return fmt.Errorf("%w: %d", ErrPermanent, code)
}
