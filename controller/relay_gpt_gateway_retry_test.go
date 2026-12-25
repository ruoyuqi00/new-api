package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayGPTGatewayRotatesChannelsBeforeRepeatingOrigin(t *testing.T) {
	service.InitTokenEncoders()
	for caseIndex, test := range []struct {
		name               string
		status             int
		firstStatus        int
		originSuccess      int
		fallbackSuccess    bool
		thirdSuccess       bool
		fallbackStatus     int
		thirdGroup         string
		autoGroup          bool
		fallbackFull       bool
		singleChannel      bool
		originAccountPool  bool
		poolAccountSuccess bool
		streamFailure      bool
		incomplete         bool
		streamErrorCode    string
		waitHeartbeat      bool
		waitHeaders        bool
		startupEvents      string
		requestPath        string
		nonStream          bool
		defaultCooldown    bool
		modelName          string
		extraJSON          string
		paramOverride      string
		passThrough        bool
		disableRetries     bool
		viaResponses       bool
		usageDrainDisabled bool
		withoutAcceptance  bool
		remoteCompaction   bool
		memoryCache        bool
		disableOrigin      bool
		maxRetries         *int
		wantCalls          []string
		wantSuccess        bool
		wantStatus         int
	}{
		{name: "502_recovers_on_third_original_retry", singleChannel: true, status: 502, originSuccess: 4, wantCalls: []string{"origin", "origin", "origin", "origin"}, wantSuccess: true},
		{name: "503_recovers_on_second_original_retry", singleChannel: true, status: 503, originSuccess: 3, wantCalls: []string{"origin", "origin", "origin"}, wantSuccess: true},
		{name: "502_switches_immediately", status: 502, fallbackSuccess: true, memoryCache: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "503_exhausts_shared_budget", status: 503, wantCalls: []string{"origin", "fallback", "must-not-call", "origin", "origin", "origin"}},
		{name: "third_channel_recovers_after_mixed_errors", status: 502, fallbackStatus: 429, thirdSuccess: true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "500_uses_same_rotation_budget", status: 500, thirdSuccess: true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "500_exhausts_shared_budget", status: 500, wantCalls: []string{"origin", "fallback", "must-not-call", "origin", "origin", "origin"}},
		{name: "529_uses_same_rotation_budget", status: 529, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "upstream_401_switches_without_repeating_bad_credential", status: 401, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "other_group_cannot_be_used_as_fallback", status: 502, thirdGroup: "private-other", thirdSuccess: true, wantCalls: []string{"origin", "fallback", "origin", "origin", "origin", "origin"}},
		{name: "auto_key_stays_in_selected_group", autoGroup: true, status: 502, thirdGroup: "private-other", thirdSuccess: true, wantCalls: []string{"origin", "fallback", "origin", "origin", "origin", "origin"}},
		{name: "full_alternative_is_skipped_without_exceeding_capacity", status: 502, fallbackFull: true, thirdSuccess: true, wantCalls: []string{"origin", "must-not-call"}, wantSuccess: true},
		{name: "permanent_origin_failure_is_not_repeated", status: 401, singleChannel: true, wantCalls: []string{"origin"}},
		{name: "unsupported_origin_is_not_repeated", status: 501, singleChannel: true, wantCalls: []string{"origin"}},
		{name: "unsupported_http_version_is_not_repeated", status: 505, singleChannel: true, wantCalls: []string{"origin"}},
		{name: "unsupported_origin_can_fail_over", status: 501, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "pool_401_tries_another_account", status: 401, singleChannel: true, originAccountPool: true, poolAccountSuccess: true, wantCalls: []string{"origin/bad", "origin/healthy"}, wantSuccess: true},
		{name: "pool_401_prefers_other_channels_before_another_account", status: 401, originAccountPool: true, poolAccountSuccess: true, wantCalls: []string{"origin/bad", "fallback", "must-not-call", "origin/healthy"}, wantSuccess: true},
		{name: "pool_401_does_not_repeat_failed_accounts", status: 401, singleChannel: true, originAccountPool: true, wantCalls: []string{"origin/bad", "origin/healthy"}},
		{name: "pool_stream_failure_tries_another_account", streamFailure: true, singleChannel: true, originAccountPool: true, poolAccountSuccess: true, wantCalls: []string{"origin/bad", "origin/healthy"}, wantSuccess: true},
		{name: "disabled_single_origin_is_not_retried", status: 502, singleChannel: true, disableOrigin: true, wantCalls: []string{"origin"}},
		{name: "client_400_is_not_retried", status: 400, wantCalls: []string{"origin"}, wantStatus: 400},
		{name: "gateway_timeout_is_not_blindly_replayed", status: 504, wantCalls: []string{"origin"}, wantStatus: 504},
		{name: "edge_timeout_is_not_blindly_replayed", status: 524, wantCalls: []string{"origin"}, wantStatus: 524},
		{name: "stateful_response_chain_is_not_replayed", status: 502, extraJSON: `,"previous_response_id":"resp_existing"`, wantCalls: []string{"origin"}, wantStatus: 502},
		{name: "provider_conversation_is_not_replayed", status: 502, extraJSON: `,"conversation":"conv_existing"`, wantCalls: []string{"origin"}, wantStatus: 502},
		{name: "single_channel_gets_five_retries_without_seventh_dispatch", status: 502, singleChannel: true, wantCalls: []string{"origin", "origin", "origin", "origin", "origin", "origin"}},
		{name: "single_channel_recovers_on_fifth_retry", status: 503, singleChannel: true, originSuccess: 6, wantCalls: []string{"origin", "origin", "origin", "origin", "origin", "origin"}, wantSuccess: true},
		{name: "configured_two_retries", status: 502, maxRetries: common.GetPointer(2), thirdSuccess: true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "configured_zero_disables_gpt_retries", status: 502, maxRetries: common.GetPointer(0), wantCalls: []string{"origin"}},
		{name: "unpublished_stream_obeys_new_budget", streamFailure: true, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "unknown_failure_switches_channel_with_one_charge", streamFailure: true, streamErrorCode: "unknown_error", fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "rate_limited_stream_switches_channel_with_one_charge", streamFailure: true, streamErrorCode: "rate_limit_exceeded", fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "timeout_terminal_switches_channel_with_one_charge", streamFailure: true, streamErrorCode: "upstream_timeout", fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "unknown_stream_exhausts_shared_budget", streamFailure: true, streamErrorCode: "unknown_error", maxRetries: common.GetPointer(2), wantCalls: []string{"origin", "fallback", "must-not-call"}},
		{name: "unknown_incomplete_obeys_shared_budget", streamFailure: true, incomplete: true,
			startupEvents: "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"reasoning\",\"summary\":[]}}\n\n",
			thirdSuccess:  true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "remote_compaction_retries_unpublished_response", streamFailure: true, incomplete: true, remoteCompaction: true,
			fallbackSuccess: true,
			wantCalls:       []string{"origin", "fallback"}, wantSuccess: true},
		{name: "remote_compaction_feature_does_not_replay_response_chain", status: 502, remoteCompaction: true,
			extraJSON: `,"previous_response_id":"resp_existing"`, wantCalls: []string{"origin"}, wantStatus: 502},
		{name: "remote_compaction_feature_does_not_replay_background", status: 502, remoteCompaction: true,
			passThrough: true, extraJSON: `,"background":true`, wantCalls: []string{"origin"}, wantStatus: 502},
		{name: "remote_compaction_feature_respects_final_override", status: 502, remoteCompaction: true,
			paramOverride: `{"previous_response_id":"resp_existing"}`, wantCalls: []string{"origin"}, wantStatus: 502},
		{name: "remote_compaction_heartbeat_recovers_with_one_charge", streamFailure: true, incomplete: true, remoteCompaction: true, waitHeartbeat: true,
			fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "remote_compaction_preheader_failure_returns_sse_error", status: 502, remoteCompaction: true, waitHeaders: true,
			maxRetries: common.GetPointer(0), wantCalls: []string{"origin"}},
		{name: "custom_tools_and_background_false_are_replayable", singleChannel: true, streamFailure: true, incomplete: true, passThrough: true,
			extraJSON: `,"background":false,"tools":[{"type":"custom","name":"apply_patch"}]`, originSuccess: 2,
			wantCalls: []string{"origin", "origin"}, wantSuccess: true},
		{name: "heartbeat_only_preserves_retry_and_single_charge", singleChannel: true, streamFailure: true, incomplete: true, waitHeartbeat: true,
			originSuccess: 2, wantCalls: []string{"origin", "origin"}, wantSuccess: true},
		{name: "heartbeat_retry_exhaustion_returns_one_stream_error", streamFailure: true, incomplete: true, waitHeartbeat: true,
			maxRetries: common.GetPointer(2), wantCalls: []string{"origin", "fallback", "must-not-call"}},
		{name: "chat_completions_retries_502", status: 502, fallbackSuccess: true, requestPath: "/v1/chat/completions", nonStream: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "nonstream_responses_retry_503", status: 503, thirdSuccess: true, nonStream: true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "repeat_does_not_clear_shared_cooldown", singleChannel: true, status: 502, originSuccess: 4, defaultCooldown: true, wantCalls: []string{"origin", "origin", "origin", "origin"}, wantSuccess: true},
		{name: "non_gpt_uses_legacy_fallback", modelName: "other-text-model", status: 502, nonStream: true, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "429_uses_legacy_fallback", status: 429, nonStream: true, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "mixed_statuses_share_one_budget", firstStatus: 429, status: 502, thirdSuccess: true, wantCalls: []string{"origin", "fallback", "must-not-call"}, wantSuccess: true},
		{name: "retry_disabled_is_respected", disableRetries: true, status: 502, wantCalls: []string{"origin"}},
		{name: "audio_model_uses_legacy_fallback", modelName: "gpt-4o-audio-preview", requestPath: "/v1/chat/completions", nonStream: true, status: 502, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "passthrough_audio_uses_legacy_fallback", requestPath: "/v1/chat/completions", nonStream: true, passThrough: true, extraJSON: `,"modalities":["text","audio"],"audio":{"voice":"alloy","format":"wav"}`, status: 502, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "override_audio_uses_legacy_fallback", requestPath: "/v1/chat/completions", nonStream: true, paramOverride: `{"modalities":["text","audio"],"audio":{"voice":"alloy","format":"wav"}}`, status: 502, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "builtin_search_uses_legacy_fallback", requestPath: "/v1/chat/completions", nonStream: true, extraJSON: `,"web_search_options":{}`, status: 502, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "chat_converted_to_responses_rotates", requestPath: "/v1/chat/completions", nonStream: true, viaResponses: true, status: 502, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "converted_stream_rejection_without_drain_retries", requestPath: "/v1/chat/completions", viaResponses: true, streamFailure: true, usageDrainDisabled: true, withoutAcceptance: true, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
		{name: "disabled_origin_is_not_forced_enabled", status: 502, disableOrigin: true, fallbackSuccess: true, wantCalls: []string{"origin", "fallback"}, wantSuccess: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			modelName := test.modelName
			if modelName == "" {
				modelName = "gpt-4.1-mini"
			}
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}, &model.ProviderAccount{}))
			if test.maxRetries != nil {
				require.NoError(t, db.AutoMigrate(&model.Option{}))
				previousOptions := common.OptionMap
				common.OptionMap = make(map[string]string)
				t.Cleanup(func() { common.OptionMap = previousOptions })
				cfg := config.GlobalConfig.Get("gpt_retry_setting")
				previous, err := config.ConfigToMap(cfg)
				require.NoError(t, err)
				t.Cleanup(func() {
					common.OptionMapRWMutex.Lock()
					defer common.OptionMapRWMutex.Unlock()
					require.NoError(t, config.UpdateConfigFromMap(cfg, previous))
				})
				require.NoError(t, model.UpdateOption("gpt_retry_setting.max_retries", fmt.Sprint(*test.maxRetries)))
			}
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 3, false, false
			if test.disableRetries {
				common.RetryTimes = 0
			}
			previousRecovery, previousTimeout := constant.StreamUsageDrainEnabled, constant.StreamingTimeout
			constant.StreamUsageDrainEnabled, constant.StreamingTimeout = !test.usageDrainDisabled, 30
			t.Cleanup(func() {
				constant.StreamUsageDrainEnabled, constant.StreamingTimeout = previousRecovery, previousTimeout
			})
			inputModerationEnabled = func() bool { return false }
			global := model_setting.GetGlobalSettings()
			previousGlobal := *global
			global.PassThroughRequestEnabled = false
			global.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{Enabled: test.viaResponses, AllChannels: true, ModelPatterns: []string{".*"}}
			t.Cleanup(func() { *global = previousGlobal })
			withTieredBillingConfig(t, map[string]string{modelName: "tiered_expr"}, map[string]string{modelName: "p * 2 + c * 8"})
			service.InitHttpClient()
			general := operation_setting.GetGeneralSetting()
			previousGeneral := *general
			general.PingIntervalEnabled, general.PingIntervalSeconds = test.waitHeartbeat && !test.remoteCompaction, 1
			t.Cleanup(func() { *general = previousGeneral })
			heartbeatFlushed := make(chan struct{})
			var mu sync.Mutex
			var calls []string
			originCalls := 0
			channels := make(map[string]*model.Channel)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if !assert.NoError(t, err) {
					return
				}
				assert.Contains(t, string(body), "retry the same request")
				name := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")[0]
				competingLease, acquired, err := model.AcquireChannelPoolLease(channels[name])
				assert.NoError(t, err)
				assert.False(t, acquired, "every dispatched attempt must occupy its channel's only concurrency slot")
				competingLease.Release()
				mu.Lock()
				callName := name
				if name == "origin" && test.originAccountPool {
					callName += "/" + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer pool-")
				}
				calls = append(calls, callName)
				if name == "origin" {
					originCalls++
				}
				success := name == "origin" && test.originSuccess > 0 && originCalls == test.originSuccess || name == "fallback" && test.fallbackSuccess || name == "must-not-call" && test.thirdSuccess
				if name == "origin" && test.poolAccountSuccess && r.Header.Get("Authorization") == "Bearer pool-healthy" {
					success = true
				}
				mu.Unlock()
				if test.waitHeaders && name == "origin" && originCalls == 1 {
					select {
					case <-heartbeatFlushed:
					case <-r.Context().Done():
						return
					case <-time.After(15 * time.Second):
						assert.Fail(t, "remote compaction did not keep the client alive while waiting for headers")
						return
					}
				}
				if !success && !test.streamFailure {
					if name == "origin" && test.disableOrigin {
						assert.NoError(t, db.Model(&model.Channel{}).Where("id = ?", channels[name].Id).Update("status", common.ChannelStatusManuallyDisabled).Error)
					}
					w.Header().Set("Content-Type", "application/json")
					status := test.status
					if name == "fallback" && test.fallbackStatus != 0 {
						status = test.fallbackStatus
					}
					if name == "origin" && originCalls == 1 && test.firstStatus != 0 {
						status = test.firstStatus
					}
					w.WriteHeader(status)
					fmt.Fprint(w, `{"error":{"type":"server_error","message":"temporarily unavailable"}}`)
					return
				}
				if success && test.nonStream {
					w.Header().Set("Content-Type", "application/json")
					if test.requestPath == "/v1/chat/completions" && !test.viaResponses {
						fmt.Fprint(w, `{"id":"chat_success","model":"gpt-4.1-mini","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`)
					} else {
						fmt.Fprint(w, `{"id":"resp_success","model":"gpt-4.1-mini","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"success"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`)
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if !success {
					if !test.withoutAcceptance {
						fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_failed_private\"}}\n\n")
					}
					if test.waitHeartbeat && name == "origin" && originCalls == 1 {
						w.(http.Flusher).Flush()
						timer := time.NewTimer(15 * time.Second)
						defer timer.Stop()
						select {
						case <-heartbeatFlushed:
						case <-r.Context().Done():
							return
						case <-timer.C:
							assert.Fail(t, "client did not receive a keepalive before the upstream failure")
							return
						}
					}
					fmt.Fprint(w, test.startupEvents)
					if test.incomplete {
						fmt.Fprint(w, "data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"unknown\"},\"output\":[{\"type\":\"reasoning\",\"summary\":[]}]}}\n\n")
					} else {
						code := test.streamErrorCode
						if code == "" {
							code = "server_error"
						}
						fmt.Fprintf(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":%q}}}\n\n", code)
					}
					return
				}
				fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_success\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n")
			}))
			t.Cleanup(upstream.Close)
			const userID, tokenID, quota = 9401, 9402, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, quota)
			var origin model.Channel
			for index, name := range []string{"origin", "fallback", "must-not-call"} {
				if test.singleChannel && index > 0 {
					continue
				}
				priority := int64(100 - index)
				group := "default"
				if index == 2 && test.thirdGroup != "" {
					group = test.thirdGroup
				}
				channel := model.Channel{Id: 97000 + caseIndex*10 + index, Name: name, Type: constant.ChannelTypeOpenAI, Key: "local-retry-fixture", Status: common.ChannelStatusEnabled,
					BaseURL: common.GetPointer(upstream.URL + "/" + name), Models: modelName, Group: group, Priority: &priority, OtherSettings: `{"channel_pool_cooldown_seconds":-1,"channel_pool_concurrency_limit":1,"responses_hosted_tools":["web_search"]}`}
				if test.passThrough {
					channel.Setting = common.GetPointer(`{"pass_through_body_enabled":true}`)
				}
				if test.paramOverride != "" {
					channel.ParamOverride = &test.paramOverride
				}
				if test.defaultCooldown {
					channel.OtherSettings = `{"channel_pool_concurrency_limit":1}`
				}
				require.NoError(t, db.Create(&channel).Error)
				channels[name] = &channel
				require.NoError(t, db.Create(&model.Ability{Group: group, Model: modelName, ChannelId: channel.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
				if index == 0 {
					origin = channel
				}
			}
			if test.originAccountPool {
				pool := model.AccountPool{Name: "retry-pool", AdapterType: constant.ChannelTypeOpenAI, Group: "default", Status: model.AccountPoolStatusEnabled}
				require.NoError(t, db.Create(&pool).Error)
				require.NoError(t, db.Create(&[]model.ProviderAccount{
					{PoolId: pool.Id, Name: "bad", Credential: "pool-bad", Status: model.ProviderAccountEnabled, Priority: 100, ConcurrencyLimit: 1},
					{PoolId: pool.Id, Name: "healthy", Credential: "pool-healthy", Status: model.ProviderAccountEnabled, Priority: 90, ConcurrencyLimit: 1},
				}).Error)
				require.NoError(t, db.Create(&model.ChannelAccountPoolBinding{ChannelId: origin.Id, PoolId: pool.Id, Enabled: true}).Error)
			}
			if test.memoryCache {
				common.MemoryCacheEnabled = true
				model.InitChannelCache()
			}
			var occupied *model.ChannelPoolLease
			if test.fallbackFull {
				var acquired bool
				var err error
				occupied, acquired, err = model.AcquireChannelPoolLease(channels["fallback"])
				require.NoError(t, err)
				require.True(t, acquired)
				t.Cleanup(occupied.Release)
			}
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, quota, false)
			if test.autoGroup {
				previousAutoGroups := setting.AutoGroups2JsonString()
				previousUsableGroups := setting.UserUsableGroups2JSONString()
				require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","private-other"]`))
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","private-other":"Other"}`))
				t.Cleanup(func() {
					require.NoError(t, setting.UpdateAutoGroupsByJsonString(previousAutoGroups))
					require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousUsableGroups))
				})
				common.SetContextKey(c, constant.ContextKeyTokenGroup, "auto")
				common.SetContextKey(c, constant.ContextKeyAutoGroup, "default")
				common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, true)
			}
			if test.waitHeartbeat || test.waitHeaders {
				c.Writer = &gptRetryHeartbeatWriter{ResponseWriter: c.Writer, flushed: heartbeatFlushed}
			}
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-4.1-mini","input":"retry the same request","stream":true,"max_output_tokens":128`+test.extraJSON+`}`))
			c.Request.Header.Set("Content-Type", "application/json")
			if test.remoteCompaction {
				c.Request.Header.Set("X-Codex-Beta-Features", "remote_compaction_v2")
			}
			var relayFormat types.RelayFormat = types.RelayFormatOpenAIResponses
			if test.nonStream || test.requestPath != "" {
				path := test.requestPath
				if path == "" {
					path = "/v1/responses"
				}
				body := `{"model":"gpt-4.1-mini","input":"retry the same request","stream":false}`
				if path == "/v1/chat/completions" {
					body = `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"retry the same request"}],"stream":false}`
					relayFormat = types.RelayFormatOpenAI
				}
				if !test.nonStream {
					body = strings.ReplaceAll(body, `"stream":false`, `"stream":true`)
				}
				body = strings.ReplaceAll(body, "gpt-4.1-mini", modelName)
				body = strings.TrimSuffix(body, "}") + test.extraJSON + "}"
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
			}
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			common.SetContextKey(c, constant.ContextKeyChannelId, origin.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, origin.GetBaseURL())
			common.SetContextKey(c, constant.ContextKeyChannelKey, "local-retry-fixture")
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, &origin, modelName))
			acquired, err := service.TryAcquireChannelPoolLease(c, &origin)
			require.NoError(t, err)
			require.True(t, acquired)
			t.Cleanup(func() { service.ReleaseCurrentChannelPoolLease(c) })
			c.Set("auto_ban", false)
			Relay(c, relayFormat)
			occupied.Release()
			mu.Lock()
			assert.Equal(t, test.wantCalls, calls)
			mu.Unlock()
			for _, channel := range channels {
				lease, acquired, err := model.AcquireChannelPoolLease(channel)
				assert.NoError(t, err)
				assert.True(t, acquired, "all attempts release their concurrency leases")
				lease.Release()
			}
			assert.NotContains(t, recorder.Body.String(), "resp_failed_private")
			var logs []model.Log
			require.NoError(t, db.Where("user_id=? AND type=?", userID, model.LogTypeConsume).Find(&logs).Error)
			if test.wantSuccess {
				assert.Equal(t, http.StatusOK, recorder.Code)
				if test.nonStream {
					assert.Contains(t, recorder.Body.String(), "success")
				} else if test.viaResponses {
					assert.Contains(t, recorder.Body.String(), `"finish_reason":"stop"`)
					assert.Contains(t, recorder.Body.String(), "[DONE]")
				} else {
					assert.Contains(t, recorder.Body.String(), "response.completed")
				}
				require.Len(t, logs, 1)
				assert.Equal(t, 18, logs[0].Quota)
				var user model.User
				require.NoError(t, db.First(&user, userID).Error)
				assert.Equal(t, quota-18, user.Quota)
				assert.Equal(t, 18, user.UsedQuota)
				if test.incomplete {
					var token model.Token
					require.NoError(t, db.First(&token, tokenID).Error)
					assert.Equal(t, quota-18, token.RemainQuota)
					assert.Equal(t, 18, token.UsedQuota)
					assert.NotContains(t, recorder.Body.String(), "response.incomplete")
				}
				if test.defaultCooldown {
					assert.True(t, model.ChannelPoolCandidateStatusFor(&origin, "default", "gpt-4.1-mini").CoolingDown, "a request retry must not clear the shared cooldown")
				}
			} else {
				if test.waitHeartbeat || test.waitHeaders {
					assert.Equal(t, http.StatusOK, recorder.Code)
					assert.Equal(t, 1, strings.Count(recorder.Body.String(), "event: error"))
					assert.NotContains(t, recorder.Body.String(), "response.incomplete")
				} else if test.wantStatus != 0 {
					assert.Equal(t, test.wantStatus, recorder.Code)
				} else {
					assert.GreaterOrEqual(t, recorder.Code, 500)
				}
				assert.Empty(t, logs)
				require.Eventually(t, func() bool {
					var user model.User
					var token model.Token
					return db.First(&user, userID).Error == nil && db.First(&token, tokenID).Error == nil && user.Quota == quota && token.RemainQuota == quota && user.UsedQuota == 0 && token.UsedQuota == 0
				}, time.Second, time.Millisecond)
			}
		})
	}
}

