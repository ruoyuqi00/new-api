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
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesStreamFailureDoesNotCreateOrExtendCooldown(t *testing.T) {
	for _, test := range []struct {
		name                              string
		providerAccount, existingCooldown bool
	}{
		{name: "channel"},
		{name: "provider account", providerAccount: true},
		{name: "existing channel cooldown", existingCooldown: true},
		{name: "existing provider cooldown", providerAccount: true, existingCooldown: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			previousRedis, previousEnabled := common.RDB, common.RedisEnabled
			common.RDB, common.RedisEnabled = client, true
			t.Cleanup(func() { common.RDB, common.RedisEnabled = previousRedis, previousEnabled })
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			common.SetContextKey(c, constant.ContextKeyChannelId, 114001)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4.1-mini")
			common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{})
			if test.providerAccount {
				common.SetContextKey(c, constant.ContextKeyProviderAccountId, 114002)
				common.SetContextKey(c, constant.ContextKeyProviderAccountCooldown, 30)
			}
			if test.existingCooldown {
				if test.providerAccount {
					model.CooldownProviderAccount(114002, 30, "existing HTTP failure")
				} else {
					model.CooldownChannelPool(114001, "default", "gpt-4.1-mini", 30, "existing HTTP failure")
				}
				// An ordinary HTTP cooldown is about to expire. A stream failure
				// must neither refresh it nor replace its original deadline.
				server.FastForward(30*time.Second - 200*time.Millisecond)
			}
			info := &relaycommon.RelayInfo{OriginModelName: "gpt-4.1-mini", IsStream: true,
				ResponsesDiagnostics: &relaycommon.ResponsesStreamDiagnostics{UpstreamEvent: "response.failed", FailureClass: "upstream_error"}}
			require.True(t, handleResponsesStreamFailure(c, info))
			keys := server.Keys()
			if test.existingCooldown {
				require.Len(t, keys, 1)
				assert.Equal(t, 200*time.Millisecond, server.TTL(keys[0]), "stream failures must preserve the existing HTTP cooldown deadline")
				return
			}
			assert.Empty(t, keys, "stream failures must leave routes immediately available to other requests")
			if !test.providerAccount {
				assert.True(t, model.ChannelPoolCandidateStatusFor(&model.Channel{Id: 114001}, "default", "gpt-4.1-mini").Available)
			}
		})
	}
}

