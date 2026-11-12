package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestToolPriceOptionsRequireRootAuthentication(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousRateLimit, previousRedis := common.GlobalApiRateLimitEnable, common.RedisEnabled
	previousSecret, previousGinMode := common.SessionSecret, gin.Mode()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.GlobalApiRateLimitEnable, common.RedisEnabled = previousRateLimit, previousRedis
		common.SessionSecret = previousSecret
		gin.SetMode(previousGinMode)
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}))
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.GlobalApiRateLimitEnable, common.RedisEnabled = false, false
	common.SessionSecret = "tool-price-root-authentication-test-secret"
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)

	for _, test := range []struct {
		name   string
		role   int
		status int
	}{
		{name: "anonymous", status: http.StatusUnauthorized},
		{name: "user", role: common.RoleCommonUser, status: http.StatusForbidden},
		{name: "admin", role: common.RoleAdminUser, status: http.StatusForbidden},
		{name: "root", role: common.RoleRootUser, status: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/option/tool-prices", nil)
			if test.role != 0 {
				user := model.User{Username: "tool-price-" + test.name, AffCode: test.name, Role: test.role, Status: common.UserStatusEnabled, AuthVersion: 1, Group: "default"}
				require.NoError(t, db.Create(&user).Error)
				session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "tool-price-test")
				require.NoError(t, err)
				request.Header.Set("Authorization", "Bearer "+session.AccessToken)
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			assert.Equal(t, test.status, recorder.Code)
			if test.status == http.StatusOK {
				var response struct {
					Success bool           `json:"success"`
					Data    map[string]any `json:"data"`
				}
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				assert.True(t, response.Success)
				assert.Contains(t, response.Data, "defaults")
				assert.Contains(t, response.Data, "overrides")
			}
		})
	}
}
