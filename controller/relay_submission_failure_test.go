package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnconfirmedTextSubmissionRefundsWithoutReplayOrSyntheticUsage(t *testing.T) {
	service.InitTokenEncoders()
	for _, test := range []struct {
		name, path, model, body string
		channelType             int
		format                  types.RelayFormat
		timeout, success        bool
		heartbeat               bool
	}{
		{name: "GPT Responses", path: "/v1/responses", model: "gpt-4.1-mini", body: `{"model":"gpt-4.1-mini","input":"hi","stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAIResponses},
		{name: "Gemini generate", path: "/v1beta/models/gemini-2.5-flash:generateContent", model: "gemini-2.5-flash", body: `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, channelType: constant.ChannelTypeGemini, format: types.RelayFormatGemini},
		{name: "Gemini header timeout", path: "/v1beta/models/gemini-2.5-flash:generateContent", model: "gemini-2.5-flash", body: `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, channelType: constant.ChannelTypeGemini, format: types.RelayFormatGemini, timeout: true},
		{name: "Gemini authoritative success", path: "/v1beta/models/gemini-2.5-flash:generateContent", model: "gemini-2.5-flash", body: `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, channelType: constant.ChannelTypeGemini, format: types.RelayFormatGemini, success: true},
		{name: "Claude Messages", path: "/v1/messages", model: "claude-opus-4-6", body: `{"model":"claude-opus-4-6","messages":[{"role":"user","content":"hi"}],"max_tokens":128,"stream":true}`, channelType: constant.ChannelTypeAnthropic, format: types.RelayFormatClaude},
		{name: "Responses after heartbeat", path: "/v1/responses", model: "gpt-4.1-mini", body: `{"model":"gpt-4.1-mini","input":"hi","stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAIResponses, heartbeat: true},
		{name: "Chat after heartbeat", path: "/v1/chat/completions", model: "gpt-4.1-mini", body: `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`, channelType: constant.ChannelTypeOpenAI, format: types.RelayFormatOpenAI, heartbeat: true},
		{name: "Gemini after heartbeat", path: "/v1beta/models/gemini-2.5-flash:streamGenerateContent", model: "gemini-2.5-flash", body: `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, channelType: constant.ChannelTypeGemini, format: types.RelayFormatGemini, heartbeat: true},
		{name: "Claude after heartbeat", path: "/v1/messages", model: "claude-opus-4-6", body: `{"model":"claude-opus-4-6","messages":[{"role":"user","content":"hi"}],"max_tokens":128,"stream":true}`, channelType: constant.ChannelTypeAnthropic, format: types.RelayFormatClaude, heartbeat: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 3, false, false
			inputModerationEnabled = func() bool { return false }
			withTieredBillingConfig(t, map[string]string{test.model: "tiered_expr"}, map[string]string{test.model: "p * 2 + c * 8 + cr * 0.2"})
			service.InitHttpClient()
			previousTimeout := common.GeminiNonStreamResponseHeaderTimeout
			common.GeminiNonStreamResponseHeaderTimeout = 1
			t.Cleanup(func() { common.GeminiNonStreamResponseHeaderTimeout = previousTimeout })
			release := make(chan struct{})
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, err := io.Copy(io.Discard, r.Body)
				require.NoError(t, err)
				if test.timeout {
					select {
					case <-r.Context().Done():
					case <-release:
					}
					return
				}
				if test.success {
					w.Header().Set("Content-Type", "application/json")
					_, err = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":20,"cachedContentTokenCount":40,"totalTokenCount":120}}`)
					require.NoError(t, err)
					return
				}
				connection, _, err := w.(http.Hijacker).Hijack()
				require.NoError(t, err)
				require.NoError(t, connection.Close())
			}))
			t.Cleanup(upstream.Close)
			t.Cleanup(func() { close(release) })
			const userID, tokenID, quota = 11501, 11502, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, quota)
			channel := model.Channel{Name: "submission-fixture", Type: test.channelType, Key: "local-fixture", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(upstream.URL), Models: test.model, Group: "default"}
			require.NoError(t, db.Create(&channel).Error)
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, quota, false)
			c.Request = httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, test.model)
			common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, test.channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelKey, "local-fixture")
			c.Set("auto_ban", false)
			if test.heartbeat {
				helper.SetEventStreamHeaders(c)
				require.NoError(t, helper.PingData(c))
			}

			Relay(c, test.format)

			assert.EqualValues(t, 1, calls.Load(), "an uncertain submission must never be replayed")
			expectedQuota := 0
			if test.heartbeat {
				assert.Equal(t, http.StatusOK, recorder.Code, "the heartbeat already committed the HTTP status")
				assert.Contains(t, recorder.Header().Get("Content-Type"), "text/event-stream")
				assert.Contains(t, recorder.Body.String(), "\ndata: ", "SSE clients need a framed error event")
				if test.format == types.RelayFormatClaude || test.format == types.RelayFormatOpenAIResponses {
					assert.Contains(t, recorder.Body.String(), "event: error\n")
				}
				for _, line := range strings.Split(recorder.Body.String(), "\n") {
					if strings.HasPrefix(line, "data: ") {
						var data map[string]any
						require.NoError(t, common.UnmarshalJsonStr(strings.TrimPrefix(line, "data: "), &data))
						if test.format == types.RelayFormatOpenAIResponses {
							assert.Equal(t, "error", data["type"])
							assert.Equal(t, "do_request_failed", data["code"])
						} else {
							assert.NotEmpty(t, data["error"])
						}
					}
				}
			} else if test.success {
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Contains(t, recorder.Body.String(), "hello")
				expectedQuota = 144
			} else if test.timeout {
				assert.Equal(t, http.StatusGatewayTimeout, recorder.Code)
				assert.Contains(t, recorder.Body.String(), "timed out before responding")
			} else {
				assert.GreaterOrEqual(t, recorder.Code, 400)
			}
			assert.NotContains(t, recorder.Body.String(), `"output_tokens":1`)
			assert.NotContains(t, recorder.Body.String(), `"completion_tokens":1`)
			assert.NotContains(t, recorder.Body.String(), "response.incomplete")
			assert.NotContains(t, recorder.Body.String(), upstream.URL)
			var user model.User
			require.NoError(t, db.First(&user, userID).Error)
			assert.Equal(t, quota-expectedQuota, user.Quota)
			assert.Equal(t, expectedQuota, user.UsedQuota)
			var token model.Token
			require.NoError(t, db.First(&token, tokenID).Error)
			assert.Equal(t, quota-expectedQuota, token.RemainQuota)
			assert.Equal(t, expectedQuota, token.UsedQuota)
			var count int64
			require.NoError(t, db.Model(&model.Log{}).Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Count(&count).Error)
			if test.success {
				assert.EqualValues(t, 1, count)
				var log model.Log
				require.NoError(t, db.Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).First(&log).Error)
				assert.Equal(t, expectedQuota, log.Quota)
				assert.Equal(t, 100, log.PromptTokens)
				assert.Equal(t, 20, log.CompletionTokens)
			} else {
				assert.Zero(t, count)
			}
		})
	}
}