type gptRetryHeartbeatWriter struct {
	gin.ResponseWriter
	flushed chan struct{}
	once    sync.Once
}

func (writer *gptRetryHeartbeatWriter) Flush() {
	writer.ResponseWriter.Flush()
	writer.once.Do(func() { close(writer.flushed) })
}

func TestGPTGatewayRetryPreservesSafetyBoundaries(t *testing.T) {
	previousRecovery := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = previousRecovery })
	for _, test := range []struct {
		name      string
		configure func(*gin.Context, *relaycommon.RelayInfo)
	}{
		{name: "client_cancelled", configure: func(c *gin.Context, _ *relaycommon.RelayInfo) {
			ctx, cancel := context.WithCancel(c.Request.Context())
			cancel()
			c.Request = c.Request.WithContext(ctx)
		}},
		{name: "response_started", configure: func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Writer.WriteHeaderNow() }},
		{name: "ambiguous_submission", configure: func(_ *gin.Context, info *relaycommon.RelayInfo) {
			attempt := info.BeginUpstreamRequestAttempt()
			attempt.MarkRequestWritten()
			attempt.MarkAmbiguousIfPotentiallySent()
		}},
		{name: "accepted_stream", configure: func(c *gin.Context, info *relaycommon.RelayInfo) {
			info.EnableStreamRecovery()
			info.StartStreamRecoveryAttempt(c.Request.Context())
			info.MarkStreamAccepted()
		}},
		{name: "pinned_channel", configure: func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Set("specific_channel_id", 1) }},
		{name: "non_replayable_override_on_next_attempt", configure: func(_ *gin.Context, info *relaycommon.RelayInfo) { info.ResponsesStreamRetryDisabled = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := newRelayRetryTestContext(t, false)
			info := &relaycommon.RelayInfo{OriginModelName: "gpt-4.1-mini", IsStream: true}
			t.Cleanup(info.FinishStreamRecovery)
			retry := newGPTGatewayRetry()
			retry.active, retry.originID, retry.attempts = true, 1, 2
			retry.deadline = time.Now().Add(time.Minute)
			test.configure(c, info)
			assert.Equal(t, gptGatewayRetryStop, retry.next(c, info, retryableRelayTestError(502), 1, 3))
		})
	}
}

