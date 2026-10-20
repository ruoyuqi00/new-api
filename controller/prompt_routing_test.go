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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptRoutingDistributorPrefersOnlyUsableRuleTargets(t *testing.T) {
	for index, test := range []struct {
		name, body, targetGroup                     string
		disabled, restricted, setupRejected, pinned bool
		busy, cooldown                              bool
		masterOff                                   bool
		wantTarget                                  bool
	}{
		{name: "matching latest", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", wantTarget: true},
		{name: "history ignored", body: `{"model":"gpt-test","input":[{"role":"user","content":"draw svg"},{"role":"user","content":"hello"}]}`, targetGroup: "paid"},
		{name: "foreign target", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "other"},
		{name: "disabled target", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", disabled: true},
		{name: "token restriction", body: `{"model":"gpt-other","input":"draw SVG"}`, targetGroup: "paid", restricted: true},
		{name: "all 32 targets rejected during setup", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", setupRejected: true},
		{name: "explicit channel bypasses rule", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", pinned: true},
		{name: "busy target recovers on retry", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", busy: true},
		{name: "cooling target falls back", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", cooldown: true},
		{name: "master switch disables live rules", body: `{"model":"gpt-test","input":"draw SVG"}`, targetGroup: "paid", masterOff: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			require.NoError(t, i18n.Init())
			require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Option{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}, &model.PromptRoutingUsage{}))
			oldMemory := common.MemoryCacheEnabled
			oldRedis := common.RedisEnabled
			oldOptions := common.OptionMap
			oldRules := operation_setting.GetPromptRoutingRulesJSON()
			oldEnabled := operation_setting.IsPromptRoutingEnabled()
			common.MemoryCacheEnabled = false
			common.RedisEnabled = false
			common.OptionMap = make(map[string]string)
			t.Cleanup(func() {
				common.MemoryCacheEnabled = oldMemory
				common.RedisEnabled = oldRedis
				common.OptionMap = oldOptions
				common.OptionMapRWMutex.Lock()
				config.UpdateConfigFromMap(config.GlobalConfig.Get("prompt_routing_setting"), map[string]string{"rules": oldRules, "enabled": fmt.Sprint(oldEnabled)})
				common.OptionMapRWMutex.Unlock()
			})
			baseID, targetID := 98000+index*100, 98001+index*100
			channelIDs := []int{targetID}
			var busyLease *model.ChannelPoolLease
			for _, ch := range []struct {
				id       int
				group    string
				priority int64
				enabled  bool
			}{{baseID, "paid", 100, true}, {targetID, test.targetGroup, 1, !test.disabled}} {
				status := common.ChannelStatusEnabled
				if !ch.enabled {
					status = common.ChannelStatusManuallyDisabled
				}
				channel := model.Channel{Id: ch.id, Name: "fixture", Type: constant.ChannelTypeOpenAI, Key: "fixture", Models: "gpt-test", Group: ch.group, Status: status, Priority: &ch.priority}
				if test.setupRejected && ch.id == targetID {
					channel.ChannelInfo = model.ChannelInfo{IsMultiKey: true, MultiKeyStatusList: map[int]int{0: common.ChannelStatusManuallyDisabled}}
				}
				if test.busy && ch.id == targetID {
					channel.OtherSettings = `{"channel_pool_concurrency_limit":1}`
					var acquired bool
					var err error
					busyLease, acquired, err = model.AcquireChannelPoolLease(&channel)
					require.NoError(t, err)
					require.True(t, acquired)
					require.NotNil(t, busyLease)
					t.Cleanup(busyLease.Release)
				}
				if test.cooldown && ch.id == targetID {
					model.CooldownChannelPool(targetID, "paid", "gpt-test", 60, "fixture")
				}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, db.Create(&model.Ability{Group: ch.group, Model: "gpt-test", ChannelId: ch.id, Enabled: ch.enabled, Priority: &ch.priority, Weight: 100}).Error)
				if test.setupRejected && ch.id == targetID {
					for i := 1; i < 32; i++ {
						extra := channel
						extra.Id = targetID + i
						require.NoError(t, db.Create(&extra).Error)
						require.NoError(t, db.Create(&model.Ability{Group: ch.group, Model: "gpt-test", ChannelId: extra.Id, Enabled: true, Priority: &ch.priority, Weight: 100}).Error)
						channelIDs = append(channelIDs, extra.Id)
					}
				}
			}
			idsJSON, err := common.Marshal(channelIDs)
			require.NoError(t, err)
			raw := fmt.Sprintf(`[{"name":"drawing","enabled":true,"priority":1,"groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":"svg","channel_ids":%s}]`, idsJSON)
			if test.setupRejected {
				raw = strings.Replace(raw, `"name":"drawing"`, `"id":"setup-refund","limit_enabled":true,"max_requests":1,"name":"drawing"`, 1)
			}
			require.NoError(t, model.UpdateOption("prompt_routing_setting.rules", raw))
			require.NoError(t, model.UpdateOption("prompt_routing_setting.enabled", fmt.Sprint(!test.masterOff)))
			engine := gin.New()
			var requestContext *gin.Context
			engine.POST("/v1/responses", func(c *gin.Context) {
				requestContext = c
				common.SetContextKey(c, constant.ContextKeyUserId, 99100)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "paid")
				common.SetContextKey(c, constant.ContextKeyUserGroup, "paid")
				if test.pinned {
					common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, fmt.Sprint(baseID))
				}
				if test.restricted {
					common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, true)
					common.SetContextKey(c, constant.ContextKeyTokenModelLimit, map[string]bool{"gpt-test": true})
				}
			}, middleware.Distribute(), func(c *gin.Context) {
				id := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
				if test.wantTarget {
					assert.Equal(t, targetID, id)
				} else {
					assert.Equal(t, baseID, id)
				}
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				assert.Equal(t, test.body, string(body))
				info := make(map[string]interface{})
				service.AppendPromptRoutingAdminInfo(c, info)
				if test.wantTarget {
					assert.Contains(t, info, "prompt_routing")
				}
				if test.pinned {
					assert.Nil(t, service.GetPromptRoutingMatch(c))
				}
				if test.busy {
					assert.False(t, service.HasPromptRoutedChannel(c), "the busy target has not served this request")
					busyLease.Release()
					param := &service.RetryParam{Ctx: c, TokenGroup: "paid", ModelName: "gpt-test", RequestPath: "/v1/responses"}
					param.SkipChannelID(baseID)
					selected, selectErr := getChannel(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}, OriginModelName: "gpt-test"}, param)
					require.Nil(t, selectErr)
					require.NotNil(t, selected)
					assert.Equal(t, targetID, selected.Id)
					assert.True(t, service.HasPromptRoutedChannel(c), "retry-stage rule selection must isolate normal affinity too")
					assert.Equal(t, targetID, service.GetPromptRoutingMatch(c).SelectedChannelID)
				}
				c.String(http.StatusOK, "ok")
			})
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/json")
			engine.ServeHTTP(recorder, req)
			if test.restricted {
				assert.Equal(t, http.StatusForbidden, recorder.Code)
			} else {
				assert.Equal(t, http.StatusOK, recorder.Code)
			}
			if test.setupRejected {
				var usage model.PromptRoutingUsage
				require.NoError(t, db.First(&usage).Error)
				assert.Zero(t, usage.Used, "all rejected targets must return the reserved preference allowance")
				allowed, err := model.AcquirePromptRoutingUsage(usage.OwnerUserID, usage.RuleID, usage.SubjectHash, 1)
				require.NoError(t, err)
				require.True(t, allowed)
				service.ReleaseUnusedPromptRoutingUsage(requestContext)
				require.NoError(t, db.First(&usage, usage.ID).Error)
				assert.EqualValues(t, 1, usage.Used, "a repeated release must not consume another request's reservation")
			}
		})
	}
}

