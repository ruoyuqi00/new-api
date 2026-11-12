package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolPriceOptionsValidatePersistAndRefresh(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousGinMode := common.RedisEnabled, gin.Mode()
	previousOptions := common.OptionMap
	previousPrices, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.RedisEnabled = previousRedis
		gin.SetMode(previousGinMode)
		common.OptionMap = previousOptions
		require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previousPrices)))
	})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.Log{}))
	common.OptionMap = make(map[string]string)
	const seed = `{"web_search":3,"web_search:claude-*":0,"tool_search":2}`
	require.NoError(t, model.UpdateOption(operation_setting.ToolPriceOptionKey, seed))
	assert.Zero(t, operation_setting.GetToolPriceForModel("web_search", "claude-sonnet"))
	assert.Equal(t, 2.0, operation_setting.GetToolPrice("tool_search"))

	for _, value := range []string{`null`, `[]`, `{"web_search":null}`, `{"web_search":-1}`, `{"web_search":"5"}`, `{"web_search":3,"web_search":4}`, `{"web_search:gpt*bad":1}`, `{"image_generation":1}`} {
		t.Run("reject "+value, func(t *testing.T) {
			body, err := common.Marshal(OptionUpdateRequest{Key: operation_setting.ToolPriceOptionKey, Value: value})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(body))
			UpdateOption(ctx)
			var response map[string]any
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, false, response["success"])
			var persisted model.Option
			require.NoError(t, db.Where(&model.Option{Key: operation_setting.ToolPriceOptionKey}).First(&persisted).Error)
			assert.Equal(t, seed, persisted.Value)
			assert.Equal(t, seed, common.OptionMap[operation_setting.ToolPriceOptionKey])
			assert.Equal(t, 2.0, operation_setting.GetToolPrice("tool_search"))
		})
	}

	require.Error(t, model.UpdateOptionsBulk(map[string]string{operation_setting.ToolPriceOptionKey: `{"web_search":-1}`, "SystemName": "must-not-write"}))
	var count int64
	require.NoError(t, db.Model(&model.Option{}).Where(&model.Option{Key: "SystemName"}).Count(&count).Error)
	assert.Zero(t, count)

	body, err := common.Marshal(OptionUpdateRequest{Key: operation_setting.ToolPriceOptionKey, Value: `{}`})
	require.NoError(t, err)
	saveRecorder := httptest.NewRecorder()
	saveContext, _ := gin.CreateTestContext(saveRecorder)
	saveContext.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(body))
	UpdateOption(saveContext)
	assert.JSONEq(t, `{"success":true,"message":""}`, saveRecorder.Body.String())
	assert.Equal(t, 10.0, operation_setting.GetToolPrice("web_search"))
	assert.Zero(t, operation_setting.GetToolPrice("tool_search"))
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/option/tool-prices", nil)
	GetToolPrices(ctx)
	var response struct {
		Success bool                                     `json:"success"`
		Data    operation_setting.ToolPriceConfiguration `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, "USD/1K billable units", response.Data.Unit)
	assert.Empty(t, response.Data.Overrides)
	assert.Equal(t, 10.0, response.Data.Defaults["web_search"])
	assert.Contains(t, response.Data.Effective, "tool_search")
}
