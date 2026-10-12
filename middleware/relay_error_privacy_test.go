package middleware

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupRelayErrorPrivacyTest(t *testing.T) *bytes.Buffer {
	t.Helper()
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousDB, previousMemory, previousRedis := model.DB, common.MemoryCacheEnabled, common.RedisEnabled
	previousType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousMaster, previousSQLite := common.IsMasterNode, common.SQLitePath
	previousWriter := gin.DefaultErrorWriter
	t.Setenv("SQL_DSN", "local")
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode = false
	common.SQLitePath = filepath.Join(t.TempDir(), "privacy.db")
	require.NoError(t, model.InitDB())
	sqlDB, err := model.DB.DB()
	require.NoError(t, err)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}))
	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	var logs bytes.Buffer
	gin.DefaultErrorWriter = &logs
	t.Cleanup(func() {
		model.DB = previousDB
		common.MemoryCacheEnabled, common.RedisEnabled = previousMemory, previousRedis
		common.SetDatabaseTypes(previousType, previousLogType)
		common.IsMasterNode, common.SQLitePath = previousMaster, previousSQLite
		gin.DefaultErrorWriter = previousWriter
		require.NoError(t, sqlDB.Close())
	})
	return &logs
}

func TestDistributorErrorHidesGroupAndPreservesAdminDiagnostic(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en"} {
		t.Run(lang, func(t *testing.T) {
			logs := setupRelayErrorPrivacyTest(t)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set(common.RequestIdKey, "req-distributor")
				c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), common.RequestIdKey, "req-distributor"))
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "private-分组-兜底")
				common.SetContextKey(c, constant.ContextKeyLanguage, lang)
			})
			router.POST("/v1/responses", Distribute(), func(c *gin.Context) { t.Fatal("unavailable model must not reach relay") })
			request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-test","input":"hello"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			assert.Equal(t, http.StatusServiceUnavailable, response.Code)
			var body struct {
				Error types.OpenAIError `json:"error"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, "model_not_found", body.Error.Code)
			assert.Equal(t, "new_api_error", body.Error.Type)
			assert.Contains(t, body.Error.Message, "req-distributor")
			assert.NotContains(t, response.Body.String(), "private-")
			assert.NotContains(t, body.Error.Message, "(distributor)")
			assert.NotContains(t, body.Error.Message, "（distributor）")
			assert.Contains(t, logs.String(), "private-分组-兜底")
			assert.Contains(t, logs.String(), "gpt-test")
		})
	}
}

func TestTokenGroupErrorsHideGroupAndRemainForbidden(t *testing.T) {
	for _, tc := range []struct{ name, userGroup string }{
		{"access denied", "default"},
		{"deprecated", "private-分组-弃用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := setupRelayErrorPrivacyTest(t)
			previousGroups, err := common.Marshal(setting.GetUserUsableGroupsCopy())
			require.NoError(t, err)
			require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"default"}`))
			t.Cleanup(func() { require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(string(previousGroups))) })
			user := model.User{Username: "privacy-user", Password: "fixture", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: tc.userGroup}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{Key: "privacykey", UserId: user.Id, Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true, Group: "private-分组-弃用"}
			require.NoError(t, model.DB.Create(&token).Error)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set(common.RequestIdKey, "req-auth-group")
				common.SetContextKey(c, constant.ContextKeyLanguage, "zh-CN")
			})
			router.POST("/v1/responses", TokenAuth(), func(c *gin.Context) { t.Fatal("forbidden group must not reach relay") })
			request := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			request.Header.Set("Authorization", "Bearer sk-privacykey")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			assert.Equal(t, http.StatusForbidden, response.Code)
			var body struct {
				Error types.OpenAIError `json:"error"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, "", body.Error.Code)
			assert.Contains(t, body.Error.Message, "req-auth-group")
			assert.NotContains(t, response.Body.String(), "private-")
			assert.Contains(t, logs.String(), "private-分组-弃用")
		})
	}
}

func TestMiddlewareRoutingErrorHidesChannelAndKeepsQuotaValidation(t *testing.T) {
	logs := setupRelayErrorPrivacyTest(t)
	for _, tc := range []struct {
		name, message string
		code          types.ErrorCode
		status        int
		private       bool
	}{
		{"pool full", "channel #2581 private-pool concurrency limit reached", types.ErrorCodeGetChannelFailed, http.StatusTooManyRequests, true},
		{"account setup", "private-pool has no available account", types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable, true},
		{"quota", "insufficient user quota", types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, false},
		{"validation", "model is required", types.ErrorCodeInvalidRequest, http.StatusBadRequest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Set(common.RequestIdKey, "req-middleware")
			abortWithOpenAiMessage(c, tc.status, tc.message, tc.code)
			assert.Equal(t, tc.status, response.Code)
			var body struct {
				Error types.OpenAIError `json:"error"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, string(tc.code), body.Error.Code)
			assert.Contains(t, body.Error.Message, "req-middleware")
			if tc.private {
				assert.NotContains(t, response.Body.String(), "private-pool")
				assert.NotContains(t, response.Body.String(), "2581")
			} else {
				assert.Contains(t, body.Error.Message, tc.message)
			}
			assert.Contains(t, logs.String(), tc.message)
		})
	}
}
