package claude

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeClaudeStreamDiagnosticPreservesThinkingAndSignatureWireData(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldClient, oldEnabled })
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", "64")
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{UserId: 64, RequestId: "native-wire", IsStream: true, RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2647}}
	trace := service.BeginClaudeThinkingDiagnostic(c, info)
	require.NotNil(t, trace)
	response := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	frames := []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"original thought"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"signature-one"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"-two"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_stop"}`,
	}
	for _, frame := range frames {
		require.Nil(t, HandleStreamResponseData(c, info, response, frame))
		assert.Contains(t, writer.Body.String(), "data: "+frame+"\n\n")
	}
	trace.Finish(info, nil)
	keys, err := client.LRange(context.Background(), "new-api:claude-thinking-diagnostic:v1:64", 0, -1).Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	encoded, err := client.Get(context.Background(), keys[0]).Bytes()
	require.NoError(t, err)
	var record service.ClaudeThinkingDiagnosticRecord
	require.NoError(t, common.Unmarshal(encoded, &record))
	require.Len(t, record.Upstream.Blocks, 1)
	assert.Equal(t, record.Upstream.Blocks, record.Downstream.Blocks)
	assert.Equal(t, len("signature-one-two"), record.Upstream.Blocks[0].SignatureBytes)
	assert.True(t, record.Downstream.MessageStop)
	assert.NotContains(t, string(encoded), "original thought")
	assert.NotContains(t, string(encoded), "signature-one")
}
