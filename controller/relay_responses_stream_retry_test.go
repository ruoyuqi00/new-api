package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayGPTStreamRetriesOtherChannelsWithSingleUserSettlement(t *testing.T) {
	for caseIndex, test := range []struct {
		name                                  string
		succeeds, middleHTTPError, promptRule bool
	}{
		{name: "eventual_success", succeeds: true},
		{name: "all_stream_failures"},
		{name: "mixed_http_and_stream_failures", middleHTTPError: true},
		{name: "prompt_rule_retries_second_target_before_priority", succeeds: true, promptRule: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}, &model.PromptRoutingUsage{}))
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 3, false, false
			oldTimeout, oldRecovery := constant.StreamingTimeout, constant.StreamUsageDrainEnabled
			constant.StreamingTimeout, constant.StreamUsageDrainEnabled = 30, true
			t.Cleanup(func() { constant.StreamingTimeout, constant.StreamUsageDrainEnabled = oldTimeout, oldRecovery })
			inputModerationEnabled = func() bool { return false }
			withTieredBillingConfig(t, map[string]string{"gpt-4.1-mini": "tiered_expr"}, map[string]string{"gpt-4.1-mini": "p * 2 + c * 8"})
			service.InitHttpClient()
			var calls [5]atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index, err := strconv.Atoi(strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")[0])
				require.NoError(t, err)
				require.GreaterOrEqual(t, index, 0)
				require.Less(t, index, len(calls))
				calls[index].Add(1)
				if test.middleHTTPError && index == 1 {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadGateway)
					fmt.Fprint(w, `{"error":{"message":"upstream failed","type":"server_error"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_attempt_%d\"}}\n\n", index)
				if test.succeeds && index > 0 {
					fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_success\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n")
					return
				}
				fmt.Fprint(w, "data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n")
			}))
			t.Cleanup(upstream.Close)
			const userID, tokenID, startingQuota = 9201, 9202, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, startingQuota)
			var initial model.Channel
			for i := range calls {
				priority := int64(100 - i)
				channel := model.Channel{Id: 93000 + caseIndex*10 + i, Name: fmt.Sprintf("retry-%d", i), Type: constant.ChannelTypeOpenAI,
					Key: "local-fixture", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(fmt.Sprintf("%s/%d", upstream.URL, i)),
					Models: "gpt-4.1-mini", Group: "default", Priority: &priority}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "gpt-4.1-mini", ChannelId: channel.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
				if i == 0 {
					initial = channel
				}
			}
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, startingQuota, false)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-4.1-mini","input":"hi","stream":true,"max_output_tokens":128}`))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("User-Agent", "codex-cli")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4.1-mini")
			common.SetContextKey(c, constant.ContextKeyChannelId, initial.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, initial.GetBaseURL())
			common.SetContextKey(c, constant.ContextKeyChannelKey, "local-fixture")
			c.Set("auto_ban", false)
			if test.promptRule {
				service.SetPromptRoutingMatch(c, &service.PromptRouteMatch{Rule: operation_setting.PromptRoutingRule{ID: "retry-cap", LimitEnabled: true, MaxRequests: 1, Name: "draft-routing", ChannelIDs: []int{initial.Id, initial.Id + 2}}, Groups: []string{"default"}})
				selected, _ := service.NextPromptRoutingChannel(&service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "gpt-4.1-mini", RequestPath: "/v1/responses"})
				require.NotNil(t, selected)
				require.Equal(t, initial.Id, selected.Id)
				service.MarkPromptRoutingChannelSelected(c, initial.Id)
			}
			Relay(c, types.RelayFormatOpenAIResponses)
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Find(&logs).Error)
			assert.EqualValues(t, 5, calls[0].Load())
			if test.promptRule {
				assert.Zero(t, calls[1].Load(), "rule fallback precedes ordinary priority")
			} else {
				assert.EqualValues(t, 1, calls[1].Load())
			}
			assert.Zero(t, calls[3].Load(), "only one other channel may be attempted")
			assert.Zero(t, calls[4].Load())
			assert.NotContains(t, recorder.Body.String(), "resp_attempt_0")
			if test.succeeds {
				if test.promptRule {
					assert.EqualValues(t, 1, calls[2].Load())
				} else {
					assert.Zero(t, calls[2].Load())
				}
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Contains(t, recorder.Body.String(), "event: response.completed")
				assert.NotContains(t, recorder.Body.String(), "event: response.incomplete")
				require.Len(t, logs, 1)
				assert.Equal(t, 18, logs[0].Quota)
				if test.promptRule {
					var other map[string]interface{}
					require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
					admin, ok := other["admin_info"].(map[string]interface{})
					require.True(t, ok)
					metadata, ok := admin["prompt_routing"].(map[string]interface{})
					require.True(t, ok)
					assert.EqualValues(t, initial.Id+2, metadata["channel_id"])
					assert.Equal(t, false, metadata["fallback"])
					var usage model.PromptRoutingUsage
					require.NoError(t, db.First(&usage).Error)
					assert.EqualValues(t, 1, usage.Used, "the external request's retries share one preference allowance")
				}
				var user model.User
				require.NoError(t, db.First(&user, userID).Error)
				assert.Equal(t, startingQuota-18, user.Quota)
				assert.Equal(t, 18, user.UsedQuota)
			} else {
				assert.Zero(t, calls[2].Load(), "the failed fallback must not trigger another channel")
				assert.Equal(t, http.StatusBadGateway, recorder.Code)
				assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")
				assert.Empty(t, logs)
				require.Eventually(t, func() bool {
					var user model.User
					var token model.Token
					return db.First(&user, userID).Error == nil && db.First(&token, tokenID).Error == nil &&
						user.Quota == startingQuota && user.UsedQuota == 0 && token.RemainQuota == startingQuota && token.UsedQuota == 0
				}, time.Second, time.Millisecond, "failed unpublished attempts must release the original reservation")
			}
		})
	}
}
