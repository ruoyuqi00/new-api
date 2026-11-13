package claude

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConfiguredInputOutputMultiplierLeavesCacheMultiplierIndependent(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{
		ClaudeInputOutputTokenMultiplier: common.GetPointer(1.5),
		ClaudeCacheTokenMultiplier:       common.GetPointer(1.2),
	}}}
	cache := &channelCacheUsage{}

	body, err := adjustChannelCacheUsage(ctx, info, cache, `{"type":"message","usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":10,"cache_creation_input_tokens":5}}`)
	require.NoError(t, err)
	assert.Equal(t, int64(150), gjson.Get(body, "usage.input_tokens").Int())
	assert.Equal(t, int64(30), gjson.Get(body, "usage.output_tokens").Int())
	assert.Equal(t, int64(12), gjson.Get(body, "usage.cache_read_input_tokens").Int())
	assert.Equal(t, int64(6), gjson.Get(body, "usage.cache_creation_input_tokens").Int())
	assert.Equal(t, int64(100), gjson.Get(body, "usage.input_tokens").Int()-50)
	assert.NotContains(t, body, "X-Billable-Token-Multiplier")
}

func TestInputOutputMultiplierDefaultsToOneAndDoesNotCreateAudit(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{}}}
	body, err := adjustChannelCacheUsage(ctx, info, &channelCacheUsage{}, `{"type":"message","usage":{"input_tokens":100,"output_tokens":20}}`)
	require.NoError(t, err)
	assert.Contains(t, body, `"input_tokens":100`)
	assert.Contains(t, body, `"output_tokens":20`)
	_, exists := ctx.Get("claude_usage_adjustment")
	assert.False(t, exists)
}
