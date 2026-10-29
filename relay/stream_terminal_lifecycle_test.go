package relay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Observe the request context at the downstream protocol boundary, before a
// caller's deferred cleanup can legitimately cancel the upstream attempt.
type terminalLifecycleWriter struct {
	gin.ResponseWriter
	recorder   *httptest.ResponseRecorder
	upstream   context.Context
	checkpoint string
	seen       chan struct{}
	once       sync.Once
	err        error
}

func (w *terminalLifecycleWriter) Flush() {
	w.ResponseWriter.Flush()
	if strings.Contains(w.recorder.Body.String(), w.checkpoint) {
		w.once.Do(func() {
			w.err = w.upstream.Err()
			close(w.seen)
		})
	}
}

func configureTerminalLifecycleTest(t *testing.T) {
	t.Helper()
	oldEnabled, oldTimeout := constant.StreamUsageDrainEnabled, constant.StreamingTimeout
	constant.StreamUsageDrainEnabled, constant.StreamingTimeout = true, 30
	t.Cleanup(func() {
		constant.StreamUsageDrainEnabled, constant.StreamingTimeout = oldEnabled, oldTimeout
	})
}

func TestStreamingProtocolsPublishTerminalBeforeCancelingUpstream(t *testing.T) {
	configureTerminalLifecycleTest(t)
	chat := "data: " + `{"id":"chat_1","model":"gpt-test","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"},"finish_reason":null}]}` + "\n\n" +
		"data: " + `{"id":"chat_1","model":"gpt-test","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
		"data: " + `{"id":"chat_1","model":"gpt-test","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3,"total_tokens":23,"prompt_tokens_details":{"cached_tokens":10}}}` + "\n\ndata: [DONE]\n\n"
	responses := "data: " + `{"type":"response.output_text.delta","delta":"hello","response":{"id":"resp_1","model":"gpt-test"}}` + "\n\n" +
		"data: " + `{"type":"response.completed","response":{"id":"resp_1","model":"gpt-test","status":"completed","output":[],"usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23,"input_tokens_details":{"cached_tokens":10}}}}` + "\n\n"
	for _, tc := range []struct {
		name       string
		body       string
		format     types.RelayFormat
		mode       int
		checkpoint string
		terminator string
		handler    func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
	}{
		{"chat", chat, types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions, "data: [DONE]", "data: [DONE]", openai.OaiStreamHandler},
		{"legacy_completions", "data: " + `{"id":"cmpl_1","model":"gpt-test","choices":[{"text":"hello","finish_reason":"stop"}]}` + "\n\ndata: " + `{"id":"cmpl_1","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3,"total_tokens":23,"prompt_tokens_details":{"cached_tokens":10}}}` + "\n\ndata: [DONE]\n\n", types.RelayFormatOpenAI, relayconstant.RelayModeCompletions, "data: [DONE]", "data: [DONE]", openai.OaiStreamHandler},
		{"responses", responses, types.RelayFormatOpenAIResponses, relayconstant.RelayModeResponses, `"type":"response.completed"`, "event: response.completed", openai.OaiResponsesStreamHandler},
		{"responses_to_chat", responses, types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions, "data: [DONE]", "data: [DONE]", openai.OaiResponsesToChatStreamHandler},
		{"responses_to_claude", responses, types.RelayFormatClaude, relayconstant.RelayModeChatCompletions, `"type":"message_stop"`, "event: message_stop", openai.OaiResponsesToChatStreamHandler},
		{"chat_to_responses", chat, types.RelayFormatOpenAIResponses, relayconstant.RelayModeResponses, `"type":"response.completed"`, "event: response.completed", openai.OaiChatToResponsesStreamHandler},
		{"gemini_to_chat", "data: " + `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":3,"totalTokenCount":23,"cachedContentTokenCount":10}}` + "\n\n", types.RelayFormatOpenAI, relayconstant.RelayModeChatCompletions, `"prompt_tokens":20`, "data: [DONE]", gemini.GeminiChatStreamHandler},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				IsStream: true, DisablePing: true, ShouldIncludeUsage: true,
				RelayFormat: tc.format, RelayMode: tc.mode, OriginModelName: "gpt-test",
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"},
			}
			info.EnableStreamRecovery()
			upstream := info.StartStreamRecoveryAttempt(c.Request.Context())
			info.MarkStreamAccepted()
			t.Cleanup(info.FinishStreamRecovery)
			writer := &terminalLifecycleWriter{ResponseWriter: c.Writer, recorder: recorder, upstream: upstream, checkpoint: tc.checkpoint, seen: make(chan struct{})}
			c.Writer = writer

			usage, relayErr := tc.handler(c, info, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))})

			require.Nil(t, relayErr)
			require.NotNil(t, usage)
			assert.Equal(t, 20, usage.PromptTokens)
			assert.Equal(t, 3, usage.CompletionTokens)
			cachedTokens := usage.PromptTokensDetails.CachedTokens
			if usage.InputTokensDetails != nil {
				cachedTokens = usage.InputTokensDetails.CachedTokens
			}
			assert.Equal(t, 10, cachedTokens)
			assert.Contains(t, recorder.Body.String(), tc.terminator)
			select {
			case <-writer.seen:
				assert.NoError(t, writer.err, "the upstream must remain active until the downstream terminator is published")
			default:
				t.Fatal("terminal protocol checkpoint was not published")
			}
			info.FinishStreamRecovery()
			assert.ErrorIs(t, upstream.Err(), context.Canceled)
		})
	}
}

