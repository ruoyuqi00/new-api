package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeThinkingDiagnosticCapturesFingerprintsWithoutPlaintext(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldClient, oldEnabled })
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", "64")
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{UserId: 64, TokenId: 9, RequestId: "trace-test", UsingGroup: "Claude", OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2647}}
	trace := BeginClaudeThinkingDiagnostic(c, info)
	require.NotNil(t, trace)
	body := `{"model":"claude-test","metadata":{"user_id":"private-session"},"messages":[{"role":"user","content":"secret user text"},{"role":"assistant","content":[{"type":"thinking","thinking":"private thought","signature":"private-signature"}]}]}`
	trace.ObserveRequest("incoming", strings.NewReader(body))
	trace.ObserveRequest("outgoing", strings.NewReader(body))
	for _, stage := range []string{"upstream", "downstream"} {
		trace.ObserveStream(stage, `{"type":"message_start","message":{"id":"msg-test","model":"claude-test","content":[]}}`)
		trace.ObserveStream(stage, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`)
		trace.ObserveStream(stage, `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"private "}}`)
		trace.ObserveStream(stage, `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"thought"}}`)
		trace.ObserveStream(stage, `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"private-signature"}}`)
		trace.ObserveStream(stage, `{"type":"content_block_stop","index":0}`)
		trace.ObserveStream(stage, `{"type":"message_stop"}`)
	}
	trace.Finish(info, nil)
	keys, err := client.LRange(context.Background(), "new-api:claude-thinking-diagnostic:v1:64", 0, -1).Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	encoded, err := client.Get(context.Background(), keys[0]).Bytes()
	require.NoError(t, err)
	for _, secret := range []string{"private thought", "private-signature", "secret user text", "private-session"} {
		assert.NotContains(t, string(encoded), secret)
	}
	var record ClaudeThinkingDiagnosticRecord
	require.NoError(t, common.Unmarshal(encoded, &record))
	require.Len(t, record.Incoming.Blocks, 1)
	require.Len(t, record.Outgoing.Blocks, 1)
	require.Len(t, record.Upstream.Blocks, 1)
	require.Len(t, record.Downstream.Blocks, 1)
	digest := sha256.Sum256([]byte("private thought"))
	assert.Equal(t, hex.EncodeToString(digest[:]), record.Incoming.Blocks[0].ThinkingSHA256)
	assert.Equal(t, record.Incoming.Blocks[0].ThinkingSHA256, record.Upstream.Blocks[0].ThinkingSHA256)
	assert.Equal(t, record.Incoming.Blocks[0].SignatureSHA256, record.Downstream.Blocks[0].SignatureSHA256)
	assert.Equal(t, record.Incoming.Blocks, record.Outgoing.Blocks)
	assert.True(t, record.Upstream.MessageStop)
	assert.True(t, record.Downstream.MessageStop)
	assert.Equal(t, 2647, record.ChannelID)
	assert.Equal(t, 200, record.StatusCode)
}

func TestClaudeThinkingDiagnosticIsOptInAndExpires(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldClient, oldEnabled })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{UserId: 64, RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2647}}
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", "64")
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", "1")
	assert.Nil(t, BeginClaudeThinkingDiagnostic(c, info))
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	info.UserId = 65
	assert.Nil(t, BeginClaudeThinkingDiagnostic(c, info))
	info.UserId = 64
	info.RelayFormat = types.RelayFormatOpenAI
	assert.Nil(t, BeginClaudeThinkingDiagnostic(c, info))
	info.RelayFormat = types.RelayFormatClaude
	assert.NotNil(t, BeginClaudeThinkingDiagnostic(c, info))
}

func TestClaudeThinkingDiagnosticRetainsOnlyRecent200AndExpiresPayloads(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldClient, oldEnabled })
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", "64")
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	for attempt := 0; attempt < 201; attempt++ {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		info := &relaycommon.RelayInfo{UserId: 64, RequestId: strconv.Itoa(attempt), RelayFormat: types.RelayFormatClaude,
			ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2647}}
		trace := BeginClaudeThinkingDiagnostic(c, info)
		require.NotNil(t, trace)
		trace.Finish(info, nil)
	}
	index := "new-api:claude-thinking-diagnostic:v1:64"
	keys, err := client.LRange(context.Background(), index, 0, -1).Result()
	require.NoError(t, err)
	assert.Len(t, keys, 200)
	assert.Len(t, server.Keys(), 201, "evicted payload must also be deleted")
	oldKey := index + ":" + thinkingDiagnosticDigest("0:1")
	assert.False(t, server.Exists(oldKey))
	server.FastForward(7 * 24 * time.Hour)
	assert.Empty(t, server.Keys(), "both index and per-record payloads expire")
}

func TestClaudeThinkingDiagnosticRecordsIncompleteDeliveryAndSignatureRejection(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldClient, oldEnabled })
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_USER_ID", "64")
	t.Setenv("CLAUDE_THINKING_DIAGNOSTIC_UNTIL", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{UserId: 64, RequestId: "incomplete", RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2647}}
	c.Set(common.UpstreamRequestIdKey, "previous-attempt-id")
	trace := BeginClaudeThinkingDiagnostic(c, info)
	require.NotNil(t, trace)
	for _, stage := range []string{"upstream", "downstream"} {
		trace.ObserveStream(stage, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"same thought"}}`)
	}
	trace.ObserveStream("upstream", `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"secret"}}`)
	trace.ObserveStream("upstream", `{"type":"content_block_stop","index":0}`)
	trace.ObserveStream("upstream", `{"type":"message_stop"}`)
	requestError := types.NewErrorWithStatusCode(errors.New("messages.2.content.0: Invalid signature in thinking block"), types.ErrorCodeBadResponseStatusCode, 400)
	trace.Finish(info, requestError)
	key := "new-api:claude-thinking-diagnostic:v1:64:" + thinkingDiagnosticDigest("incomplete:1")
	encoded, err := client.Get(context.Background(), key).Bytes()
	require.NoError(t, err)
	var record ClaudeThinkingDiagnosticRecord
	require.NoError(t, common.Unmarshal(encoded, &record))
	assert.Equal(t, 400, record.StatusCode)
	assert.Equal(t, "thinking_signature_rejected", record.ErrorKind)
	assert.Empty(t, record.UpstreamRequestID, "a headerless attempt must not inherit a prior channel's request ID")
	assert.Empty(t, record.ResponseModel, "an error response must not claim a successful returned model")
	assert.True(t, record.Upstream.MessageStop)
	assert.False(t, record.Downstream.MessageStop)
	assert.True(t, record.Upstream.Blocks[0].Stopped)
	assert.False(t, record.Downstream.Blocks[0].Stopped)
	assert.NotEqual(t, record.Upstream.Blocks[0].SignatureSHA256, record.Downstream.Blocks[0].SignatureSHA256)
}

func TestClaudeThinkingDiagnosticUsesOnlyObservedResponseIdentity(t *testing.T) {
	trace := &ClaudeThinkingDiagnostic{streams: make(map[string]map[int]*thinkingDiagnosticHasher)}
	trace.ObserveResponse("upstream", []byte(`{"id":"actual-message","model":"actual-model","content":[{"type":"thinking","thinking":"private","signature":"private-signature"}],"stop_reason":"end_turn"}`))
	assert.Equal(t, "actual-model", trace.record.ResponseModel)
	assert.Equal(t, "actual-message", trace.record.ResponseID)
	assert.Equal(t, "captured", trace.record.Upstream.Capture)
	assert.True(t, trace.record.Upstream.MessageStop)
	trace.ObserveResponseHeaders(http.Header{common.RequestIdKey: {"current-attempt-id"}})
	assert.Equal(t, "current-attempt-id", trace.record.UpstreamRequestID)
}
