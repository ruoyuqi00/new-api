package sora

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type moonFetchTransport func(*http.Request) (*http.Response, error)

func (f moonFetchTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMoonFetchTaskBoundsStatusRequestAndPreservesOtherProviders(t *testing.T) {
	client, err := service.GetHttpClientWithProxy("")
	require.NoError(t, err)
	originalTransport, originalTimeout := client.Transport, client.Timeout
	t.Cleanup(func() { client.Transport, client.Timeout = originalTransport, originalTimeout })
	client.Timeout = 0
	for _, tt := range []struct {
		name, baseURL, userAgent string
		bounded                  bool
	}{
		{"Moon", "https://moon.sixai.cc", "Moon-API/1.0", true},
		{"other Sora provider", "https://api.example.com", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			latestDeadline := time.Now().Add(31 * time.Second)
			client.Transport = moonFetchTransport(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "/v1/videos/task_123", r.URL.Path)
				assert.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
				assert.Equal(t, tt.userAgent, r.Header.Get("User-Agent"))
				deadline, bounded := r.Context().Deadline()
				assert.Equal(t, tt.bounded, bounded)
				if bounded {
					assert.True(t, deadline.Before(latestDeadline), "status lookup must have a deadline of at most30 seconds")
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"status":"queued"}`))}, nil
			})
			response, err := (&TaskAdaptor{}).FetchTask(tt.baseURL, "test-key", map[string]any{"task_id": "task_123"}, "")
			require.NoError(t, err)
			require.NotNil(t, response)
			require.NoError(t, response.Body.Close())
			assert.Zero(t, client.Timeout, "Moon cap must not mutate the shared client")
		})
	}
}

func TestMoonFetchTaskHonorsCallerCancellation(t *testing.T) {
	adaptor, ok := any(&TaskAdaptor{}).(interface {
		FetchTaskWithContext(context.Context, string, string, map[string]any, string) (*http.Response, error)
	})
	require.True(t, ok, "scoped polling must be able to cancel its status lookup")
	client, err := service.GetHttpClientWithProxy("")
	require.NoError(t, err)
	originalTransport := client.Transport
	t.Cleanup(func() { client.Transport = originalTransport })
	client.Transport = moonFetchTransport(func(r *http.Request) (*http.Response, error) {
		assert.ErrorIs(t, r.Context().Err(), context.Canceled)
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	response, err := adaptor.FetchTaskWithContext(ctx, "https://moon.sixai.cc", "test-key", map[string]any{"task_id": "task_123"}, "")
	assert.Nil(t, response)
	assert.ErrorIs(t, err, context.Canceled)
}
