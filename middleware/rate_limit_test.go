package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exerciseRateLimit(t *testing.T, limiter gin.HandlerFunc) {
	t.Helper()
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.GET("/limited", limiter, func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	request := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "192.0.2.10:12345"
		router.ServeHTTP(recorder, req)
		return recorder
	}

	assert.Equal(t, http.StatusNoContent, request().Code)
	limited := request()
	assert.Equal(t, http.StatusTooManyRequests, limited.Code)
	assert.Equal(t, "37", limited.Header().Get("Retry-After"))
}

func isolateMemoryRateLimiter(t *testing.T) {
	t.Helper()
	previousLimiter := inMemoryRateLimiter
	previousExpiration := common.RateLimitKeyExpirationDuration
	inMemoryRateLimiter = common.InMemoryRateLimiter{}
	// These tests check request windows. Disable background cleanup while the
	// test owns the limiter so a goroutine cannot outlive the test fixture.
	common.RateLimitKeyExpirationDuration = 0
	t.Cleanup(func() {
		inMemoryRateLimiter = previousLimiter
		common.RateLimitKeyExpirationDuration = previousExpiration
	})
}

func TestMemoryRateLimiterAddsRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	isolateMemoryRateLimiter(t)
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled = previousRedisEnabled
	})

	exerciseRateLimit(t, rateLimitFactory(1, 37, "TEST_MEMORY"))
}

func TestRedisRateLimiterAddsRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := miniredis.RunT(t)
	previousRedisEnabled := common.RedisEnabled
	previousRDB := common.RDB
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		_ = common.RDB.Close()
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRDB
	})

	exerciseRateLimit(t, rateLimitFactory(1, 37, "TEST_REDIS"))
}

func TestCriticalLimitsDoNotLetKeyReadsBlockLogin(t *testing.T) {
	for _, redisEnabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("redis=%t", redisEnabled), func(t *testing.T) {
			previousRedis, previousRDB := common.RedisEnabled, common.RDB
			previousEnabled, previousCount, previousDuration := common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration
			common.RedisEnabled = redisEnabled
			common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration = true, 1, 37
			if !redisEnabled {
				isolateMemoryRateLimiter(t)
			}
			if redisEnabled {
				server := miniredis.RunT(t)
				client := redis.NewClient(&redis.Options{Addr: server.Addr()})
				common.RDB = client
				t.Cleanup(func() { require.NoError(t, client.Close()) })
			}
			t.Cleanup(func() {
				common.RedisEnabled, common.RDB = previousRedis, previousRDB
				common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration = previousEnabled, previousCount, previousDuration
			})
			router := gin.New()
			require.NoError(t, router.SetTrustedProxies(nil))
			for _, path := range []string{"/api/token/:id/key", "/api/user/login", "/api/user/register"} {
				router.POST(path, CriticalRateLimit(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
			}
			request := func(path string) *httptest.ResponseRecorder {
				recorder := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, path, nil)
				req.RemoteAddr = "192.0.2.10:12345"
				router.ServeHTTP(recorder, req)
				return recorder
			}
			assert.Equal(t, http.StatusNoContent, request("/api/token/1/key").Code)
			assert.Equal(t, http.StatusTooManyRequests, request("/api/token/2/key").Code, "path parameters cannot create fresh rate buckets")
			assert.Equal(t, http.StatusNoContent, request("/api/user/login").Code, "key reads must not exhaust the login budget")
			limited := request("/api/user/login?turnstile=changed")
			assert.Equal(t, http.StatusTooManyRequests, limited.Code, "query parameters cannot evade the login cap")
			var payload struct {
				Success    bool   `json:"success"`
				Code       string `json:"code"`
				RetryAfter int64  `json:"retry_after"`
			}
			require.NoError(t, common.Unmarshal(limited.Body.Bytes(), &payload))
			assert.False(t, payload.Success)
			assert.Equal(t, "RATE_LIMITED", payload.Code)
			assert.Greater(t, payload.RetryAfter, int64(0))
			assert.Equal(t, http.StatusNoContent, request("/api/user/register").Code)
		})
	}
}

func TestTokenKeyLimitUsesAuthenticatedUserInsteadOfSharedIP(t *testing.T) {
	setupDashboardAuthMiddlewareTest(t)
	createMiddlewarePATUser(t, "key-reader-a", "key-reader-a-token")
	createMiddlewarePATUser(t, "key-reader-b", "key-reader-b-token")
	isolateMemoryRateLimiter(t)
	previousEnabled, previousCount, previousDuration := common.CriticalRateLimitEnable, common.TokenKeyRateLimitNum, common.TokenKeyRateLimitDuration
	common.CriticalRateLimitEnable, common.TokenKeyRateLimitNum, common.TokenKeyRateLimitDuration = true, 1, 60
	t.Cleanup(func() {
		common.CriticalRateLimitEnable, common.TokenKeyRateLimitNum, common.TokenKeyRateLimitDuration = previousEnabled, previousCount, previousDuration
	})
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/api/token/batch/keys", UserAuth(), TokenKeyRateLimit(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/api/token/:id/key", UserAuth(), TokenKeyRateLimit(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	request := func(path, credential, ip string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = ip + ":12345"
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		router.ServeHTTP(recorder, req)
		return recorder
	}
	assert.Equal(t, http.StatusUnauthorized, request("/api/token/batch/keys", "", "192.0.2.11").Code)
	assert.Equal(t, http.StatusNoContent, request("/api/token/batch/keys", "key-reader-a-token", "192.0.2.11").Code)
	assert.Equal(t, http.StatusTooManyRequests, request("/api/token/1/key", "key-reader-a-token", "192.0.2.12").Code, "changing IP or key-read endpoint cannot bypass a user's cap")
	assert.Equal(t, http.StatusNoContent, request("/api/token/batch/keys", "key-reader-b-token", "192.0.2.11").Code, "another user on the same network keeps their own budget")
}
