package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Removing adjustment at either the JSON or SSE upstream boundary must break
// the response, ledger, wallet, and token accounting assertions together.
func TestRelayConfiguredTokenMultiplierBillsOnceAcrossProtocols(t *testing.T) {
	service.InitTokenEncoders()
	for _, tc := range []struct {
		name, model, path, request, response, events, inputPath, outputPath string
		channelType                                                         int
		format                                                              types.RelayFormat
	}{
		{"GPT chat", "gpt-5", "/v1/chat/completions", `"messages":[{"role":"user","content":"hi"}]`,
			`{"id":"chat_fixture","object":"chat.completion","model":"gpt-5","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":300,"completion_tokens":50,"total_tokens":350,"prompt_tokens_details":{"cached_tokens":200}}}`,
			"data: {\"id\":\"chat_fixture\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"chat_fixture\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-5\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":300,\"completion_tokens\":50,\"total_tokens\":350,\"prompt_tokens_details\":{\"cached_tokens\":200}}}\n\ndata: [DONE]\n\n",
			"usage.prompt_tokens", "usage.completion_tokens", constant.ChannelTypeOpenAI, types.RelayFormatOpenAI},
		{"GPT Responses", "gpt-5", "/v1/responses", `"input":"hi"`,
			`{"id":"resp_fixture","object":"response","model":"gpt-5","status":"completed","output":[{"type":"message","id":"msg_fixture","role":"assistant","content":[{"type":"output_text","text":"answer"}]}],"usage":{"input_tokens":300,"output_tokens":50,"total_tokens":350,"input_tokens_details":{"cached_tokens":200}}}`,
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"answer\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_fixture\",\"object\":\"response\",\"model\":\"gpt-5\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":300,\"output_tokens\":50,\"total_tokens\":350,\"input_tokens_details\":{\"cached_tokens\":200}}}}\n\n",
			"usage.input_tokens", "usage.output_tokens", constant.ChannelTypeOpenAI, types.RelayFormatOpenAIResponses},
		{"Gemini native", "gemini-2.5-flash", "/v1beta/models/gemini-2.5-flash:generateContent", `"contents":[{"role":"user","parts":[{"text":"hi"}]}]`,
			`{"modelVersion":"gemini-2.5-flash","candidates":[{"content":{"role":"model","parts":[{"text":"answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":300,"candidatesTokenCount":40,"thoughtsTokenCount":10,"totalTokenCount":350,"cachedContentTokenCount":200}}`,
			"",
			"usageMetadata.promptTokenCount", "usageMetadata.candidatesTokenCount", constant.ChannelTypeGemini, types.RelayFormatGemini},
		{"Gemini chat", "gemini-2.5-flash", "/v1/chat/completions", `"messages":[{"role":"user","content":"hi"}]`,
			`{"modelVersion":"gemini-2.5-flash","candidates":[{"content":{"role":"model","parts":[{"text":"answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":300,"candidatesTokenCount":40,"thoughtsTokenCount":10,"totalTokenCount":350,"cachedContentTokenCount":200}}`,
			"",
			"usage.prompt_tokens", "usage.completion_tokens", constant.ChannelTypeGemini, types.RelayFormatOpenAI},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				db := setupModelListControllerTestDB(t)
				require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
				restoreRelayInputModerationGlobals(t)
				common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
				common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 0, false, false
				previousTimeout := constant.StreamingTimeout
				constant.StreamingTimeout = 30
				t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
				inputModerationEnabled = func() bool { return false }
				withTieredBillingConfig(t, map[string]string{tc.model: "tiered_expr"}, map[string]string{tc.model: "p * 2 + c * 8 + cr * 0.2"})
				service.InitHttpClient()
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					for key := range r.Header {
						assert.NotContains(t, strings.ToLower(key), "multiplier")
					}
					if !stream {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, tc.response)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					if tc.events != "" {
						fmt.Fprint(w, tc.events)
						return
					}
					fmt.Fprint(w, "data: "+tc.response+"\n\n")
				}))
				t.Cleanup(upstream.Close)
				const userID, tokenID, initialQuota, channelID = 11513, 11514, 1000000, 2801
				seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
				channel := model.Channel{Id: channelID, Name: "usage-fixture", Type: tc.channelType, Key: "fixture-key", Status: common.ChannelStatusEnabled,
					BaseURL: common.GetPointer(upstream.URL), Models: tc.model, Group: "default", Setting: common.GetPointer(`{"claude_cache_token_multiplier":1.2,"claude_input_output_token_multiplier":1.5}`)}
				require.NoError(t, db.Create(&channel).Error)
				c, recorder := newRelayInputModerationContext(t, userID, tokenID, initialQuota, false)
				path := tc.path
				if stream && tc.format == types.RelayFormatGemini {
					path = strings.ReplaceAll(path, ":generateContent", ":streamGenerateContent")
				}
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"model":%q,%s,"stream":%t,"stream_options":{"include_usage":true}}`, tc.model, tc.request, stream)))
				c.Request.Header.Set("Content-Type", "application/json")
				common.SetContextKey(c, constant.ContextKeyOriginalModel, tc.model)
				common.SetContextKey(c, constant.ContextKeyChannelId, channelID)
				common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
				common.SetContextKey(c, constant.ContextKeyChannelType, tc.channelType)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
				common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
				c.Set("auto_ban", false)
				Relay(c, tc.format)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				var logs []model.Log
				require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				assert.Equal(t, 474, logs[0].Quota)
				assert.Equal(t, 390, logs[0].PromptTokens)
				assert.Equal(t, 75, logs[0].CompletionTokens)
				assert.EqualValues(t, 240, gjson.Get(logs[0].Other, "cache_tokens").Int())
				assert.True(t, gjson.Get(logs[0].Other, "admin_info.usage_adjustment").Exists())
				var user model.User
				var token model.Token
				require.NoError(t, db.First(&user, userID).Error)
				require.NoError(t, db.First(&token, tokenID).Error)
				assert.Equal(t, initialQuota-474, user.Quota)
				assert.Equal(t, 474, user.UsedQuota)
				assert.Equal(t, initialQuota-474, token.RemainQuota)
				assert.Equal(t, 474, token.UsedQuota)
				for key := range recorder.Header() {
					assert.NotContains(t, strings.ToLower(key), "multiplier")
				}
				assert.NotContains(t, recorder.Body.String(), "multiplier")
				assert.NotContains(t, recorder.Body.String(), "usage_adjustment")
				if !stream {
					assert.EqualValues(t, 390, gjson.Get(recorder.Body.String(), tc.inputPath).Int())
					wantOutput := 75
					if tc.format == types.RelayFormatGemini {
						wantOutput = 60
					}
					assert.EqualValues(t, wantOutput, gjson.Get(recorder.Body.String(), tc.outputPath).Int())
				}
				publicLogs, err := model.GetLogByTokenId(tokenID)
				require.NoError(t, err)
				require.Len(t, publicLogs, 1)
				assert.NotContains(t, publicLogs[0].Other, "usage_adjustment")
			})
		}
	}
}
