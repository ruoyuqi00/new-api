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
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRelayChatCustomToolRoundTripUsesOneSettlement(t *testing.T) {
	service.InitTokenEncoders()
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 0, false, false
			previousTimeout := constant.StreamingTimeout
			constant.StreamingTimeout = 30
			t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
			inputModerationEnabled = func() bool { return false }
			previousPolicy := model_setting.GetGlobalSettings().ChatCompletionsToResponsesPolicy
			model_setting.GetGlobalSettings().ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{Enabled: true, AllChannels: true, ModelPatterns: []string{"^gpt-4.1-mini$"}}
			t.Cleanup(func() { model_setting.GetGlobalSettings().ChatCompletionsToResponsesPolicy = previousPolicy })
			withTieredBillingConfig(t, map[string]string{"gpt-4.1-mini": "tiered_expr"}, map[string]string{"gpt-4.1-mini": "p * 2 + c * 8"})
			service.InitHttpClient()
			captured := make(chan string, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, "fixture body", http.StatusBadRequest)
					return
				}
				captured <- r.URL.Path + "\n" + string(body)
				const output = `{"id":"resp_tools","model":"gpt-4.1-mini","status":"completed","output":[{"type":"custom_tool_call","id":"ct_next","call_id":"call_next","name":"apply_patch","input":"*** next patch ***"}],"usage":{"input_tokens":100,"output_tokens":50,"total_tokens":150}}`
				if !stream {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, output)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":"+output+"}\n\n")
			}))
			t.Cleanup(upstream.Close)
			const userID, tokenID, initialQuota = 11903, 11904, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, initialQuota)
			channel := model.Channel{Name: "tool-fixture", Type: constant.ChannelTypeOpenAI, Key: "fixture-key", Status: common.ChannelStatusEnabled,
				BaseURL: common.GetPointer(upstream.URL), Models: "gpt-4.1-mini", Group: "default"}
			require.NoError(t, db.Create(&channel).Error)
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, initialQuota, false)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":"gpt-4.1-mini","messages":[{"role":"assistant","tool_calls":[{"id":"call_old","type":"custom","custom":{"name":"apply_patch","input":"old patch"}}]},{"role":"tool","tool_call_id":"call_old","content":"applied"}],"tools":[{"type":"custom","custom":{"name":"apply_patch","format":{"type":"text"}}}],"stream":%t}`, stream)))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4.1-mini")
			common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-key")
			c.Set("auto_ban", false)
			Relay(c, types.RelayFormatOpenAI)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			request := <-captured
			path, body, ok := strings.Cut(request, "\n")
			require.True(t, ok)
			assert.Equal(t, "/v1/responses", path)
			assert.Equal(t, "apply_patch", gjson.Get(body, "tools.0.name").String())
			assert.Equal(t, "custom_tool_call", gjson.Get(body, "input.1.type").String())
			assert.Equal(t, "custom_tool_call_output", gjson.Get(body, "input.2.type").String())
			assert.Contains(t, recorder.Body.String(), `"type":"custom"`)
			assert.Contains(t, recorder.Body.String(), `"name":"apply_patch"`)
			assert.Contains(t, recorder.Body.String(), "*** next patch ***")
			var logs []model.Log
			require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, 300, logs[0].Quota)
			var user model.User
			require.NoError(t, db.First(&user, userID).Error)
			assert.Equal(t, initialQuota-300, user.Quota)
		})
	}
}