func TestPromptRoutingCustomerLimitAndKillSwitch(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.PromptRoutingUsage{}, &model.ChannelAccountPoolBinding{}, &model.AccountPool{}))
	oldMemory, oldOptions := common.MemoryCacheEnabled, common.OptionMap
	oldRules, oldEnabled := operation_setting.GetPromptRoutingRulesJSON(), operation_setting.IsPromptRoutingEnabled()
	common.MemoryCacheEnabled, common.OptionMap = false, make(map[string]string)
	t.Cleanup(func() {
		common.MemoryCacheEnabled, common.OptionMap = oldMemory, oldOptions
		common.OptionMapRWMutex.Lock()
		config.UpdateConfigFromMap(config.GlobalConfig.Get("prompt_routing_setting"), map[string]string{"rules": oldRules, "enabled": fmt.Sprint(oldEnabled)})
		common.OptionMapRWMutex.Unlock()
	})
	for index, priority := range []int64{100, 1} {
		channel := model.Channel{Id: 99101 + index, Name: "local", Type: constant.ChannelTypeOpenAI, Key: "fixture", Group: "paid", Models: "gpt-test", Status: common.ChannelStatusEnabled, Priority: &priority}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, db.Create(&model.Ability{Group: "paid", Model: "gpt-test", ChannelId: channel.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
	}
	raw := `[{"id":"customer-cap","name":"drawing","enabled":true,"limit_enabled":true,"max_requests":1,"groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":"svg","channel_ids":[99102]}]`
	require.NoError(t, model.UpdateOption("prompt_routing_setting.rules", raw))
	engine := gin.New()
	engine.POST("/v1/responses", func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserId, 7991)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "paid")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "paid")
		if c.GetHeader("X-Test-Key") == "second" {
			common.SetContextKey(c, constant.ContextKeyTokenId, 2)
		} else {
			common.SetContextKey(c, constant.ContextKeyTokenId, 1)
		}
	}, middleware.Distribute(), func(c *gin.Context) {
		c.String(http.StatusOK, "%d/%t", common.GetContextKeyInt(c, constant.ContextKeyChannelId), service.HasPromptRoutedChannel(c))
	})
	for _, test := range []struct{ body, key, enabled, want string }{
		{`{"model":"gpt-test","input":"svg","user":"a"}`, "first", "false", "99101/false"},
		{`{"model":"gpt-test","input":"svg","user":"a"}`, "first", "true", "99102/true"},
		{`{"model":"gpt-test","input":"svg","user":"a"}`, "second", "true", "99101/false"},
		{`{"model":"gpt-test","input":"svg","user":"b"}`, "first", "true", "99102/true"},
		{`{"model":"gpt-test","input":"svg"}`, "first", "true", "99102/true"},
		{`{"model":"gpt-test","input":"svg"}`, "second", "true", "99101/false"},
		{`{"model":"gpt-test","input":"svg","user":"c"}`, "first", "false", "99101/false"},
		{`{"model":"gpt-test","input":"svg","user":"a"}`, "first", "true", "99101/false"},
		{`{"model":"gpt-test","input":"svg","user":"c"}`, "first", "true", "99102/true"},
	} {
		require.NoError(t, model.UpdateOption("prompt_routing_setting.enabled", test.enabled))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Session_id", test.want+test.key)
		request.Header.Set("X-Test-Key", test.key)
		engine.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, test.want, recorder.Body.String(), test.body)
	}
	var usages []model.PromptRoutingUsage
	require.NoError(t, db.Find(&usages).Error)
	assert.Len(t, usages, 4)
	for _, usage := range usages {
		assert.EqualValues(t, 1, usage.Used)
	}
	// Raising normal priority can select the same target after its rule budget is
	// exhausted. It must retain ordinary affinity semantics, not a rule hit.
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 99102).Update("priority", 200).Error)
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 99102).Update("priority", 200).Error)
	for _, test := range []struct{ rules, want string }{
		{strings.Replace(raw, `"name":"drawing"`, `"name":"renamed"`, 1), "99102/false"},
		{strings.Replace(raw, `"enabled":true`, `"enabled":false`, 1), "99102/false"},
		{strings.Replace(raw, `"limit_enabled":true`, `"limit_enabled":false`, 1), "99102/true"},
		{raw, "99102/false"},
	} {
		require.NoError(t, model.UpdateOption("prompt_routing_setting.rules", test.rules))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-test","input":"svg","user":"a"}`))
		request.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(recorder, request)
		assert.Equal(t, test.want, recorder.Body.String())
	}
	require.NoError(t, db.Migrator().DropTable(&model.PromptRoutingUsage{}))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-test","input":"svg","user":"new-customer"}`))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "99102/false", recorder.Body.String(), "a quota storage failure must preserve normal routing")
}

