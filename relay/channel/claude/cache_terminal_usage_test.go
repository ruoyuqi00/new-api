package claude

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeTerminalCacheUsageUsesLatestTotalAndTTLForBillingAndDownstream(t *testing.T) {
	for _, tt := range []struct {
		name              string
		start, end        string
		factor            float64
		total, five, hour int
	}{
		{"5m grows", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":0}`, `"cache_creation_input_tokens":120`, 1.3, 156, 156, 0},
		{"1h grows", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"cache_creation_input_tokens":120`, 1.3, 156, 0, 156},
		{"5m shrinks", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":0}`, `"cache_creation_input_tokens":80`, 1.3, 104, 104, 0},
		{"1h shrinks", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"cache_creation_input_tokens":80`, 1.3, 104, 0, 104},
		{"TTL replacement clears explicit zero", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":0}`, `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, 1.3, 130, 0, 130},
		{"zero clears prior usage", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"cache_creation_input_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}`, 1.3, 0, 0, 0},
		{"aggregate zero clears prior TTL", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"cache_creation_input_tokens":0`, 1.3, 0, 0, 0},
		{"no multiplier still reconciles", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"cache_creation_input_tokens":120`, 1, 120, 0, 120},
		{"omitted cache retains prior buckets", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, `"vendor_meta":"kept"`, 1.3, 130, 0, 130},
		{"production 1h correction", `"cache_creation_input_tokens":1390,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":1390}`, `"cache_creation_input_tokens":2218`, 1.3, 2884, 0, 2884},
		{"mixed rounded buckets", `"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":1}`, `"cache_creation_input_tokens":2`, 1.3, 4, 2, 2},
		{"explicit details exceed aggregate", `"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":0}`, `"cache_creation_input_tokens":80,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}`, 1.3, 130, 0, 130},
	} {
		for _, passthrough := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", tt.name, passthrough), func(t *testing.T) {
				writer := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(writer)
				ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
				info := &relaycommon.RelayInfo{IsStream: true, RelayFormat: types.RelayFormatClaude,
					ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{
						PassThroughBodyEnabled: passthrough, ClaudeCacheTokenMultiplier: &tt.factor,
					}}}
				state := &ClaudeResponseInfo{Usage: &dto.Usage{}}
				start := `{"type":"message_start","message":{"id":"msg_test","model":"claude-test","usage":{"input_tokens":4,"output_tokens":1,` + tt.start + `}}}`
				require.Nil(t, HandleStreamResponseData(ctx, info, state, start))
				end := `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10,` + tt.end + `}}`
				// A replayed cumulative terminal report must not scale twice or add buckets.
				for range 2 {
					require.Nil(t, HandleStreamResponseData(ctx, info, state, end))
					assert.Equal(t, tt.total, state.Usage.PromptTokensDetails.CachedCreationTokens)
					assert.Equal(t, tt.five, state.Usage.ClaudeCacheCreation5mTokens)
					assert.Equal(t, tt.hour, state.Usage.ClaudeCacheCreation1hTokens)
				}
				var terminal gjson.Result
				for _, line := range strings.Split(writer.Body.String(), "\n") {
					event := strings.TrimPrefix(line, "data: ")
					if gjson.Get(event, "type").String() == "message_delta" {
						terminal = gjson.Get(event, "usage")
					}
				}
				require.True(t, terminal.IsObject())
				assert.EqualValues(t, tt.total, terminal.Get("cache_creation_input_tokens").Int())
				assert.EqualValues(t, tt.five, terminal.Get("cache_creation.ephemeral_5m_input_tokens").Int())
				assert.EqualValues(t, tt.hour, terminal.Get("cache_creation.ephemeral_1h_input_tokens").Int())
				assert.EqualValues(t, tt.total, terminal.Get("cache_creation.ephemeral_5m_input_tokens").Int()+terminal.Get("cache_creation.ephemeral_1h_input_tokens").Int())
				params := service.BuildTieredTokenParams(state.Usage, true, map[string]bool{"cc": true, "cc1h": true})
				assert.EqualValues(t, tt.five, params.CC)
				assert.EqualValues(t, tt.hour, params.CC1h)
				assert.EqualValues(t, tt.total+4, params.Len)
				cost, _, err := billingexpr.RunExpr("p * 3 + c * 15 + cc * 3.75 + cc1h * 6", params)
				require.NoError(t, err)
				assert.Equal(t, 162+float64(tt.five)*3.75+float64(tt.hour)*6, cost,
					"1h writes must use the 1h price, without losing writes or charging both snapshots")
				assert.Empty(t, writer.Header().Get("X-Billable-Token-Multiplier"))
				assert.NotContains(t, writer.Body.String(), "usage_adjustment")
				if tt.factor != 1 {
					audit, ok := common.GetContextKeyType[map[string]any](ctx, constant.ContextKeyClaudeUsageAdjustment)
					require.True(t, ok)
					encoded, err := common.Marshal(audit)
					require.NoError(t, err)
					assert.EqualValues(t, tt.total, gjson.GetBytes(encoded, "adjusted.usage.cache_creation_input_tokens").Int())
				}
			})
		}
	}
}

func TestClaudeTerminalZeroInputAndCacheReadReplaceEarlierCounts(t *testing.T) {
	writer := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(writer)
	ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{IsStream: true, RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{
			PassThroughBodyEnabled:           true,
			ClaudeInputOutputTokenMultiplier: common.GetPointer(1.1),
			ClaudeCacheTokenMultiplier:       common.GetPointer(1.3),
		}}}
	state := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	require.Nil(t, HandleStreamResponseData(ctx, info, state, `{"type":"message_start","message":{"id":"msg_test","model":"claude-test","usage":{"input_tokens":4,"output_tokens":1,"cache_read_input_tokens":10,"cache_creation_input_tokens":100,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":100}}}}`))
	require.Nil(t, HandleStreamResponseData(ctx, info, state, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":0,"output_tokens":10,"cache_read_input_tokens":0,"cache_creation_input_tokens":80}}`))
	assert.Zero(t, state.Usage.PromptTokens)
	assert.Zero(t, state.Usage.PromptTokensDetails.CachedTokens)
	assert.Equal(t, 11, state.Usage.CompletionTokens)
	assert.Equal(t, 104, state.Usage.PromptTokensDetails.CachedCreationTokens)
	assert.Equal(t, 104, state.Usage.ClaudeCacheCreation1hTokens)
	var terminal gjson.Result
	for _, line := range strings.Split(writer.Body.String(), "\n") {
		event := strings.TrimPrefix(line, "data: ")
		if gjson.Get(event, "type").String() == "message_delta" {
			terminal = gjson.Get(event, "usage")
		}
	}
	require.True(t, terminal.IsObject())
	assert.True(t, terminal.Get("input_tokens").Exists())
	assert.Zero(t, terminal.Get("input_tokens").Int())
	assert.True(t, terminal.Get("cache_read_input_tokens").Exists())
	assert.Zero(t, terminal.Get("cache_read_input_tokens").Int())
	converted := buildOpenAIStyleUsageFromClaudeUsage(state.Usage)
	assert.Equal(t, 104, converted.PromptTokens)
	assert.Equal(t, 115, converted.TotalTokens)
	assert.Zero(t, converted.ClaudeCacheCreation5mTokens)
	assert.Equal(t, 104, converted.ClaudeCacheCreation1hTokens)
}
