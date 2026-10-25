package model

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserLogQueriesHideChannelDetailsAcrossGroupsAndHistory(t *testing.T) {
	truncateTables(t)
	originalMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCache })

	now := time.Now().Unix()
	privateOther := `{
		"channel":2635,"channel_id":2635,"channel_name":"private-channel","channel_type":1,
		"account_pool_id":70,"provider_account_id":80,"provider_account_name":"private-account",
		"use_channel":[2635,2640],"reject_reason":"private-channel rejected the request",
		"admin_info":{"use_channel":[2635]},"audit_info":{"channel_id":2635},
		"is_model_mapped":true,"upstream_model_name":"private-model",
		"po":["set_header X-Internal-Channel = 2635"],"upstream_protocol":"openai",
		"protocol_route":"fallback","final_request_format":"openai-responses",
		"request_conversion":["openai-chat","openai-responses"],
		"stream_status":{"status":"error"},"model_ratio":2,"group_ratio":1.25,
		"usage_source":"upstream","response_status":"incomplete","status_code":502
	}`
	fixtures := []Log{
		{UserId: 42, TokenId: 81, CreatedAt: now - 60, Type: LogTypeConsume, Group: "专享Gemini", ChannelId: 2640, ModelName: "gemini-test", Quota: 125, PromptTokens: 20, CompletionTokens: 5, Content: "ordinary billing note", Other: privateOther},
		{UserId: 42, TokenId: 81, CreatedAt: now - 6*86400, Type: LogTypeError, Group: "专享GPT-PRO正价", ChannelId: 2635, ModelName: "gpt-test", Content: "status_code=502, upstream channel #2635 private-channel https://private-upstream.example rejected the request", Other: privateOther},
		{UserId: 42, TokenId: 81, CreatedAt: now - 3*86400, Type: LogTypeConsume, Group: "专享Claude-MAX", ChannelId: 2632, ModelName: "claude-test", Quota: 88, Other: "not valid JSON"},
		{UserId: 42, TokenId: 81, CreatedAt: now - 5*86400, Type: LogTypeRefund, Group: "video-group", ChannelId: 2640, Quota: 50, Other: `{"reason":"Failed to get channel info, channel ID: 2640"}`},
	}
	require.NoError(t, LOG_DB.Create(&fixtures).Error)

	queries := []struct {
		name string
		load func() ([]*Log, error)
	}{
		{"user history", func() ([]*Log, error) {
			logs, total, err := GetUserLogs(42, LogTypeUnknown, now-7*86400, now, "", "", 0, 10, "", "", "")
			assert.Equal(t, int64(4), total)
			return logs, err
		}},
		{"api key history", func() ([]*Log, error) { return GetLogByTokenId(81) }},
	}
	for _, query := range queries {
		t.Run(query.name, func(t *testing.T) {
			logs, err := query.load()
			require.NoError(t, err)
			require.Len(t, logs, 4)
			for _, log := range logs {
				assert.Zero(t, log.ChannelId)
				assert.Empty(t, log.ChannelName)
				assert.NotEmpty(t, log.Group)
				var other map[string]any
				require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
				for _, field := range []string{"channel", "channel_id", "channel_name", "channel_type", "account_pool_id", "provider_account_id", "provider_account_name", "use_channel", "reject_reason", "admin_info", "audit_info", "is_model_mapped", "upstream_model_name", "stream_status", "po", "upstream_protocol", "protocol_route", "final_request_format", "request_conversion"} {
					assert.NotContains(t, other, field)
				}
				if log.Type == LogTypeError {
					assert.NotEmpty(t, log.Content)
					for _, detail := range []string{"2635", "private-channel", "private-upstream"} {
						assert.NotContains(t, log.Content, detail)
					}
				}
				if log.Type == LogTypeRefund {
					assert.NotEmpty(t, other["reason"])
					assert.NotContains(t, other["reason"], "2640")
					assert.Equal(t, 50, log.Quota)
				}
				if log.ModelName == "gemini-test" {
					assert.Equal(t, 125, log.Quota)
					assert.Equal(t, 20, log.PromptTokens)
					assert.Equal(t, 5, log.CompletionTokens)
					assert.Equal(t, "ordinary billing note", log.Content)
					assert.Equal(t, float64(2), other["model_ratio"])
					assert.Equal(t, float64(1.25), other["group_ratio"])
					assert.Equal(t, "upstream", other["usage_source"])
					assert.Equal(t, "incomplete", other["response_status"])
				}
			}
		})
	}

	adminLogs, total, err := GetAllLogs(LogTypeUnknown, now-7*86400, now, "", "", "", 0, 10, 0, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, int64(4), total)
	require.Len(t, adminLogs, 4)
	for _, log := range adminLogs {
		assert.NotZero(t, log.ChannelId)
		if log.Type == LogTypeError {
			assert.Contains(t, log.Content, "private-channel")
			var other map[string]any
			require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
			assert.Equal(t, "private-channel", other["channel_name"])
			assert.Contains(t, other, "admin_info")
		}
		if log.Type == LogTypeRefund {
			assert.Contains(t, log.Other, "channel ID: 2640")
		}
	}
}

