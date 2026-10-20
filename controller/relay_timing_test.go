package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Seed an old request timestamp instead of sleeping: previous request work must
// remain in single-attempt logs but disappear after a successful channel retry.
func TestRelayTimingUsesFinalAttemptWithoutChangingBilling(t *testing.T) {
	for _, tc := range []struct {
		name, path, model, payload string
		channelType                int
		format                     types.RelayFormat
		stream, retry              bool
		emptyStreamFailure         bool
	}{
		{name: "GPT Responses stream retry", path: "/v1/responses", model: "gpt-4.1-mini", payload: `{"model":"gpt-4.1-mini","input":"hi","stream":true,"max_output_tokens":128}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAIResponses, stream: true, retry: true},
		{name: "GPT stream retry", path: "/v1/chat/completions", model: "gpt-4.1-mini", payload: `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAI, stream: true, retry: true},
		{name: "GPT empty stream retry", path: "/v1/chat/completions", model: "gpt-4.1-mini", payload: `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAI, stream: true, retry: true, emptyStreamFailure: true},
		{name: "GPT non-stream retry", path: "/v1/chat/completions", model: "gpt-4.1-mini", payload: `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}]}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAI, retry: true},
		{name: "Claude stream retry", path: "/v1/messages", model: "claude-sonnet-5-5", payload: `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":128,"stream":true}`, channelType: constant.ChannelTypeAnthropic, format: types.RelayFormatClaude, stream: true, retry: true},
		{name: "Claude non-stream retry", path: "/v1/messages", model: "claude-sonnet-5-5", payload: `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":128}`, channelType: constant.ChannelTypeAnthropic, format: types.RelayFormatClaude, retry: true},
		{name: "GPT direct unchanged", path: "/v1/chat/completions", model: "gpt-4.1-mini", payload: `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAI, stream: true},
		{name: "Claude direct unchanged", path: "/v1/messages", model: "claude-sonnet-5-5", payload: `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":128,"stream":true}`, channelType: constant.ChannelTypeAnthropic, format: types.RelayFormatClaude, stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 1, false, false
			previousTimeout := constant.StreamingTimeout
			previousDrainEnabled := constant.StreamUsageDrainEnabled
			constant.StreamingTimeout = 30
			constant.StreamUsageDrainEnabled = false
			t.Cleanup(func() {
				constant.StreamingTimeout = previousTimeout
				constant.StreamUsageDrainEnabled = previousDrainEnabled
			})
			inputModerationEnabled = func() bool { return false }
			withTieredBillingConfig(t, map[string]string{tc.model: "tiered_expr"}, map[string]string{tc.model: "p * 2 + c * 8"})
			service.InitHttpClient()
			var firstRequests atomic.Int32
			failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				firstRequests.Add(1)
				if tc.emptyStreamFailure {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"id\":\"chat_empty\",\"object\":\"chat.completion.chunk\",\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\ndata: [DONE]\n\n", tc.model)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadGateway)
				fmt.Fprint(w, `{"error":{"type":"upstream_error","message":"unavailable"}}`)
			}))
			t.Cleanup(failed.Close)
			var finalRequests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				finalRequests.Add(1)
				assert.Equal(t, tc.path, r.URL.Path)
				if !tc.stream {
					w.Header().Set("Content-Type", "application/json")
					if tc.format == types.RelayFormatClaude {
						fmt.Fprintf(w, `{"id":"msg_timing","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`, tc.model)
					} else {
						fmt.Fprintf(w, `{"id":"chat_timing","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`, tc.model)
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if tc.format == types.RelayFormatOpenAIResponses {
					fmt.Fprintf(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_timing\",\"object\":\"response\",\"status\":\"in_progress\",\"model\":%q}}\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_timing\",\"object\":\"response\",\"status\":\"completed\",\"model\":%q,\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"hello\"}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n", tc.model, tc.model)
					return
				}
				if tc.format == types.RelayFormatClaude {
					fmt.Fprintf(w, `event: message_start
data: {"type":"message_start","message":{"id":"msg_timing","type":"message","role":"assistant","model":%q,"content":[],"usage":{"input_tokens":10,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

event: message_stop
data: {"type":"message_stop"}

`, tc.model)
				} else {
					fmt.Fprintf(w, "data: {\"id\":\"chat_timing\",\"object\":\"chat.completion.chunk\",\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12}}\n\ndata: [DONE]\n\n", tc.model)
				}
			}))
			t.Cleanup(upstream.Close)
			const userID, tokenID, startingQuota = 9101, 9102, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, startingQuota)
			low, high := int64(10), int64(100)
			finalChannel := model.Channel{Name: "successful", Type: tc.channelType, Key: "local-fixture", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(upstream.URL), Models: tc.model, Group: "default", Priority: &low}
			require.NoError(t, db.Create(&finalChannel).Error)
			require.NoError(t, db.Create(&model.Ability{Group: "default", Model: tc.model, ChannelId: finalChannel.Id, Enabled: true, Priority: &low, Weight: 100}).Error)
			initialChannel := finalChannel
			if tc.retry {
				initialChannel.Id, initialChannel.Name, initialChannel.BaseURL, initialChannel.Priority = 0, "failed", common.GetPointer(failed.URL), &high
				require.NoError(t, db.Create(&initialChannel).Error)
			}
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, startingQuota, false)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.payload))
			c.Request.Header.Set("Content-Type", "application/json")
			oldStart := time.Now().Add(-time.Hour)
			common.SetContextKey(c, constant.ContextKeyRequestStartTime, oldStart)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, tc.model)
			common.SetContextKey(c, constant.ContextKeyChannelId, initialChannel.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, tc.channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, initialChannel.GetBaseURL())
			common.SetContextKey(c, constant.ContextKeyChannelKey, "local-fixture")
			c.Set("auto_ban", false)
			Relay(c, tc.format)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.EqualValues(t, 1, finalRequests.Load())
			wantFailedAttempts := 0
			if tc.retry {
				wantFailedAttempts = 1
				if strings.HasPrefix(tc.model, "gpt-") {
					wantFailedAttempts = 5
				}
			}
			assert.EqualValues(t, wantFailedAttempts, firstRequests.Load())
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, finalChannel.Id, logs[0].ChannelId)
			assert.Equal(t, 18, logs[0].Quota)
			var other map[string]any
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			if tc.retry {
				assert.Less(t, logs[0].UseTime, 3600, "preceding attempts must not inflate the successful attempt")
				if tc.stream {
					assert.Less(t, other["frt"].(float64), float64(3600000))
					assert.GreaterOrEqual(t, other["frt"].(float64), float64(0), "first response must belong to the final attempt")
				}
			} else {
				assert.GreaterOrEqual(t, logs[0].UseTime, 3600, "single-attempt timing must retain the original start")
				if tc.stream {
					assert.GreaterOrEqual(t, other["frt"].(float64), float64(3600000))
				}
			}
			if !tc.stream {
				assert.Equal(t, float64(-1000), other["frt"], "no first event must remain unavailable")
			}
			assert.Equal(t, oldStart, common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime))
			var user model.User
			require.NoError(t, db.First(&user, userID).Error)
			assert.Equal(t, startingQuota-18, user.Quota)
			assert.Equal(t, 18, user.UsedQuota)
			var token model.Token
			require.NoError(t, db.First(&token, tokenID).Error)
			assert.Equal(t, startingQuota-18, token.RemainQuota)
			assert.Equal(t, 18, token.UsedQuota)
		})
	}
}
