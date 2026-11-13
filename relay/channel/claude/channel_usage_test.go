package claude

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const channelUsageFixture = `{"input_tokens":7,"output_tokens":15,"cache_read_input_tokens":10,"cache_creation_input_tokens":15,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":10},"output_tokens_details":{"thinking_tokens":5},"server_tool_use":{"web_search_requests":2},"vendor_meta":"keep"}`

func TestConfiguredCacheUsageResponseAndSettlementUseSameAdjustment(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, channelID := range []int{2695, 2694} {
		for _, stream := range []bool{false, true} {
			for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
				t.Run(fmt.Sprintf("%d/stream=%t/%s", channelID, stream, format), func(t *testing.T) {
					writer := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(writer)
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
					info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", IsStream: stream,
						RelayFormat: format, ShouldIncludeUsage: true,
						ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, UpstreamModelName: "claude-opus-5-5",
							ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true, ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
					body := `{"type":"message","id":"msg_test","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"token example 15"}],"stop_reason":"end_turn","usage":` + channelUsageFixture + `}`
					if stream {
						body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-opus-5-5\",\"usage\":" + channelUsageFixture + "}}\n\n" +
							"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"token example 15\"}}\n\n" +
							"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":" + channelUsageFixture + "}\n\n" +
							"data: {\"type\":\"message_stop\"}\n\n"
					}
					resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
					var usage *dto.Usage
					var failure *types.NewAPIError
					if stream {
						usage, failure = ClaudeStreamHandler(c, resp, info)
					} else {
						usage, failure = ClaudeHandler(c, resp, info)
					}
					require.Nil(t, failure)
					require.NotNil(t, usage)
					input, output, cached, creation, thinking := 7, 15, 12, 18, 5
					assert.Equal(t, input, usage.PromptTokens)
					assert.Equal(t, output, usage.CompletionTokens, "repeated cumulative usage must not be multiplied twice")
					assert.Equal(t, cached, usage.PromptTokensDetails.CachedTokens)
					assert.Equal(t, creation, usage.PromptTokensDetails.CachedCreationTokens)
					assert.Equal(t, thinking, usage.CompletionTokenDetails.ReasoningTokens)
					assert.Equal(t, creation, usage.ClaudeCacheCreation5mTokens+usage.ClaudeCacheCreation1hTokens)
					assert.Empty(t, writer.Header().Get("X-Billable-Token-Multiplier"))
					outputBody := writer.Body.String()
					assert.Contains(t, outputBody, "token example 15")
					if !stream {
						assert.Equal(t, fmt.Sprint(writer.Body.Len()), writer.Header().Get("Content-Length"))
					}
					frames := []string{outputBody}
					if stream {
						frames = nil
						for _, line := range strings.Split(outputBody, "\n") {
							if strings.HasPrefix(line, "data: ") && gjson.Valid(strings.TrimPrefix(line, "data: ")) {
								frames = append(frames, strings.TrimPrefix(line, "data: "))
							}
						}
					}
					seen := 0
					for _, frame := range frames {
						for _, path := range []string{"usage", "message.usage"} {
							u := gjson.Get(frame, path)
							if !u.IsObject() {
								continue
							}
							seen++
							if format == types.RelayFormatClaude {
								assert.EqualValues(t, input, u.Get("input_tokens").Int())
								assert.EqualValues(t, output, u.Get("output_tokens").Int())
								assert.EqualValues(t, 2, u.Get("server_tool_use.web_search_requests").Int())
								assert.Equal(t, "keep", u.Get("vendor_meta").String())
							} else {
								assert.EqualValues(t, input+cached+creation, u.Get("prompt_tokens").Int())
								assert.EqualValues(t, output, u.Get("completion_tokens").Int())
								assert.EqualValues(t, input+cached+creation+output, u.Get("total_tokens").Int())
							}
						}
					}
					assert.Positive(t, seen)
				})
			}
		}
	}
}

func TestCacheUsageAuditDoesNotCopyResponsePayload(t *testing.T) {
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
	_, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
		`{"type":"message","id":"msg_test","content":[{"type":"text","text":"private answer"}],"usage":` + channelUsageFixture + `}`))}, info)
	require.Nil(t, failure)
	// Billing logs must retain both the declared raw usage and the adjustment.
	info.StartTime = info.GetLatencyStartTime()
	logInfo := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	encoded, err := common.Marshal(logInfo)
	require.NoError(t, err)
	other := gjson.GetBytes(encoded, "admin_info.usage_adjustment").Raw
	assert.EqualValues(t, 1.2, gjson.Get(other, "multiplier").Float())
	assert.EqualValues(t, 10, gjson.Get(other, "upstream.usage.cache_read_input_tokens").Int())
	assert.EqualValues(t, 12, gjson.Get(other, "adjusted.usage.cache_read_input_tokens").Int())
	assert.False(t, gjson.Get(other, "adjusted.usage.input_tokens").Exists())
	assert.False(t, gjson.Get(other, "adjusted.usage.output_tokens").Exists())
	assert.NotContains(t, other, "private answer")
}

