package interactioncapture

import (
	"net/netip"
	"regexp"
	"strings"
)

var safeEventToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var allowedEventStatuses = map[string]bool{"success": true, "error": true, "failed": true, "partial": true, "cancelled": true, "timeout": true}

func ValidateEvent(e Event) error {
	if e.Timestamp.IsZero() || e.Model == "" || len(e.Model) > 256 || strings.ContainsAny(e.Model, "\r\n@") {
		return ErrInvalid
	}
	if e.EventID != "" && !safeEventToken.MatchString(e.EventID) {
		return ErrInvalid
	}
	if e.EventID != "" {
		if addr, err := netip.ParseAddr(e.EventID); err == nil && addr.IsValid() {
			return ErrInvalid
		}
	}
	if e.UpstreamModel != "" && (len(e.UpstreamModel) > 256 || strings.ContainsAny(e.UpstreamModel, "\r\n@")) {
		return ErrInvalid
	}
	if CanonicalEndpoint(e.Endpoint) == "" || e.Endpoint != CanonicalEndpoint(e.Endpoint) {
		return ErrInvalid
	}
	if e.InputBytes < 0 || e.OutputBytes < 0 || e.PromptTokens < 0 || e.CompletionTokens < 0 {
		return ErrInvalid
	}
	if !allowedEventStatuses[e.Status] {
		return ErrInvalid
	}
	for _, model := range []string{e.Model, e.UpstreamModel} {
		if addr, err := netip.ParseAddr(model); err == nil && addr.IsValid() {
			return ErrInvalid
		}
	}
	return nil
}
