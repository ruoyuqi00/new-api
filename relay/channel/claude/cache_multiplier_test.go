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
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCacheMultiplierDecimalCeilingAndLimits(t *testing.T) {
	for _, test := range []struct {
		name    string
		factor  float64
		usage   string
		want    map[string]int64
		failure bool
	}{
		{"decimal boundary", 1.1, `{"input_tokens":10,"output_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":10}`, map[string]int64{"input_tokens": 10, "output_tokens": 10, "cache_read_input_tokens": 110, "cache_creation_input_tokens": 11}, false},
		{"below one fractional", 0.1, `{"cache_read_input_tokens":21,"cache_creation_input_tokens":0,"output_tokens_details":{"thinking_tokens":7}}`, map[string]int64{"cache_read_input_tokens": 3, "cache_creation_input_tokens": 0, "output_tokens_details.thinking_tokens": 7}, false},
		{"cache only buckets", 1.5, `{"input_tokens":0,"output_tokens":0,"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":1}}`, map[string]int64{"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": 4, "cache_creation.ephemeral_5m_input_tokens": 2, "cache_creation.ephemeral_1h_input_tokens": 2}, false},
		{"zero stays zero", 100, `{"cache_read_input_tokens":0,"cache_creation_input_tokens":0}`, map[string]int64{"cache_read_input_tokens": 0, "cache_creation_input_tokens": 0}, false},
		{"overflow", 100, `{"cache_read_input_tokens":9223372036854775807}`, nil, true},
		{"bucket sum overflow", 1.2, `{"cache_creation":{"ephemeral_5m_input_tokens":4611686018427387904,"ephemeral_1h_input_tokens":4611686018427387904}}`, nil, true},
		{"large count exact reduction", 0.1, `{"cache_read_input_tokens":9223372036854775807}`, map[string]int64{"cache_read_input_tokens": 922337203685477581}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2711, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(test.factor)}}}
			_, err := ClaudeHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"type":"message","content":[],"usage":` + test.usage + `}`))}, info)
			if test.failure {
				require.NotNil(t, err)
				assert.Empty(t, w.Body.String())
				return
			}
			require.Nil(t, err)
			for path, want := range test.want {
				assert.Equal(t, want, gjson.Get(w.Body.String(), "usage."+path).Int(), path)
			}
		})
	}
}

func TestConfiguredCacheMultiplierUsesAnyChannelJSONAndSSE(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, stream := range []bool{false, true} {
		for _, test := range []struct {
			name                    string
			channel                 int
			multiplier              *float64
			read, write, ttl5, ttl1 int
		}{
			{"arbitrary channel", 2711, common.GetPointer(1.5), 15, 23, 8, 15},
			{"2695 explicit disabled", 2695, common.GetPointer(1.0), 10, 15, 5, 10},
			{"2695 omitted", 2695, nil, 10, 15, 5, 10},
			{"below one", 2711, common.GetPointer(0.5), 5, 8, 3, 5},
		} {
			t.Run(fmt.Sprintf("%s/stream=%t", test.name, stream), func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
				info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude, IsStream: stream, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: test.channel, UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true, ClaudeCacheTokenMultiplier: test.multiplier}}}
				body := `{"type":"message","id":"msg_test","model":"claude-test","role":"assistant","content":[{"type":"text","text":"keep payload"}],"stop_reason":"end_turn","usage":` + channelUsageFixture + `}`
				if stream {
					body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-test\",\"usage\":" + channelUsageFixture + "}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":" + channelUsageFixture + "}\n\ndata: {\"type\":\"message_stop\"}\n\n"
				}
				resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
				var usage *dto.Usage
				var failure *types.NewAPIError
				if stream {
					usage, failure = ClaudeStreamHandler(c, resp, info)
				} else {
					usage, failure = ClaudeHandler(c, resp, info)
				}
				require.Nil(t, failure)
				require.NotNil(t, usage)
				assert.Equal(t, 7, usage.PromptTokens)
				assert.Equal(t, 15, usage.CompletionTokens)
				assert.Equal(t, 5, usage.CompletionTokenDetails.ReasoningTokens)
				assert.Equal(t, test.read, usage.PromptTokensDetails.CachedTokens)
				assert.Equal(t, test.write, usage.PromptTokensDetails.CachedCreationTokens)
				assert.Equal(t, test.ttl5, usage.ClaudeCacheCreation5mTokens)
				assert.Equal(t, test.ttl1, usage.ClaudeCacheCreation1hTokens)
				assert.Equal(t, 2, info.BuiltInTools["web_search"].CallCount)
				assert.Empty(t, w.Header().Get("X-Billable-Token-Multiplier"))
				assert.NotContains(t, w.Body.String(), "usage_adjustment")
				if test.multiplier != nil && *test.multiplier != 1 {
					audit, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
					require.True(t, ok)
					assert.Equal(t, test.channel, audit["channel_id"])
					assert.Equal(t, *test.multiplier, audit["multiplier"])
					encoded, err := common.Marshal(audit)
					require.NoError(t, err)
					assert.NotContains(t, string(encoded), "input_tokens\":7")
					assert.NotContains(t, string(encoded), "output_tokens")
					root := "adjusted.usage"
					if stream {
						root = "adjusted.message_start_usage"
					}
					assert.Equal(t, int64(test.read), gjson.GetBytes(encoded, root+".cache_read_input_tokens").Int())
				}
			})
		}
	}
}

func TestCacheMultiplierMissingUsageDoesNotInventCacheOrAudit(t *testing.T) {
	for _, usage := range []string{`{"input_tokens":10,"output_tokens":5,"output_tokens_details":{"thinking_tokens":3},"server_tool_use":{"web_search_requests":2}}`, `{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":null}`} {
		t.Run(usage, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2711, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.5)}}}
			_, failure := ClaudeHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"type":"message","content":[],"usage":` + usage + `}`))}, info)
			require.Nil(t, failure)
			assert.JSONEq(t, usage, gjson.Get(w.Body.String(), "usage").Raw)
			_, exists := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
			assert.False(t, exists)
		})
	}
}

func TestCacheMultiplierRetryUsesNewChannelConfiguration(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2711, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.5)}}}
	_, failure := ClaudeHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"overloaded_error","message":"retry"},"usage":{"cache_read_input_tokens":10,"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":1}}}`))}, info)
	require.NotNil(t, failure)
	common.SetContextKey(c, constant.ContextKeyChannelId, 2695)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(0.5)})
	info.InitChannelMeta(c)
	usage, failure := ClaudeHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"type":"message","content":[],"usage":{"input_tokens":7,"output_tokens":5,"cache_read_input_tokens":10,"cache_creation_input_tokens":4,"cache_creation":{"ephemeral_5m_input_tokens":2,"ephemeral_1h_input_tokens":2}}}`))}, info)
	require.Nil(t, failure)
	assert.Equal(t, 5, usage.PromptTokensDetails.CachedTokens)
	assert.Equal(t, 2, usage.PromptTokensDetails.CachedCreationTokens)
	assert.Equal(t, 7, usage.PromptTokens)
	assert.Equal(t, 5, usage.CompletionTokens)
	audit, exists := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
	require.True(t, exists)
	assert.Equal(t, 2695, audit["channel_id"])
	assert.Equal(t, 0.5, audit["multiplier"])
	encoded, err := common.Marshal(audit)
	require.NoError(t, err)
	assert.Equal(t, int64(4), gjson.GetBytes(encoded, "upstream.usage.cache_creation_input_tokens").Int())
}
