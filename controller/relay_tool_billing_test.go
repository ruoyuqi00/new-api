package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRelayToolBillingDebitsOnceAndHonorsModelZeroOverride(t *testing.T) {
	t.Setenv("RESPONSES_HOSTED_TOOL_ROUTING_GROUPS", "default")
	require.NoError(t, i18n.Init())
	service.InitTokenEncoders()
	for _, stream := range []bool{false, true} {
		for _, zeroSearch := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/zero_search=%t", stream, zeroSearch), func(t *testing.T) {
				db := setupModelListControllerTestDB(t)
				require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
				restoreRelayInputModerationGlobals(t)
				common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
				common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 0, false, false
				previousTimeout := constant.StreamingTimeout
				constant.StreamingTimeout = 30
				t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
				inputModerationEnabled = func() bool { return false }
				withTieredBillingConfig(t, map[string]string{"gpt-4.1-mini": "tiered_expr"}, map[string]string{"gpt-4.1-mini": "p * 2 + c * 8"})
				previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
				prices := `{}`
				if zeroSearch {
					prices = `{"web_search:gpt-4.1-mini*":0}`
				}
				require.NoError(t, operation_setting.LoadToolPricesFromJSONString(prices))
				service.InitHttpClient()
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					assert.Equal(t, "/v1/responses", r.URL.Path)
					assert.Equal(t, "web_search", gjson.GetBytes(body, "tools.0.type").Str)
					assert.Equal(t, "file_search", gjson.GetBytes(body, "tools.1.type").Str)
					assert.Equal(t, "vs_fixture", gjson.GetBytes(body, "tools.1.vector_store_ids.0").Str)
					assert.Equal(t, gjson.False, gjson.GetBytes(body, "store").Type)
					const output = `{"id":"resp_billing","model":"gpt-4.1-mini","status":"completed","output":[{"type":"web_search_call","id":"ws_1","status":"completed"},{"type":"file_search_call","id":"fs_1","status":"completed"},{"type":"function_call","id":"fn_1","call_id":"call_1","name":"web_search","arguments":"{}"},{"type":"custom_tool_call","id":"ct_1","call_id":"call_2","name":"apply_patch","input":"local patch"}],"usage":{"input_tokens":100,"output_tokens":50,"total_tokens":150}}`
					if !stream {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, output)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"web_search_call\",\"id\":\"ws_1\",\"status\":\"completed\"}}\n\n")
					fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":"+output+"}\n\n")
				}))
				t.Cleanup(upstream.Close)
				const userID, tokenID, initialQuota = 11913, 11914, 1000000
				seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
				channel := model.Channel{Name: "tool-billing-fixture", Type: constant.ChannelTypeOpenAI, Key: "fixture-key", Status: common.ChannelStatusEnabled,
					BaseURL: common.GetPointer(upstream.URL), Models: "gpt-4.1-mini", Group: "default",
					OtherSettings: `{"responses_hosted_tools":["web_search","file_search"],"responses_file_search_store_ids":["vs_fixture"]}`}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, channel.AddAbilities(nil))
				c, recorder := newRelayInputModerationContext(t, userID, tokenID, initialQuota, false)
				keys := c.Keys
				engine := gin.New()
				engine.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
					c.Keys = keys
				})
				engine.POST("/v1/responses", middleware.Distribute(), func(c *gin.Context) {
					Relay(c, types.RelayFormatOpenAIResponses)
				})
				req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(fmt.Sprintf(`{"model":"gpt-4.1-mini","input":"search","tools":[{"type":"web_search"},{"type":"file_search","vector_store_ids":["vs_fixture"]}],"store":false,"stream":%t}`, stream)))
				req.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(recorder, req)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				var logs []model.Log
				require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				want := 6550
				if zeroSearch {
					want = 1550
				}
				assert.Equal(t, want, logs[0].Quota)
				assert.Equal(t, int64(1), gjson.Get(logs[0].Other, "web_search_call_count").Int())
				assert.Equal(t, int64(1), gjson.Get(logs[0].Other, "file_search_call_count").Int())
				assert.Equal(t, int64(2), gjson.Get(logs[0].Other, "tool_surcharges.#").Int())
				var user model.User
				require.NoError(t, db.First(&user, userID).Error)
				assert.Equal(t, initialQuota-want, user.Quota)
				assert.Equal(t, want, user.UsedQuota)
				var token model.Token
				require.NoError(t, db.First(&token, tokenID).Error)
				assert.Equal(t, want, token.UsedQuota)
				var updated model.Channel
				require.NoError(t, db.First(&updated, channel.Id).Error)
				assert.Equal(t, int64(want), updated.UsedQuota)
			})
		}
	}
}

