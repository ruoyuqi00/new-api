package relay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type httpFinishObservedBody struct {
	io.ReadCloser
	marker        string
	readText      string
	finishAllowed chan struct{}
	finishOnce    sync.Once
	eof           atomic.Bool
	closedEarly   atomic.Bool
}

func (b *httpFinishObservedBody) Read(p []byte) (int, error) {
	if strings.Contains(b.readText, b.marker) {
		b.finishOnce.Do(func() { close(b.finishAllowed) })
	}
	n, err := b.ReadCloser.Read(p)
	b.readText += string(p[:n])
	if err == io.EOF {
		b.eof.Store(true)
	}
	return n, err
}

func (b *httpFinishObservedBody) Close() error {
	b.closedEarly.Store(!b.eof.Load())
	return b.ReadCloser.Close()
}

func TestStreamingHTTPFinishesBeforeTransportCancellation(t *testing.T) {
	configureTerminalLifecycleTest(t)
	for _, http2 := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			marker  string
			body    string
			format  types.RelayFormat
			handler func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
		}{
			{"claude", `"type":"message_stop"`, "data: " + `{"type":"message_start","message":{"id":"msg_1","model":"test-model","usage":{"input_tokens":20,"output_tokens":1}}}` + "\n\ndata: " + `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}` + "\n\ndata: " + `{"type":"message_stop"}` + "\n\n", types.RelayFormatClaude, func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
				return claude.ClaudeStreamHandler(c, r, i)
			}},
			{"chat", "[DONE]", "data: " + `{"id":"chat_1","model":"test-model","choices":[{"delta":{"content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":3,"total_tokens":23}}` + "\n\ndata: [DONE]\n\n", types.RelayFormatOpenAI, openai.OaiStreamHandler},
			{"responses", `"type":"response.completed"`, "data: " + `{"type":"response.completed","response":{"id":"resp_1","model":"test-model","status":"completed","output":[],"usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}` + "\n\n", types.RelayFormatOpenAIResponses, openai.OaiResponsesStreamHandler},
		} {
			name := tc.name + "/http1"
			if http2 {
				name = tc.name + "/http2"
			}
			t.Run(name, func(t *testing.T) {
				guard, cancelGuard := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancelGuard()
				finishAllowed := make(chan struct{})
				outcome := make(chan bool, 1)
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, tc.body)
					w.(http.Flusher).Flush()
					select {
					case <-finishAllowed:
						outcome <- r.Context().Err() == nil
					case <-r.Context().Done():
						outcome <- false
					case <-guard.Done():
						outcome <- false
					}
				}))
				server.EnableHTTP2 = http2
				if http2 {
					server.StartTLS()
				} else {
					server.Start()
				}
				defer server.Close()
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				info := &relaycommon.RelayInfo{IsStream: true, DisablePing: true, ShouldIncludeUsage: true, RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: tc.format, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "test-model"}}
				info.EnableStreamRecovery()
				upstream := info.StartStreamRecoveryAttempt(c.Request.Context())
				t.Cleanup(info.FinishStreamRecovery)
				req, err := http.NewRequestWithContext(upstream, http.MethodGet, server.URL, nil)
				require.NoError(t, err)
				resp, err := server.Client().Do(req)
				require.NoError(t, err)
				if http2 {
					require.Equal(t, 2, resp.ProtoMajor)
				} else {
					require.Equal(t, 1, resp.ProtoMajor)
				}
				observed := &httpFinishObservedBody{ReadCloser: resp.Body, marker: tc.marker, finishAllowed: finishAllowed}
				resp.Body = observed
				info.MarkStreamAccepted()

				usage, relayErr := tc.handler(c, info, resp)

				require.Nil(t, relayErr)
				require.NotNil(t, usage)
				assert.Equal(t, 3, usage.CompletionTokens)
				assert.True(t, observed.eof.Load())
				assert.False(t, observed.closedEarly.Load(), "closing before HTTP EOF may reset a healthy HTTP/2 stream")
				assert.Equal(t, "eof", info.StreamStatus.HTTPFinish)
				select {
				case normal := <-outcome:
					assert.True(t, normal, "upstream finalization was interrupted by the gateway")
				case <-guard.Done():
					t.Fatal("upstream did not finish")
				}
			})
		}
	}
}
