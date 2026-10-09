package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthRoutesKeepRefreshBudgetSeparateFromLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousRedis, previousGlobal := common.RedisEnabled, common.GlobalApiRateLimitEnable
	previousCritical, previousCount, previousDuration := common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration
	previousSessionCount, previousSessionDuration, previousSecure := common.SessionRateLimitNum, common.SessionRateLimitDuration, common.SessionCookieSecure
	common.RedisEnabled, common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = false, false, true
	common.CriticalRateLimitNum, common.CriticalRateLimitDuration = 1, 60
	common.SessionRateLimitNum, common.SessionRateLimitDuration, common.SessionCookieSecure = 2, 60, false
	t.Cleanup(func() {
		common.RedisEnabled, common.GlobalApiRateLimitEnable = previousRedis, previousGlobal
		common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration = previousCritical, previousCount, previousDuration
		common.SessionRateLimitNum, common.SessionRateLimitDuration, common.SessionCookieSecure = previousSessionCount, previousSessionDuration, previousSecure
	})
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	SetApiRouter(engine)
	request := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{"))
		req.RemoteAddr = "192.0.2.81:12345"
		engine.ServeHTTP(recorder, req)
		return recorder
	}
	assert.Equal(t, http.StatusUnauthorized, request("/api/token/batch/keys").Code, "key limits still require authentication")
	assert.Equal(t, http.StatusUnauthorized, request("/api/user/auth/refresh").Code)
	assert.Equal(t, http.StatusUnauthorized, request("/api/user/auth/refresh").Code, "refresh must use its separate budget")
	assert.Equal(t, http.StatusTooManyRequests, request("/api/user/auth/refresh").Code)
	assert.Equal(t, http.StatusOK, request("/api/user/login").Code, "a malformed login reaches validation without another endpoint exhausting its budget")
	assert.Equal(t, http.StatusTooManyRequests, request("/api/user/login").Code, "password submissions remain limited")
}
