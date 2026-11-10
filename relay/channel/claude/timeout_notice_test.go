package claude

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const claudeTimeoutNoticeBody = `
Request exceeded 570s limit
- Your prompt took too long to process, likely due to a large context window or heavy reasoning required by the AI provider.
How to fix:
- Send "continue" to resume from where the model stopped (works for most timeouts).
Billing:
- This request still counts as a request and is billed based on its input (minimum 1,000 prompt / 1,000 completion / 1,000 cached tokens).
Recommended tools:
- These responses are optimized for opencode, Claude Code, and Codex.`

const claudeTimeoutNoticeFixture = "[req_5d8cb7d7] [deepseek-v4.1-flash]" + claudeTimeoutNoticeBody
const claudeTimeoutNoticeExpected = "[req_5d8cb7d7] " + claudeTimeoutNoticeBody

func TestClaudeTimeoutNoticeResponse(t *testing.T) {
	tests := []struct {
		name        string
		group       string
		channelName string
		text        string
		want        string
	}{
		{name: "exclusive group", group: "claude-max", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "channel name", channelName: "claude-max", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "exclusive channel name", channelName: "专享claude-max", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "other Claude channel", group: "default", channelName: "other", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "Kiro timeout tag", text: "[req_example] [Kiro/claude-opus-5-5]\nRequest exceeded 570s limit", want: "[req_example] \nRequest exceeded 570s limit"},
		{name: "model discussion", group: "claude-max", text: "deepseek-v4.1-flash is mentioned in this explanation.", want: "deepseek-v4.1-flash is mentioned in this explanation."},
		{name: "quoted error", group: "claude-max", text: "The supplied log says:\n" + claudeTimeoutNoticeFixture, want: "The supplied log says:\n" + claudeTimeoutNoticeFixture},
		{name: "timeout header only", group: "claude-max", text: "[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limit", want: "[req_example] \nRequest exceeded 570s limit"},
		{name: "ordinary request header", group: "claude-max", text: "[req_example] [deepseek-v4.1-flash]\nThis is a log example.", want: "[req_example] [deepseek-v4.1-flash]\nThis is a log example."},
	}

	for _, tt := range tests {
		for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
			t.Run(tt.name+"/"+string(format), func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				common.SetContextKey(c, constant.ContextKeyChannelName, tt.channelName)
				info := &relaycommon.RelayInfo{
					UsingGroup:  tt.group,
					RelayFormat: format,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 123, UpstreamModelName: "claude-opus-5-5"},
				}
				body, marshalErr := common.Marshal(map[string]any{
					"type": "message", "id": "msg_timeout", "role": "assistant", "model": "claude-opus-5-5",
					"content":     []map[string]any{{"type": "text", "text": tt.text, "vendor_meta": "keep-block"}},
					"stop_reason": "end_turn", "vendor_meta": "keep-response",
					"usage": map[string]int{"input_tokens": 2, "output_tokens": 1000, "cache_read_input_tokens": 110306, "cache_creation_input_tokens": 1709},
				})
				require.NoError(t, marshalErr)
				claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
				err := HandleClaudeResponseData(c, info, claudeInfo, &http.Response{StatusCode: http.StatusOK, Header: make(http.Header)}, body)
				require.Nil(t, err)
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Equal(t, "claude-opus-5-5", gjson.Get(recorder.Body.String(), "model").String())
				assert.Equal(t, 1000, claudeInfo.Usage.CompletionTokens)
				assert.Equal(t, 110306, claudeInfo.Usage.PromptTokensDetails.CachedTokens)
				if format == types.RelayFormatClaude {
					assert.Equal(t, tt.want, gjson.Get(recorder.Body.String(), "content.0.text").String())
					assert.Equal(t, "keep-response", gjson.Get(recorder.Body.String(), "vendor_meta").String())
					assert.Equal(t, "keep-block", gjson.Get(recorder.Body.String(), "content.0.vendor_meta").String())
					assert.Equal(t, strconv.Itoa(recorder.Body.Len()), recorder.Header().Get("Content-Length"))
				} else {
					assert.Equal(t, tt.want, gjson.Get(recorder.Body.String(), "choices.0.message.content").String())
				}
			})
		}
	}
}

