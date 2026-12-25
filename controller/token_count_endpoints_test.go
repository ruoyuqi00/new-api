package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenCountEndpointsFiltersByOwnerGroupAndModelAccess(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	originalGroups := setting.UserUsableGroups2JSONString()
	originalAutoGroups := setting.AutoGroups2JsonString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalGroups))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","auto":"Automatic"}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","private"]`))
	user := model.User{Username: "token-count-owner", Password: "unused", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	key := seedToken(t, db, user.Id, "counter", "test-key-do-not-return")
	for _, channel := range []model.Channel{
		{Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-example-c,gemini-forbidden",
			Status: common.ChannelStatusEnabled, OtherSettings: `{"native_token_count_enabled":true}`},
		{Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-example-c",
			Status: common.ChannelStatusEnabled, OtherSettings: `{"native_token_count_enabled":true}`},
		{Type: constant.ChannelTypeAnthropic, Group: "private", Models: "claude-private",
			Status: common.ChannelStatusEnabled, OtherSettings: `{"native_token_count_enabled":true}`},
		{Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-count-disabled",
			Status: common.ChannelStatusManuallyDisabled, OtherSettings: `{"native_token_count_enabled":true}`},
	} {
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	require.NoError(t, db.Model(key).Updates(map[string]any{
		"group": "auto", "model_limits_enabled": true,
		"model_limits": "gemini-example-c,claude-private,gpt-count-disabled",
	}).Error)

	request := func(userID int) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/token/"+strconv.Itoa(key.Id)+"/token-count-endpoints", nil)
		ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(key.Id)}}
		ctx.Set("id", userID)
		GetTokenCountEndpoints(ctx)
		return recorder
	}
	ownResult := request(user.Id)
	require.Equal(t, http.StatusOK, ownResult.Code)
	var response tokenAPIResponse
	require.NoError(t, common.Unmarshal(ownResult.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.JSONEq(t, `[{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c:countTokens"}]`, string(response.Data))
	assert.NotContains(t, ownResult.Body.String(), key.Key)

	otherResult := request(user.Id + 1)
	require.NoError(t, common.Unmarshal(otherResult.Body.Bytes(), &response))
	assert.False(t, response.Success)
	assert.NotContains(t, otherResult.Body.String(), "gemini-example-c")

	require.NoError(t, db.Model(key).Update("status", common.TokenStatusDisabled).Error)
	disabled := request(user.Id)
	require.NoError(t, common.Unmarshal(disabled.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.JSONEq(t, `[]`, string(response.Data))

	require.NoError(t, db.Model(key).Updates(map[string]any{
		"status": common.TokenStatusEnabled, "group": "private",
	}).Error)
	require.NoError(t, common.Unmarshal(request(user.Id).Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.JSONEq(t, `[]`, string(response.Data))

	require.NoError(t, db.Model(key).Updates(map[string]any{
		"group": "", "model_limits_enabled": false,
	}).Error)
	require.NoError(t, common.Unmarshal(request(user.Id).Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.JSONEq(t, `[
		{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c:countTokens"},
		{"model":"gemini-forbidden","path":"/v1beta/models/gemini-forbidden:countTokens"}
	]`, string(response.Data))
}

func TestKeyProtocolCapabilitiesOnlyAdvertiseAuthorizedModelTools(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	user := model.User{Username: "capability-owner", Password: "unused", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	key := seedToken(t, db, user.Id, "tool key", "upstream-nothing-shared")
	require.NoError(t, db.Model(key).Updates(map[string]any{
		"model_limits_enabled": true, "model_limits": "gpt-search,gpt-plain",
	}).Error)
	for _, channel := range []model.Channel{
		{Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-search,gpt-plain,gpt-forbidden", Status: common.ChannelStatusEnabled,
			OtherSettings: `{"native_token_count_enabled":true,"responses_hosted_tools":["web_search","file_search"],"responses_hosted_tool_models":{"web_search":["gpt-search","gpt-forbidden"],"file_search":["gpt-search"]},"responses_file_search_store_ids":["vs_admin_only"]}`},
		{Type: constant.ChannelTypeOpenAI, Group: "private", Models: "gpt-plain", Status: common.ChannelStatusEnabled,
			OtherSettings: `{"responses_hosted_tools":["web_search_preview"]}`},
		{Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-plain", Status: common.ChannelStatusEnabled,
			OtherSettings: `{"responses_hosted_tools":["file_search"],"disable_store":true,"responses_file_search_store_ids":["vs_admin_only"]}`},
	} {
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	request := func(userID int) tokenAPIResponse {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/token/"+strconv.Itoa(key.Id)+"/protocol-capabilities", nil)
		ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(key.Id)}}
		ctx.Set("id", userID)
		GetTokenProtocolCapabilities(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.NotContains(t, recorder.Body.String(), "vs_admin_only")
		var response tokenAPIResponse
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		return response
	}
	t.Setenv("RESPONSES_HOSTED_TOOL_ROUTING_GROUPS", "private")
	assert.JSONEq(t, `[
		{"model":"gpt-plain","path":"/v1/chat/completions","method":"POST"},
		{"model":"gpt-plain","path":"/v1/files","method":"POST"},
		{"model":"gpt-plain","path":"/v1/responses/input_tokens"},
		{"model":"gpt-search","path":"/v1/chat/completions","method":"POST"},
		{"model":"gpt-search","path":"/v1/files","method":"POST"},
		{"model":"gpt-search","path":"/v1/responses/input_tokens"}
	]`, string(request(user.Id).Data))
	t.Setenv("RESPONSES_HOSTED_TOOL_ROUTING_GROUPS", "default")
	assert.JSONEq(t, `[
		{"model":"gpt-plain","path":"/v1/chat/completions","method":"POST"},
		{"model":"gpt-plain","path":"/v1/files","method":"POST"},
		{"model":"gpt-plain","path":"/v1/responses/input_tokens"},
		{"model":"gpt-search","path":"/v1/chat/completions","method":"POST"},
		{"model":"gpt-search","path":"/v1/files","method":"POST"},
		{"model":"gpt-search","path":"/v1/responses","tool":"file_search"},
		{"model":"gpt-search","path":"/v1/responses","tool":"web_search"},
		{"model":"gpt-search","path":"/v1/responses/input_tokens"}
	]`, string(request(user.Id).Data))
	assert.False(t, request(user.Id+1).Success)
}

func TestKeyProtocolCapabilitiesIncludeNativeProviderRoutes(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	user := model.User{Username: "native-protocol-owner", Password: "unused", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	key := seedToken(t, db, user.Id, "native key", "protocol-test-key")
	for _, channel := range []model.Channel{
		{Type: constant.ChannelTypeGemini, Group: "default", Models: "gemini-example-c", Status: common.ChannelStatusEnabled},
		{Type: constant.ChannelTypeAnthropic, Group: "default", Models: "claude-example", Status: common.ChannelStatusEnabled},
		{Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-5.4", Status: common.ChannelStatusEnabled,
			Setting: common.GetPointer(`{"responses_websocket_enabled":true}`)},
	} {
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/token/"+strconv.Itoa(key.Id)+"/protocol-capabilities", nil)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(key.Id)}}
	ctx.Set("id", user.Id)
	GetTokenProtocolCapabilities(ctx)
	var response tokenAPIResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.JSONEq(t, `[
		{"model":"claude-example","path":"/v1/chat/completions","method":"POST"},
		{"model":"claude-example","path":"/v1/files","method":"POST"},
		{"model":"claude-example","path":"/v1/messages","method":"POST"},
		{"model":"claude-example","path":"/v1/messages/count_tokens"},
		{"model":"gemini-example-c","path":"/v1beta/interactions","method":"POST"},
		{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c","method":"GET"},
		{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c:countTokens"},
		{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c:generateContent","method":"POST"},
		{"model":"gemini-example-c","path":"/v1beta/models/gemini-example-c:streamGenerateContent","method":"POST"},
		{"model":"gpt-5.4","path":"/v1/chat/completions","method":"POST"},
		{"model":"gpt-5.4","path":"/v1/files","method":"POST"},
		{"model":"gpt-5.4","path":"/v1/responses","method":"GET","transport":"websocket"},
		{"model":"gpt-5.4","path":"/v1/responses","method":"POST"},
		{"model":"gpt-5.4","path":"/v1/responses/input_tokens"}
	]`, string(response.Data))
}
