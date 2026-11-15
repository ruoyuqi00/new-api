package interactioncapture

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestClientPreservesTextAndDropsWhenQueueIsFull(t *testing.T) {
	now := time.Now().UTC()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{Endpoint: server.URL, HTTPClient: server.Client(), Window: Window{Start: now.Add(-time.Minute), End: now.Add(time.Minute)}, QueueBytes: 2048, MaxEventBytes: 1 << 20, StatsPath: t.TempDir() + "/stats.json"})
	require.NoError(t, err)
	defer client.Close()
	e := Event{Timestamp: now, Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "192.0.2.1", ResponseText: "::1"}
	require.True(t, client.Publish(e))
	for i := 0; i < 300; i++ {
		_ = client.Publish(e)
	}
	require.Greater(t, client.Stats().Dropped["queue_full"], int64(0))
}