func TestCacheUsageRoundingPreservesBreakdownAndZeros(t *testing.T) {
	for _, fixture := range []struct {
		body   string
		want   map[string]int64
		want1h int
	}{
		{body: `{"input_tokens":0,"output_tokens":1,"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":1}}`,
			want: map[string]int64{"input_tokens": 0, "output_tokens": 1, "cache_creation_input_tokens": 4, "cache_creation.ephemeral_5m_input_tokens": 2, "cache_creation.ephemeral_1h_input_tokens": 2}, want1h: 2},
		{body: `{"output_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":5}}`,
			want: map[string]int64{"output_tokens": 10, "cache_creation_input_tokens": 6, "cache_creation.ephemeral_5m_input_tokens": 6}},
		{body: `{"output_tokens":5,"cache_creation_input_tokens":15,"claude_cache_creation_5_m_tokens":5,"claude_cache_creation_1_h_tokens":10}`,
			want: map[string]int64{"output_tokens": 5, "cache_creation_input_tokens": 18, "claude_cache_creation_5_m_tokens": 6, "claude_cache_creation_1_h_tokens": 12}, want1h: 12},
	} {
		t.Run(fixture.body, func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
			usage, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"type":"message","usage":` + fixture.body + `}`))}, info)
			require.Nil(t, failure)
			assert.Equal(t, fixture.want1h, usage.ClaudeCacheCreation1hTokens)
			for path, count := range fixture.want {
				assert.Equal(t, count, gjson.Get(writer.Body.String(), "usage."+path).Int(), path)
			}
		})
	}
}

func TestCacheUsageRejectsInvalidOrOverflowingCount(t *testing.T) {
	for _, count := range []string{`-1`, `1.5`, `"10"`, `9223372036854775807`} {
		t.Run(count, func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
			_, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"type":"message","usage":{"cache_read_input_tokens":` + count + `}}`))}, info)
			require.NotNil(t, failure)
			assert.Empty(t, writer.Body.String())
		})
	}
}

func TestCacheMultiplierDoesNotScaleEstimatedStreamOutput(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	var base int
	for _, channelID := range []int{2694, 2695} {
		writer := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(writer)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", IsStream: true, ShouldIncludeUsage: true,
			RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, UpstreamModelName: "claude-opus-5-5", ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
		body := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n" +
			"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"A response that contains several words for local usage estimation.\"}}\n\n"
		usage, failure := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, info)
		require.Nil(t, failure)
		require.NotNil(t, usage)
		if channelID == 2694 {
			base = usage.CompletionTokens
			require.Positive(t, base)
		} else {
			assert.Equal(t, base, usage.CompletionTokens)
			assert.Equal(t, 100, usage.PromptTokens, "ordinary input must stay unchanged")
		}
	}
}

func TestCacheUsageAuditDoesNotSurviveChannelRetry(t *testing.T) {
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
	_, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
		`{"type":"error","error":{"type":"overloaded_error","message":"unavailable"},"usage":` + channelUsageFixture + `}`))}, info)
	require.NotNil(t, failure)
	common.SetContextKey(c, constant.ContextKeyChannelId, 2694)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "claude-opus-5-5")
	info.InitChannelMeta(c)
	_, failure = ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
		`{"type":"message","content":[],"usage":` + channelUsageFixture + `}`))}, info)
	require.Nil(t, failure)
	encoded, err := common.Marshal(service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1))
	require.NoError(t, err)
	assert.False(t, gjson.GetBytes(encoded, "admin_info.usage_adjustment").Exists(), "the final channel must not inherit an earlier adjustment")
}

func TestCacheMultiplierPartialCumulativeUsageKeepsRoundedCacheTotal(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
		t.Run(string(format), func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", IsStream: true, RelayFormat: format, ShouldIncludeUsage: true,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695, UpstreamModelName: "claude-opus-5-5", ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true, ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
			body := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":0,\"cache_creation_input_tokens\":2,\"cache_creation\":{\"ephemeral_5m_input_tokens\":1,\"ephemeral_1h_input_tokens\":1},\"output_tokens\":0}}}\n\n" +
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"cache_creation_input_tokens\":2,\"output_tokens\":5}}\n\n" +
				"data: {\"type\":\"message_stop\"}\n\n"
			usage, failure := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, info)
			require.Nil(t, failure)
			assert.Equal(t, 4, usage.PromptTokensDetails.CachedCreationTokens)
			assert.Equal(t, 4, usage.ClaudeCacheCreation5mTokens+usage.ClaudeCacheCreation1hTokens)
			if format == types.RelayFormatClaude {
				assert.NotContains(t, writer.Body.String(), `"cache_creation_input_tokens":3`)
			}
		})
	}
}