func TestClaudeHTTPStreamWaitsForSeparateMessageStop(t *testing.T) {
	configureTerminalLifecycleTest(t)
	for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
		t.Run(string(format), func(t *testing.T) {
			guard, cancelGuard := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancelGuard()
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{
				IsStream: true, DisablePing: true, RelayFormat: format, ShouldIncludeUsage: true,
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test"},
			}
			info.EnableStreamRecovery()
			upstream := info.StartStreamRecoveryAttempt(c.Request.Context())
			defer info.FinishStreamRecovery()
			checkpoint := `"type":"message_delta"`
			if format == types.RelayFormatOpenAI {
				checkpoint = `"finish_reason":"stop"`
			}
			writer := &terminalLifecycleWriter{ResponseWriter: c.Writer, recorder: recorder, upstream: upstream, checkpoint: checkpoint, seen: make(chan struct{})}
			c.Writer = writer
			serverDone := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(serverDone)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: "+`{"type":"message_start","message":{"id":"msg_1","model":"claude-test","usage":{"input_tokens":20,"output_tokens":1,"cache_read_input_tokens":10}}}`+"\n\n"+
					"data: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`+"\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-writer.seen:
					// The usage frame has actually been forwarded. The stop frame
					// cannot be hidden in the scanner's first network read.
				case <-r.Context().Done():
					return
				case <-guard.Done():
					return
				}
				if upstream.Err() != nil {
					return
				}
				_, _ = io.WriteString(w, "data: "+`{"type":"message_stop"}`+"\n\n")
				w.(http.Flusher).Flush()
				// A protocol terminator must complete the relay even if the
				// provider has not closed the HTTP response yet.
				select {
				case <-r.Context().Done():
				case <-guard.Done():
				}
			}))
			defer server.Close()
			req, err := http.NewRequestWithContext(upstream, http.MethodGet, server.URL, nil)
			require.NoError(t, err)
			resp, err := server.Client().Do(req)
			require.NoError(t, err)
			info.MarkStreamAccepted()

			usage, relayErr := claude.ClaudeStreamHandler(c, resp, info)

			require.Nil(t, relayErr)
			require.NotNil(t, usage)
			assert.NoError(t, guard.Err(), "relay waited for HTTP EOF after message_stop")
			assert.NoError(t, writer.err, "usage canceled the upstream before message_stop")
			assert.Equal(t, 20, usage.PromptTokens)
			assert.Equal(t, 3, usage.CompletionTokens)
			assert.Equal(t, 10, usage.PromptTokensDetails.CachedTokens)
			if format == types.RelayFormatClaude {
				assert.Contains(t, recorder.Body.String(), "event: message_stop")
			} else {
				assert.Contains(t, recorder.Body.String(), "data: [DONE]")
			}
			assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
			assert.NoError(t, c.Request.Context().Err())
			select {
			case <-serverDone:
			case <-guard.Done():
				t.Fatal("upstream connection was not released after message_stop")
			}
		})
	}
}
