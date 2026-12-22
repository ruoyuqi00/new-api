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
