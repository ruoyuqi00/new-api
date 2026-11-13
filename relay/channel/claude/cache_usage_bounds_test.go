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
)

func TestCacheMultiplierRejectsCombinedUsageOverflow(t *testing.T) {
	for _, frames := range [][]string{
		{`{"usage":{"input_tokens":1,"output_tokens":1,"cache_read_input_tokens":50000000000000000,"cache_creation_input_tokens":50000000000000000}}`},
		{`{"type":"message_start","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":50000000000000000}}}`, `{"type":"message_delta","usage":{"cache_creation_input_tokens":50000000000000000}}`},
		{`{"type":"message_start","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":90000000000000000}}}`, `{"type":"message_delta","usage":{"output_tokens":300000000000000000}}`},
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(100.0)}}}
		cache := &channelCacheUsage{}
		for i, frame := range frames {
			_, err := adjustChannelCacheUsage(ctx, info, cache, frame)
			if i == len(frames)-1 {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		}
	}
}

func TestDisabledCacheMultiplierPreservesAliasTTLUsage(t *testing.T) {
	usage := &dto.ClaudeUsage{CacheCreationInputTokens: 15, ClaudeCacheCreation5mTokens: 5, ClaudeCacheCreation1hTokens: 10}
	assert.Equal(t, 5, usage.GetCacheCreation5mTokens())
	assert.Equal(t, 10, usage.GetCacheCreation1hTokens())
	usage.CacheCreation = &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 0, Ephemeral1hInputTokens: 4}
	assert.Equal(t, 0, usage.GetCacheCreation5mTokens(), "present canonical bucket takes precedence including zero")
	assert.Equal(t, 4, usage.GetCacheCreation1hTokens())
}
