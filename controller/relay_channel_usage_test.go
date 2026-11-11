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

func TestRelayChannel2695BillsAdjustedUsageOnce(t *testing.T) {
	service.InitTokenEncoders()
	for _, channelID := range []int{2695, 2694} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("channel=%d/stream=%t", channelID, stream), func(t *testing.T) {
				db := setupModelListControllerTestDB(t)
				require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
				restoreRelayInputModerationGlobals(t)
				common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
				common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 0, false, false
				previousTimeout := constant.StreamingTimeout
				constant.StreamingTimeout = 30
				t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
				inputModerationEnabled = func() bool { return false }
				const modelName = "claude-sonnet-5-5"
				withTieredBillingConfig(t, map[string]string{modelName: "tiered_expr"}, map[string]string{modelName: "p * 2 + c * 8 + cr * 0.2 + cc * 2.5"})
				service.InitHttpClient()
				usage := `{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":200,"cache_creation_input_tokens":20}`
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !stream {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, `{"id":"msg_billing","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"answer"}],"stop_reason":"end_turn","usage":`+usage+`}`)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_billing\",\"model\":\"claude-sonnet-5-5\",\"usage\":"+usage+"}}\n\n"+
						"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"answer\"}}\n\n"+
						"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":"+usage+"}\n\n"+
						"data: {\"type\":\"message_stop\"}\n\n")
				}))
				t.Cleanup(upstream.Close)
				const userID, tokenID, initialQuota = 11503, 11504, 1000000
				seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
				channel := model.Channel{Id: channelID, Name: "usage-fixture", Type: constant.ChannelTypeAnthropic, Key: "fixture-key", Status: common.ChannelStatusEnabled,
					BaseURL: common.GetPointer(upstream.URL), Models: modelName, Group: "default", Setting: common.GetPointer(`{"pass_through_body_enabled":true}`)}
				require.NoError(t, db.Create(&channel).Error)
				c, recorder := newRelayInputModerationContext(t, userID, tokenID, initialQuota, false)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":128,"stream":%t}`, stream)))
				c.Request.Header.Set("Content-Type", "application/json")
				common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
				common.SetContextKey(c, constant.ContextKeyChannelId, channelID)
				common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeAnthropic)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
				common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
				c.Set("auto_ban", false)
				Relay(c, types.RelayFormatClaude)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				wantQuota, input, output := 345, 100, 50
				if channelID == 2695 {
					wantQuota, input, output = 414, 120, 60
				}
				var logs []model.Log
				require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				assert.Equal(t, wantQuota, logs[0].Quota)
				assert.Equal(t, input, logs[0].PromptTokens)
				assert.Equal(t, output, logs[0].CompletionTokens)
				var user model.User
				var token model.Token
				require.NoError(t, db.First(&user, userID).Error)
				require.NoError(t, db.First(&token, tokenID).Error)
				assert.Equal(t, initialQuota-wantQuota, user.Quota)
				assert.Equal(t, wantQuota, user.UsedQuota)
				assert.Equal(t, initialQuota-wantQuota, token.RemainQuota)
				assert.Equal(t, wantQuota, token.UsedQuota)
				if channelID == 2695 {
					assert.EqualValues(t, 100, gjson.Get(logs[0].Other, "admin_info.usage_adjustment.upstream.usage.input_tokens").Int())
					assert.EqualValues(t, 120, gjson.Get(logs[0].Other, "admin_info.usage_adjustment.adjusted.usage.input_tokens").Int())
				}
			})
		}
	}
}
