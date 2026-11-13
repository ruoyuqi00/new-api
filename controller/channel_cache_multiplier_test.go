package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelCacheMultiplierAdminCRUDAndCacheRefresh(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMemory, previousGinMode := common.RedisEnabled, common.MemoryCacheEnabled, gin.Mode()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemory
		gin.SetMode(previousGinMode)
		if previousMemory && previousDB != nil {
			model.InitChannelCache()
		}
	})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.AccountPool{}, &model.ChannelAccountPoolBinding{}))
	common.MemoryCacheEnabled = true
	const setting = `{"claude_cache_token_multiplier":1.2,"claude_input_output_token_multiplier":1.5,"force_format":true,"system_prompt":"keep me","future_option":{"keep":true}}`
	request := AddChannelRequest{Mode: "single", Channel: &model.Channel{
		Type: constant.ChannelTypeAnthropic, Name: "cache-multiplier-admin", Key: "fixture-key", Models: "claude-test", Group: "default", Setting: common.GetPointer(setting),
	}}
	body, err := common.Marshal(request)
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 1)
	ctx.Set("role", common.RoleRootUser)
	AddChannel(ctx)
	assert.JSONEq(t, `{"success":true,"message":""}`, recorder.Body.String())
	var stored model.Channel
	require.NoError(t, db.Where("name = ?", request.Channel.Name).First(&stored).Error)
	assert.JSONEq(t, setting, *stored.Setting)
	model.InitChannelCache()
	cached, err := model.CacheGetChannel(stored.Id)
	require.NoError(t, err)
	assert.Equal(t, 1.2, cached.GetSetting().GetClaudeCacheTokenMultiplier())
	assert.Equal(t, 1.5, cached.GetSetting().GetClaudeInputOutputTokenMultiplier())

	for _, invalid := range []string{`{"claude_cache_token_multiplier":0}`, `{"claude_cache_token_multiplier":101}`, `{"claude_cache_token_multiplier":"1.2"}`, `{"claude_cache_token_multiplier":1e309}`} {
		t.Run("reject "+invalid, func(t *testing.T) {
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				payload := map[string]any{"id": stored.Id, "setting": invalid}
				if method == http.MethodPost {
					payload = map[string]any{"mode": "single", "channel": map[string]any{"name": "must-not-create", "key": "fixture-key", "setting": invalid}}
				}
				body, err := common.Marshal(payload)
				require.NoError(t, err)
				recorder := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(recorder)
				ctx.Request = httptest.NewRequest(method, "/api/channel/", bytes.NewReader(body))
				ctx.Request.Header.Set("Content-Type", "application/json")
				ctx.Set("id", 1)
				ctx.Set("role", common.RoleRootUser)
				if method == http.MethodPost {
					AddChannel(ctx)
				} else {
					UpdateChannel(ctx)
				}
				var response struct {
					Success bool   `json:"success"`
					Message string `json:"message"`
				}
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				assert.False(t, response.Success)
				assert.NotEmpty(t, response.Message)
				require.NoError(t, db.First(&stored, stored.Id).Error)
				assert.JSONEq(t, setting, *stored.Setting)
				cached, err := model.CacheGetChannel(stored.Id)
				require.NoError(t, err)
				assert.Equal(t, 1.2, cached.GetSetting().GetClaudeCacheTokenMultiplier())
			}
		})
	}
	var created int64
	require.NoError(t, db.Model(&model.Channel{}).Where("name = ?", "must-not-create").Count(&created).Error)
	assert.Zero(t, created)

	for _, payload := range []map[string]any{
		{"id": stored.Id, "name": "unrelated-channel-edit"},
		{"id": stored.Id, "setting": `{"claude_cache_token_multiplier":1,"force_format":true,"system_prompt":"keep me","future_option":{"keep":true}}`},
		{"id": stored.Id, "setting": `{"claude_cache_token_multiplier":null,"force_format":true,"system_prompt":"keep me","future_option":{"keep":true}}`},
	} {
		body, err := common.Marshal(payload)
		require.NoError(t, err)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPut, "/api/channel/", bytes.NewReader(body))
		ctx.Set("id", 1)
		ctx.Set("role", common.RoleRootUser)
		UpdateChannel(ctx)
		var response struct {
			Success bool          `json:"success"`
			Data    model.Channel `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success, recorder.Body.String())
		want := 1.2
		if _, changed := payload["setting"]; changed {
			want = 1
		}
		assert.Equal(t, want, response.Data.GetSetting().GetClaudeCacheTokenMultiplier())
		cached, err := model.CacheGetChannel(stored.Id)
		require.NoError(t, err)
		assert.Equal(t, want, cached.GetSetting().GetClaudeCacheTokenMultiplier())
		assert.Contains(t, *cached.Setting, `"future_option":{"keep":true}`)
		assert.True(t, cached.GetSetting().ForceFormat)
		assert.Equal(t, "keep me", cached.GetSetting().SystemPrompt)
	}
	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/"+strconv.Itoa(stored.Id), nil)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(stored.Id)}}
	GetChannel(ctx)
	var readResponse struct {
		Success bool          `json:"success"`
		Data    model.Channel `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &readResponse))
	assert.True(t, readResponse.Success)
	assert.Equal(t, 1.0, readResponse.Data.GetSetting().GetClaudeCacheTokenMultiplier())
	assert.Empty(t, readResponse.Data.Key)
}