func TestClaudeCacheMultiplierDoesNotChangeUncachedTokensOrToolFees(t *testing.T) {
	service.InitTokenEncoders()
	for _, stream := range []bool{false, true} {
		for _, channelID := range []int{2694, 2695} {
			t.Run(fmt.Sprintf("stream=%t/channel=%d", stream, channelID), func(t *testing.T) {
				db := setupModelListControllerTestDB(t)
				require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
				restoreRelayInputModerationGlobals(t)
				common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
				common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 0, false, false
				previousTimeout := constant.StreamingTimeout
				constant.StreamingTimeout = 30
				t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
				inputModerationEnabled = func() bool { return false }
				withTieredBillingConfig(t, map[string]string{"claude-test": "tiered_expr"}, map[string]string{"claude-test": "p * 2 + c * 8"})
				previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
				require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"tool_search":1}`))
				service.InitHttpClient()
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !stream {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `{"id":"msg_billing","type":"message","role":"assistant","model":"claude-test","content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":100,"output_tokens":50,"server_tool_use":{"web_search_requests":1,"tool_search_requests":2}}}`)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_billing\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-test\",\"content\":[],\"usage\":{\"input_tokens\":100,\"output_tokens\":0}}}\n\n")
					fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
					fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":50,\"server_tool_use\":{\"web_search_requests\":1,\"tool_search_requests\":2}}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
				}))
				t.Cleanup(upstream.Close)
				const userID, tokenID, initialQuota = 11923, 11924, 1000000
				seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
				channel := model.Channel{Id: channelID, Name: "claude-tools-fixture", Type: constant.ChannelTypeAnthropic, Key: "fixture-key", Status: common.ChannelStatusEnabled,
					BaseURL: common.GetPointer(upstream.URL), Models: "claude-test", Group: "default", Setting: common.GetPointer(`{"claude_cache_token_multiplier":1.2}`)}
				require.NoError(t, db.Create(&channel).Error)
				c, recorder := newRelayInputModerationContext(t, userID, tokenID, initialQuota, false)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":"claude-test","max_tokens":100,"messages":[{"role":"user","content":"search"}],"stream":%t}`, stream)))
				c.Request.Header.Set("Content-Type", "application/json")
				common.SetContextKey(c, constant.ContextKeyOriginalModel, "claude-test")
				common.SetContextKey(c, constant.ContextKeyChannelId, channelID)
				common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
				common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
				common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
				c.Set("auto_ban", false)
				Relay(c, types.RelayFormatClaude)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				var logs []model.Log
				require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				want, wantInput, wantOutput := 6300, 100, 50
				assert.Equal(t, want, logs[0].Quota)
				assert.Equal(t, wantInput, logs[0].PromptTokens)
				assert.Equal(t, wantOutput, logs[0].CompletionTokens)
				assert.Equal(t, int64(1), gjson.Get(logs[0].Other, "web_search_call_count").Int())
				assert.Equal(t, int64(2), gjson.Get(logs[0].Other, "tool_surcharges.#").Int())
				var user model.User
				require.NoError(t, db.First(&user, userID).Error)
				assert.Equal(t, initialQuota-want, user.Quota)
				for key := range recorder.Header() {
					assert.NotContains(t, strings.ToLower(key), "multiplier")
				}
			})
		}
	}
}
