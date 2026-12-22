package controller

import (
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
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNativeTokenCountRoutesWithoutChargingOrCrossingGroups(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	restoreRelayInputModerationGlobals(t)
	common.MemoryCacheEnabled, common.LogConsumeEnabled, common.BatchUpdateEnabled = false, true, false
	setting.CheckSensitiveEnabled = false
	inputModerationEnabled = func() bool { return false }
	service.InitHttpClient()
	const userID, tokenID, quota = 13703, 13704, 1000000
	seedRelayInputModerationUserAndToken(t, db, userID, tokenID, quota)
	const key = "tokenCountTestKey"
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", tokenID).Updates(map[string]any{
		"key": key, "model_limits_enabled": true, "model_limits": "gpt-example-count,claude-example-count,gemini-example-c,hidden-example",
	}).Error)
	tokenCounters := []struct {
		clientPath   string
		upstreamPath string
		modelName    string
		upstream     string
		channelType  int
		clientHeader string
		header       string
		headerValue  string
		requestBody  string
		modelField   string
		responseBody string
	}{
		{
			"/v1/responses/input_tokens", "/v1/responses/input_tokens", "gpt-example-count", "gpt-upstream",
			constant.ChannelTypeOpenAI, "Authorization", "Authorization", "Bearer upstream-key",
			`{"model":"gpt-example-count","input":"Hello"}`, "model", `{"object":"response.input_tokens","input_tokens":17}`,
		},
		{
			"/v1/messages/count_tokens", "/v1/messages/count_tokens", "claude-example-count", "claude-upstream",
			constant.ChannelTypeAnthropic, "x-api-key", "x-api-key", "upstream-key",
			`{"model":"claude-example-count","messages":[{"role":"user","content":"Hello"}]}`, "model", `{"input_tokens":23}`,
		},
		{
			"/v1beta/models/gemini-example-c:countTokens", "/v1beta/models/gemini-upstream:countTokens", "gemini-example-c", "gemini-upstream",
			constant.ChannelTypeGemini, "x-goog-api-key", "x-goog-api-key", "upstream-key",
			`{"generateContentRequest":{"model":"models/gemini-example-c","contents":[{"parts":[{"text":"Hello"}]}]}}`,
			"generateContentRequest.model", `{"totalTokens":31,"cachedContentTokenCount":12}`,
		},
	}
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup())
	route := engine.Group("", middleware.TokenAuth(), middleware.Distribute())
	for _, test := range tokenCounters {
		route.POST(test.clientPath, RelayTokenCount)
	}
	route.POST("/v1beta/models/hidden-example:countTokens", RelayTokenCount)
	route.POST("/v1beta/models/denied-example:countTokens", RelayTokenCount)
	for _, test := range tokenCounters {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			assert.Equal(t, test.upstreamPath, request.URL.Path)
			assert.Empty(t, request.URL.Query().Get("key"))
			assert.Equal(t, test.headerValue, request.Header.Get(test.header))
			body, err := io.ReadAll(request.Body)
			assert.NoError(t, err)
			wantModel := test.upstream
			if test.channelType == constant.ChannelTypeGemini {
				wantModel = "models/" + wantModel
			}
			assert.Equal(t, wantModel, gjson.GetBytes(body, test.modelField).String())
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, test.responseBody)
		}))
		t.Cleanup(server.Close)
		channel := model.Channel{
			Name: test.modelName, Type: test.channelType, Key: "upstream-key", Status: common.ChannelStatusEnabled,
			Group: "default", Models: test.modelName, BaseURL: common.GetPointer(server.URL),
			ModelMapping:  common.GetPointer(`{"` + test.modelName + `":"` + test.upstream + `"}`),
			OtherSettings: `{"native_token_count_enabled":true}`,
			Setting:       common.GetPointer(`{"claude_input_output_token_multiplier":2}`),
		}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("selected an ineligible channel")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(trap.Close)
	for _, channel := range []model.Channel{
		{Name: "disabled capability", Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-example-c,hidden-example"},
		{Name: "foreign group", Type: constant.ChannelTypeGemini, Group: "other", Models: "hidden-example",
			OtherSettings: `{"native_token_count_enabled":true}`},
		{Name: "wrong protocol", Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gemini-example-c,hidden-example",
			OtherSettings: `{"native_token_count_enabled":true}`},
	} {
		channel.Status = common.ChannelStatusEnabled
		channel.Key = "trap-key"
		channel.BaseURL = common.GetPointer(trap.URL)
		channel.Priority = common.GetPointer(int64(99))
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	for _, useCache := range []bool{false, true} {
		common.MemoryCacheEnabled = useCache
		if useCache {
			model.InitChannelCache()
		}
		for _, test := range tokenCounters {
			req := httptest.NewRequest(http.MethodPost, test.clientPath, strings.NewReader(test.requestBody))
			req.Header.Set("Content-Type", "application/json")
			apiKey := "sk-" + key
			if test.clientHeader == "Authorization" {
				apiKey = "Bearer " + apiKey
			}
			req.Header.Set(test.clientHeader, apiKey)
			result := httptest.NewRecorder()
			engine.ServeHTTP(result, req)
			require.Equal(t, http.StatusOK, result.Code, "%s with channel cache %t: %s", test.clientPath, useCache, result.Body)
			assert.JSONEq(t, test.responseBody, result.Body.String())
		}
		for _, test := range []struct {
			path string
			body string
			code int
		}{
			{"/v1beta/models/hidden-example:countTokens", `{"contents":[]}`, http.StatusServiceUnavailable},
			{"/v1beta/models/denied-example:countTokens", `{"contents":[]}`, http.StatusForbidden},
			{"/v1beta/models/gemini-example-c:countTokens", `{"generateContentRequest":{"model":"models/hidden-example"}}`, http.StatusBadRequest},
			{"/v1beta/models/gemini-example-c:countTokens", `{"contents":[],"generateContentRequest":{}}`, http.StatusBadRequest},
			{"/v1/responses/input_tokens", `{"model":"gpt-example-count","previous_response_id":"resp_unbound"}`, http.StatusBadRequest},
		} {
			req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer sk-"+key)
			result := httptest.NewRecorder()
			engine.ServeHTTP(result, req)
			assert.Equal(t, test.code, result.Code, result.Body.String())
		}
	}
	var user model.User
	require.NoError(t, db.First(&user, userID).Error)
	assert.Equal(t, quota, user.Quota)
	assert.Zero(t, user.UsedQuota)
	assert.Zero(t, user.RequestCount)
	var token model.Token
	require.NoError(t, db.First(&token, tokenID).Error)
	assert.Equal(t, quota, token.RemainQuota)
	var logs int64
	require.NoError(t, db.Model(&model.Log{}).Where("user_id = ? AND type = ?", userID, model.LogTypeConsume).Count(&logs).Error)
	assert.Zero(t, logs)
}