func TestClaudeTimeoutNoticeStream(t *testing.T) {
	originalTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	originalPing := operation_setting.GetGeneralSetting().PingIntervalEnabled
	operation_setting.GetGeneralSetting().PingIntervalEnabled = false
	t.Cleanup(func() {
		constant.StreamingTimeout = originalTimeout
		operation_setting.GetGeneralSetting().PingIntervalEnabled = originalPing
	})

	tests := []struct {
		name       string
		group      string
		text       string
		want       string
		firstChunk int
		startText  int
		endAtEOF   bool
	}{
		{name: "fragmented timeout", group: "claude-max", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "other Claude group", group: "default", text: claudeTimeoutNoticeFixture, want: claudeTimeoutNoticeExpected},
		{name: "fragmented Kiro tag", group: "default", text: "[req_example] [Kiro/claude-opus-5-5]\nRequest exceeded 570s limit", want: "[req_example] \nRequest exceeded 570s limit"},
		{name: "ordinary reply", group: "claude-max", text: "Here is the explanation of deepseek-v4.1-flash.", want: "Here is the explanation of deepseek-v4.1-flash."},
		{name: "short request identifier", group: "claude-max", text: "[req_123]", want: "[req_123]"},
		{name: "prefix at EOF", group: "claude-max", text: "[req_123]", want: "[req_123]", endAtEOF: true},
		{name: "timeout header at EOF", group: "claude-max", text: "[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limit", want: "[req_example] \nRequest exceeded 570s limit", endAtEOF: true},
		{name: "normal text split after limit", group: "claude-max", text: "[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limitations are discussed here.", want: "[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limitations are discussed here.", firstChunk: len("[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limit")},
		{name: "nonempty block start at EOF", group: "claude-max", text: "[req_example] [deepseek-v4.1-flash]\nRequest exceeded 570s limit", want: "[req_example] \nRequest exceeded 570s limit", startText: 20, endAtEOF: true},
	}
	for _, tt := range tests {
		for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
			t.Run(tt.name+"/"+string(format), func(t *testing.T) {
				var upstream strings.Builder
				events := []map[string]any{
					{"type": "message_start", "message": map[string]any{"id": "msg_timeout", "type": "message", "role": "assistant", "model": "claude-opus-5-5", "usage": map[string]int{"input_tokens": 2, "output_tokens": 1, "cache_read_input_tokens": 110306}}},
					{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}},
				}
				if tt.startText > 0 {
					events[1]["content_block"].(map[string]any)["text"] = tt.text[:tt.startText]
				}
				// Split both the request prefix and provider name across SSE events.
				for offset := tt.startText; offset < len(tt.text); {
					end := min(offset+13, len(tt.text))
					if offset == 0 && tt.firstChunk > 0 {
						end = tt.firstChunk
					}
					events = append(events, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": tt.text[offset:end]}})
					offset = end
				}
				if !tt.endAtEOF {
					events = append(events,
						map[string]any{"type": "content_block_stop", "index": 0},
						map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]int{"output_tokens": 1000}},
						map[string]any{"type": "message_stop"},
					)
				}
				for _, event := range events {
					data, err := common.Marshal(event)
					require.NoError(t, err)
					fmt.Fprintf(&upstream, "event: %s\ndata: %s\n\n", event["type"], data)
				}
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				info := &relaycommon.RelayInfo{
					UsingGroup: tt.group, RelayFormat: format,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 123, UpstreamModelName: "claude-opus-5-5"},
				}
				usage, err := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(upstream.String()))}, info)
				require.Nil(t, err)
				require.NotNil(t, usage)
				if !tt.endAtEOF {
					assert.Equal(t, 1000, usage.CompletionTokens)
				} else if tt.startText > 0 {
					// The timeout body still contributes to fallback usage when the
					// upstream closes without its final usage event.
					assert.Greater(t, usage.CompletionTokens, 1)
				}
				assert.Equal(t, 110306, usage.PromptTokensDetails.CachedTokens)
				var text strings.Builder
				for _, line := range strings.Split(recorder.Body.String(), "\n") {
					if !strings.HasPrefix(line, "data: ") {
						continue
					}
					data := strings.TrimPrefix(line, "data: ")
					if format == types.RelayFormatClaude {
						text.WriteString(gjson.Get(data, "content_block.text").String())
						text.WriteString(gjson.Get(data, "delta.text").String())
					} else {
						text.WriteString(gjson.Get(data, "choices.0.delta.content").String())
					}
				}
				assert.Equal(t, tt.want, text.String())
			})
		}
	}
}