func TestRelayPublishedStreamFailureAffectsNextRequestWithoutReplay(t *testing.T) {
	service.InitTokenEncoders()
	for index, test := range []struct {
		name, terminal, extraJSON, paramOverride          string
		releaseAffinity, stateful, chat, recoveryDisabled bool
	}{
		{name: "server error", terminal: `{"type":"error","code":"server_error"}`, releaseAffinity: true},
		{name: "rate limited", terminal: `{"type":"error","error":{"code":"rate_limit_exceeded"}}`, releaseAffinity: true},
		{name: "unknown failure", terminal: `{"type":"response.failed","response":{"error":{"code":"private-provider-code"}}}`, releaseAffinity: true},
		{name: "provider response chain failure", terminal: `{"type":"error","code":"server_error"}`, releaseAffinity: true, stateful: true, extraJSON: `,"previous_response_id":"resp_existing"`},
		{name: "provider conversation failure", terminal: `{"type":"error","code":"server_error"}`, releaseAffinity: true, stateful: true, extraJSON: `,"conversation":"conv_existing"`},
		{name: "provider state injected by channel", terminal: `{"type":"error","code":"server_error"}`, releaseAffinity: true, stateful: true, paramOverride: `{"previous_response_id":"resp_existing"}`},
		{name: "stateless built in tool failure", terminal: `{"type":"error","code":"server_error"}`, releaseAffinity: true, extraJSON: `,"tools":[{"type":"web_search"}]`},
		{name: "converted chat terminal failure", terminal: `{"type":"response.failed","response":{"error":{"code":"server_error","type":"server_error"}}}`, releaseAffinity: true, chat: true},
		{name: "converted chat incomplete", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"unknown"}}}`, releaseAffinity: true, chat: true},
		{name: "converted chat failure without drain", terminal: `{"type":"response.failed","response":{"error":{"code":"server_error","type":"server_error"}}}`, releaseAffinity: true, chat: true, recoveryDisabled: true},
		{name: "converted invalid request without drain", terminal: `{"type":"response.failed","response":{"error":{"code":"context_length_exceeded","type":"invalid_request_error"}}}`, chat: true, recoveryDisabled: true},
		{name: "invalid request", terminal: `{"type":"error","error":{"code":"context_length_exceeded","type":"invalid_request_error"}}`},
		{name: "output limit", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`},
		{name: "content filter", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"content_filter"}}}`},
		{name: "completed", terminal: `{"type":"response.completed","response":{"id":"resp_done","usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
			restoreRelayInputModerationGlobals(t)
			common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = true, false, false
			common.RetryTimes, constant.CountToken, setting.CheckSensitiveEnabled = 3, false, false
			previousTimeout := constant.StreamingTimeout
			previousRecovery := constant.StreamUsageDrainEnabled
			constant.StreamingTimeout = 30
			constant.StreamUsageDrainEnabled = !test.recoveryDisabled
			t.Cleanup(func() {
				constant.StreamingTimeout = previousTimeout
				constant.StreamUsageDrainEnabled = previousRecovery
			})
			global := model_setting.GetGlobalSettings()
			previousGlobal := *global
			global.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{Enabled: test.chat, AllChannels: true, ModelPatterns: []string{".*"}}
			t.Cleanup(func() { *global = previousGlobal })
			inputModerationEnabled = func() bool { return false }
			withTieredBillingConfig(t, map[string]string{"gpt-4.1-mini": "tiered_expr"}, map[string]string{"gpt-4.1-mini": "p * 2 + c * 8"})
			service.InitHttpClient()
			var originCalls, fallbackCalls atomic.Int32
			firstFlushed := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/fallback/") {
					fallbackCalls.Add(1)
				} else {
					originCalls.Add(1)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_stream_fixture_%d\"}}\n\n", index)
				fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-firstFlushed:
				case <-r.Context().Done():
					return
				case <-time.After(5 * time.Second):
					assert.Fail(t, "first output must reach the client before upstream completion")
				}
				fmt.Fprintf(w, "data: %s\n\n", test.terminal)
			}))
			t.Cleanup(upstream.Close)
			const userID, tokenID, quota = 10401, 10402, 1000000
			seedRelayInputModerationUserAndToken(t, db, userID, tokenID, quota)
			originPriority, fallbackPriority := int64(100), int64(99)
			origin := model.Channel{Id: 110000 + index*10, Name: "origin", Type: constant.ChannelTypeOpenAI, Key: "local-fixture", Status: common.ChannelStatusEnabled,
				BaseURL: common.GetPointer(upstream.URL + "/origin"), Models: "gpt-4.1-mini", Group: "default", Priority: &originPriority}
			if test.paramOverride != "" {
				origin.ParamOverride = &test.paramOverride
			}
			fallback := model.Channel{Id: origin.Id + 1, Name: "fallback", Type: constant.ChannelTypeOpenAI, Key: "local-fixture", Status: common.ChannelStatusEnabled,
				BaseURL: common.GetPointer(upstream.URL + "/fallback"), Models: "gpt-4.1-mini", Group: "default", Priority: &fallbackPriority}
			for _, channel := range []*model.Channel{&origin, &fallback} {
				if test.extraJSON != "" {
					channel.OtherSettings = `{"responses_hosted_tools":["web_search"]}`
				}
				require.NoError(t, db.Create(channel).Error)
				require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "gpt-4.1-mini", ChannelId: channel.Id, Enabled: true, Priority: channel.Priority, Weight: 100}).Error)
			}
			affinity := operation_setting.GetChannelAffinitySetting()
			previousAffinity := *affinity
			*affinity = operation_setting.ChannelAffinitySetting{Enabled: true, DefaultTTLSeconds: 3600, Rules: []operation_setting.ChannelAffinityRule{{
				Name: "stream-failure-fixture", ModelRegex: []string{"^gpt-"}, PathRegex: []string{"/v1/responses", "/v1/chat/completions"},
				KeySources: []operation_setting.ChannelAffinityKeySource{
					{Type: "context_string", Key: operation_setting.ChannelAffinityResponseChainContextKey},
					{Type: "context_string", Key: operation_setting.ChannelAffinityConversationContextKey},
					{Type: "request_header", Key: "X-Affinity-Key"},
				},
				IncludeRuleName: true, IncludeModelName: true, IncludeUsingGroup: true,
			}}}
			t.Cleanup(func() { *affinity = previousAffinity })
			c, recorder := newRelayInputModerationContext(t, userID, tokenID, quota, false)
			c.Writer = &gptRetryHeartbeatWriter{ResponseWriter: c.Writer, flushed: firstFlushed}
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-4.1-mini","input":"hi","stream":true`+test.extraJSON+`}`))
			relayFormat := types.RelayFormat(types.RelayFormatOpenAIResponses)
			if test.chat {
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`))
				relayFormat = types.RelayFormatOpenAI
			}
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Affinity-Key", t.Name())
			_, found := service.GetPreferredChannelByAffinity(c, "gpt-4.1-mini", "default")
			require.False(t, found)
			service.MarkChannelAffinityRequestSucceeded(c)
			service.RecordChannelAffinity(c, origin.Id)
			t.Cleanup(func() { service.ClearCurrentChannelAffinityCache(c) })
			preferred, found := service.GetPreferredChannelByAffinity(c, "gpt-4.1-mini", "default")
			require.True(t, found)
			require.Equal(t, origin.Id, preferred)
			c.Set("channel_affinity_request_succeeded", false)
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, &origin, "gpt-4.1-mini"))
			c.Set("auto_ban", false)
			Relay(c, relayFormat)
			service.RecordChannelAffinity(c, common.GetContextKeyInt(c, constant.ContextKeyChannelId))
			assert.EqualValues(t, 1, originCalls.Load(), "a published attempt must never be replayed")
			assert.Zero(t, fallbackCalls.Load(), "failover applies to the next request")
			assert.Contains(t, recorder.Body.String(), `"hello"`)
			assert.True(t, model.ChannelPoolCandidateStatusFor(&origin, "default", "gpt-4.1-mini").Available, "a published stream failure must not disable the route for other requests")
			_, found = service.GetPreferredChannelByAffinity(c, "gpt-4.1-mini", "default")
			assert.Equal(t, !test.releaseAffinity || test.stateful, found, "provider state bindings survive while failed stateless affinity is released")
			if test.releaseAffinity && !test.chat {
				next, _ := newRelayInputModerationContext(t, userID, tokenID, quota, false)
				next.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(fmt.Sprintf(`{"model":"gpt-4.1-mini","previous_response_id":"resp_stream_fixture_%d","input":"continue"}`, index)))
				next.Request.Header.Set("Content-Type", "application/json")
				chainChannel, chainFound := service.GetPreferredChannelByAffinity(next, "gpt-4.1-mini", "default")
				assert.True(t, chainFound, "published provider response IDs retain their original route")
				assert.Equal(t, origin.Id, chainChannel)
				t.Cleanup(func() { service.ClearCurrentChannelAffinityCache(next) })
			}
			if test.stateful {
				return
			}
			selected, _, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "gpt-4.1-mini", RequestPath: "/v1/responses"})
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, origin.Id, selected.Id, "the highest priority route remains available immediately after a stream failure")
		})
	}
}