func TestGPTGatewayRetryCancellationInterruptsBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	retry := newGPTGatewayRetry()
	retry.active, retry.attempts, retry.deadline = true, 1, time.Now().Add(time.Minute)
	assert.False(t, retry.waitForRetry(ctx))
}

func TestGPTGatewayRetryWindowStopsNewAttemptsAtDeadline(t *testing.T) {
	c := newRelayRetryTestContext(t, false)
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-4.1-mini"}
	retry := newGPTGatewayRetry()
	retry.attempts = 1
	require.Equal(t, gptGatewayRetryFallback, retry.next(c, info, retryableRelayTestError(502), 1, 3))
	started := retry.deadline.Add(-120 * time.Second)
	assert.True(t, retry.canDispatch(started.Add(119*time.Second)))
	assert.False(t, retry.canDispatch(started.Add(120*time.Second)))
	assert.False(t, retry.canDispatch(started.Add(121*time.Second)))
	assert.NoError(t, c.Request.Context().Err(), "retry budget must not impose a deadline on an accepted response")

	retry.deadline = time.Now().Add(-time.Second)
	assert.Equal(t, gptGatewayRetryStop, retry.next(c, info, retryableRelayTestError(502), 1, 3))
	assert.False(t, retry.waitForRetry(c.Request.Context()))
}

func TestGPTGatewayRetryKeepsBudgetWhenSettingsChange(t *testing.T) {
	cfg := config.GlobalConfig.Get("gpt_retry_setting")
	saved, err := config.ConfigToMap(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		require.NoError(t, config.UpdateConfigFromMap(cfg, saved))
	})
	retry := newGPTGatewayRetry()
	common.OptionMapRWMutex.Lock()
	err = config.UpdateConfigFromMap(cfg, map[string]string{"max_retries": "0", "retry_window_seconds": "1"})
	common.OptionMapRWMutex.Unlock()
	require.NoError(t, err)
	c := newRelayRetryTestContext(t, false)
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-4.1-mini"}
	retry.attempts = 1
	assert.Equal(t, gptGatewayRetryFallback, retry.next(c, info, retryableRelayTestError(502), 1, 3))
	assert.True(t, retry.canDispatch(retry.deadline.Add(-time.Second)))
	updated := newGPTGatewayRetry()
	updated.attempts = 1
	assert.Equal(t, gptGatewayRetryStop, updated.next(c, info, retryableRelayTestError(502), 1, 3))
}