func TestPromptRoutingAdminOptionsAndDraftMatcher(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&model.Channel{Id: 98701, Name: "drawing", Key: "must-never-appear", Models: "gpt-test", Group: "paid", Status: common.ChannelStatusEnabled}).Error)
	response := httptest.NewRecorder()
	options, _ := gin.CreateTestContext(response)
	options.Request = httptest.NewRequest(http.MethodGet, "/api/option/prompt_routing/options", nil)
	GetPromptRoutingOptions(options)
	assert.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "must-never-appear")
	assert.Contains(t, response.Body.String(), `"groups":"paid"`)
	for _, text := range []string{"DRAW svg", "hello"} {
		rules := `[{"name":"draft","enabled":true,"priority":1,"groups":["paid"],"models":["gpt-test"],"match_type":"regex","pattern":"(?i)^draw.*svg$","channel_ids":[98701]}]`
		body, err := common.Marshal(map[string]string{"rules": rules, "text": text, "group": "paid", "model": "gpt-test"})
		require.NoError(t, err)
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/option/prompt_routing/test", strings.NewReader(string(body)))
		TestPromptRouting(c)
		var payload struct {
			Success bool `json:"success"`
			Data    struct {
				Matched  bool   `json:"matched"`
				RuleName string `json:"rule_name"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
		assert.True(t, payload.Success)
		assert.Equal(t, text == "DRAW svg", payload.Data.Matched)
		assert.NotContains(t, response.Body.String(), text, "draft responses must not echo prompt content")
	}
}

func TestPromptRoutingOptionRejectsInvalidBeforePersistence(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	oldRules, oldOptions := operation_setting.GetPromptRoutingRulesJSON(), common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		config.UpdateConfigFromMap(config.GlobalConfig.Get("prompt_routing_setting"), map[string]string{"rules": oldRules})
		common.OptionMap = oldOptions
		common.OptionMapRWMutex.Unlock()
	})
	require.NoError(t, model.UpdateOption("prompt_routing_setting.rules", "[]"))
	err := model.UpdateOptionsBulk(map[string]string{"prompt_routing_setting.rules": `[{"name":"broken"}]`, "SystemName": "must-not-write"})
	require.Error(t, err)
	var option model.Option
	require.NoError(t, db.Where("key = ?", "prompt_routing_setting.rules").First(&option).Error)
	assert.Equal(t, "[]", option.Value)
	assert.Equal(t, "[]", operation_setting.GetPromptRoutingRulesJSON())
	var count int64
	require.NoError(t, db.Model(&model.Option{}).Where("key = ?", "SystemName").Count(&count).Error)
	assert.Zero(t, count)
}
