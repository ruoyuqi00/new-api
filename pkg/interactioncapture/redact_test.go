package interactioncapture

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestValidateEventPreservesBodyTextAndRejectsStructuralValues(t *testing.T) {
	event := Event{EventID: "evt-123", Timestamp: time.Now().UTC(), Model: "model", UpstreamModel: "upstream", Endpoint: "/v1/chat/completions", RequestText: "ip 192.0.2.1", ResponseText: "ip 2001:db8::1", Status: "success"}
	require.NoError(t, ValidateEvent(event))
	require.Equal(t, "ip 192.0.2.1", event.RequestText)
	bad := event
	bad.Model = "user@example.test"
	require.Error(t, ValidateEvent(bad))
	bad = event
	bad.UpstreamModel = "2001:db8::1"
	require.ErrorIs(t, ValidateEvent(bad), ErrInvalid)
	bad = event
	bad.Endpoint = "https://private.example/v1/chat/completions"
	require.Error(t, ValidateEvent(bad))
}

func TestValidateEventRestrictsIdentityAndStatusTokens(t *testing.T) {
	event := Event{EventID: "evt-123", Timestamp: time.Now().UTC(), Model: "model", Endpoint: "/v1/chat/completions", Status: "success"}
	require.NoError(t, ValidateEvent(event))
	for _, value := range []string{"https://private.test/id", "198.51.100.2", "secret token"} {
		bad := event
		bad.EventID = value
		require.ErrorIs(t, ValidateEvent(bad), ErrInvalid)
	}
	for _, value := range []string{"https://private.test/status", "secret", "2001:db8::1"} {
		bad := event
		bad.Status = value
		require.ErrorIs(t, ValidateEvent(bad), ErrInvalid)
	}
}

func TestCanonicalEndpointUsesAllowlist(t *testing.T) {
	require.Equal(t, "/v1/chat/completions", CanonicalEndpoint("/pg/chat/completions"))
	require.Equal(t, "/v1beta/models/:model:generateContent", CanonicalEndpoint("/v1beta/models/gemini:generateContent"))
	require.Empty(t, CanonicalEndpoint("/v1/chat/completions?user=private"))
}
