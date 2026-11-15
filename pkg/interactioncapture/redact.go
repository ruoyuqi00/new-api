package interactioncapture

import (
	"errors"
	"net/netip"
	"strings"
)

func ValidateEvent(e Event) error {
	if e.Timestamp.IsZero() || e.Model == "" || len(e.Model) > 256 || strings.ContainsAny(e.Model, "\r\n@") {
		return ErrInvalid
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
	if e.Status == "" || strings.ContainsAny(e.Status, "\r\n") {
		return ErrInvalid
	}
	if addr, err := netip.ParseAddr(e.Model); err == nil && addr.IsValid() {
		return errors.New("network model value")
	}
	return nil
}