func TestMappedModelMetadataIsHiddenFromUserLogsButRetainedForAdmins(t *testing.T) {
	truncateTables(t)
	actualResponseModel := "provider-returned-model"
	originalOther := `{
		"is_model_mapped":true,
		"upstream_model_name":"internal-upstream-model",
		"model_price":0.5,
		"model_ratio":2,
		"group_ratio":1.25
	}`
	require.NoError(t, LOG_DB.Create(&Log{
		UserId:              42,
		CreatedAt:           100,
		Type:                LogTypeConsume,
		ActualResponseModel: &actualResponseModel,
		Other:               originalOther,
	}).Error)

	userLogs, total, err := GetUserLogs(42, LogTypeUnknown, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, userLogs, 1)
	assert.Nil(t, userLogs[0].ActualResponseModel)
	var userOther map[string]json.RawMessage
	require.NoError(t, common.UnmarshalJsonStr(userLogs[0].Other, &userOther))
	assert.NotContains(t, userOther, "is_model_mapped")
	assert.NotContains(t, userOther, "upstream_model_name")
	assert.Equal(t, "0.5", string(userOther["model_price"]))
	assert.Equal(t, "2", string(userOther["model_ratio"]))
	assert.Equal(t, "1.25", string(userOther["group_ratio"]))

	adminLogs, total, err := GetAllLogs(LogTypeUnknown, 0, 0, "", "", "", 0, 10, 0, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, adminLogs, 1)
	require.NotNil(t, adminLogs[0].ActualResponseModel)
	assert.Equal(t, actualResponseModel, *adminLogs[0].ActualResponseModel)
	var adminOther map[string]json.RawMessage
	require.NoError(t, common.UnmarshalJsonStr(adminLogs[0].Other, &adminOther))
	assert.Equal(t, "true", string(adminOther["is_model_mapped"]))
	assert.JSONEq(t, `"internal-upstream-model"`, string(adminOther["upstream_model_name"]))
	assert.Equal(t, "0.5", string(adminOther["model_price"]))
	assert.Equal(t, "2", string(adminOther["model_ratio"]))
	assert.Equal(t, "1.25", string(adminOther["group_ratio"]))
}

func TestLogActualResponseModelColumnIsNullable(t *testing.T) {
	truncateTables(t)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, CreatedAt: 1, Type: LogTypeConsume}).Error)

	var persisted Log
	require.NoError(t, LOG_DB.First(&persisted).Error)
	assert.Nil(t, persisted.ActualResponseModel)
}

func TestRecordConsumeLogPersistsActualResponseModel(t *testing.T) {
	truncateTables(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Set("username", "audit-user")

	RecordConsumeLog(c, 7, RecordConsumeLogParams{
		ChannelId:           9,
		ModelName:           "request-model",
		ActualResponseModel: "response-model",
		Other:               map[string]interface{}{},
	})

	var persisted Log
	require.NoError(t, LOG_DB.Where("user_id = ?", 7).First(&persisted).Error)
	require.NotNil(t, persisted.ActualResponseModel)
	assert.Equal(t, "response-model", *persisted.ActualResponseModel)
}
