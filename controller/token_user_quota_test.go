package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTokenQuotaQueryTest(t *testing.T) *model.User {
	t.Helper()
	previousDB, previousLogDB, previousRedis := model.DB, model.LOG_DB, common.RedisEnabled
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = previousDB, previousLogDB, previousRedis
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	user := &model.User{Username: "quota-owner", Password: "placeholder", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", Quota: 12345, UsedQuota: 678, AuthVersion: 1, AffCode: "quota-owner"}
	require.NoError(t, db.Create(user).Error)
	return user
}

func TestTokenUserQuotaPermissionCreateAndUpdate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		create     any
		update     any
		edit       bool
		want       bool
		statusOnly bool
	}{
		{name: "new key defaults on", want: true},
		{name: "new key explicitly off", create: false},
		{name: "old client edit preserves on", create: true, edit: true, want: true},
		{name: "old client edit preserves off", create: false, edit: true},
		{name: "owner turns off", create: true, update: false, edit: true},
		{name: "owner turns on", create: false, update: true, edit: true, want: true},
		{name: "status-only edit preserves permission", create: true, update: false, edit: true, statusOnly: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := setupTokenQuotaQueryTest(t)
			body := map[string]any{"name": "quota-query", "unlimited_quota": true, "expired_time": -1}
			if tc.create != nil {
				body["allow_user_quota_query"] = tc.create
			}
			ctx, recorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", body, user.Id)
			AddToken(ctx)
			require.True(t, decodeAPIResponse(t, recorder).Success, recorder.Body.String())
			var saved model.Token
			require.NoError(t, model.DB.Where("user_id = ?", user.Id).First(&saved).Error)
			if tc.edit {
				delete(body, "allow_user_quota_query")
				body["id"] = saved.Id
				if tc.update != nil {
					body["allow_user_quota_query"] = tc.update
				}
				target := "/api/token/"
				if tc.statusOnly {
					target += "?status_only=true"
					body["status"] = common.TokenStatusEnabled
				}
				ctx, recorder = newAuthenticatedContext(t, http.MethodPut, target, body, user.Id)
				UpdateToken(ctx)
				require.True(t, decodeAPIResponse(t, recorder).Success, recorder.Body.String())
			}
			ctx, recorder = newAuthenticatedContext(t, http.MethodGet, "/api/token/", nil, user.Id)
			ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(saved.Id)}}
			GetToken(ctx)
			response := decodeAPIResponse(t, recorder)
			require.True(t, response.Success, response.Message)
			var fields map[string]any
			require.NoError(t, common.Unmarshal(response.Data, &fields))
			assert.Equal(t, tc.want, fields["allow_user_quota_query"])
			assert.NotEqual(t, saved.Key, fields["key"], "permission responses must keep masking the key")
		})
	}
}

func TestTokenUsageAccountBalancePermissionAndAuthentication(t *testing.T) {
	for _, tc := range []struct {
		name       string
		allow      bool
		ipLimits   string
		remoteAddr string
		status     int
		userStatus int
		wantHTTP   int
		wantQuota  bool
	}{
		{name: "off preserves existing key-only response", remoteAddr: "203.0.113.7:4321", wantHTTP: 200},
		{name: "on returns account independently of key limit", allow: true, remoteAddr: "203.0.113.7:4321", wantHTTP: 200, wantQuota: true},
		{name: "matching CIDR", allow: true, ipLimits: "203.0.113.0/24", remoteAddr: "203.0.113.7:4321", wantHTTP: 200, wantQuota: true},
		{name: "nonmatching IP denies permission-on query", allow: true, ipLimits: "198.51.100.1", remoteAddr: "203.0.113.7:4321", wantHTTP: 403},
		{name: "nonmatching IP also denies key-only query", ipLimits: "198.51.100.1", remoteAddr: "203.0.113.7:4321", wantHTTP: 403},
		{name: "unresolved IP with whitelist denied", allow: true, ipLimits: "203.0.113.0/24", remoteAddr: "unresolved", wantHTTP: 403},
		{name: "expired key may monitor balance", allow: true, status: common.TokenStatusExpired, remoteAddr: "203.0.113.7:4321", wantHTTP: 200, wantQuota: true},
		{name: "exhausted key may monitor balance", allow: true, status: common.TokenStatusExhausted, remoteAddr: "203.0.113.7:4321", wantHTTP: 200, wantQuota: true},
		{name: "disabled key remains denied", allow: true, status: common.TokenStatusDisabled, remoteAddr: "203.0.113.7:4321", wantHTTP: 401},
		{name: "banned owner remains denied", allow: true, userStatus: common.UserStatusDisabled, remoteAddr: "203.0.113.7:4321", wantHTTP: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := setupTokenQuotaQueryTest(t)
			body := map[string]any{"name": "monitor", "unlimited_quota": true, "expired_time": -1,
				"allow_user_quota_query": tc.allow, "allow_ips": tc.ipLimits}
			ctx, recorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", body, user.Id)
			AddToken(ctx)
			require.True(t, decodeAPIResponse(t, recorder).Success)
			var token model.Token
			require.NoError(t, model.DB.Where("user_id = ?", user.Id).First(&token).Error)
			status := common.TokenStatusEnabled
			if tc.status != 0 {
				status = tc.status
			}
			require.NoError(t, model.DB.Model(&token).Updates(map[string]any{"status": status, "remain_quota": 100, "used_quota": 30}).Error)
			if tc.userStatus != 0 {
				require.NoError(t, model.DB.Model(user).Update("status", tc.userStatus).Error)
			}
			router := gin.New()
			router.GET("/api/usage/token/", middleware.TokenAuthReadOnly(), GetTokenUsage)
			req := httptest.NewRequest(http.MethodGet, "/api/usage/token/", nil)
			req.Header.Set("Authorization", "Bearer sk-"+token.Key)
			req.RemoteAddr = tc.remoteAddr
			recorder = httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, tc.wantHTTP, recorder.Code, recorder.Body.String())
			if tc.wantHTTP != http.StatusOK {
				assert.NotContains(t, recorder.Body.String(), "total_available")
				return
			}
			var response struct {
				Code bool           `json:"code"`
				Data map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Code)
			assert.Equal(t, float64(100), response.Data["total_available"])
			assert.Equal(t, float64(30), response.Data["total_used"])
			if tc.wantQuota {
				assert.Equal(t, map[string]any{"total_available": float64(12345), "total_used": float64(678)}, response.Data["user_quota"])
			} else {
				assert.NotContains(t, response.Data, "user_quota")
			}
			assert.NotContains(t, response.Data, "channel_id")
			assert.NotContains(t, recorder.Body.String(), token.Key)
		})
	}
}

func TestLegacyTokenMigrationKeepsAccountBalancePrivate(t *testing.T) {
	previousDB, previousLogDB, previousRedis := model.DB, model.LOG_DB, common.RedisEnabled
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = previousDB, previousLogDB, previousRedis
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	db := openTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&legacyToken{}))
	require.NoError(t, db.Create(&legacyToken{UserId: 7, Name: "legacy", Key: "legacy-key", Status: common.TokenStatusEnabled}).Error)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	var migrated model.Token
	require.NoError(t, db.Where("name = ?", "legacy").First(&migrated).Error)
	assert.False(t, migrated.AllowUserQuotaQuery, "adding the column must not grant old keys access to account balances")
}

func TestTokenUsagePreservesLiveQuotaAndReadsCurrentPermission(t *testing.T) {
	user := setupTokenQuotaQueryTest(t)
	server := miniredis.RunT(t)
	previousRDB, previousBatch := common.RDB, common.BatchUpdateEnabled
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		common.RDB, common.BatchUpdateEnabled = previousRDB, previousBatch
	})
	common.RDB, common.RedisEnabled, common.BatchUpdateEnabled = client, true, true
	token := model.Token{UserId: user.Id, Key: "quotacachekey", Name: "quota-cache",
		Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 100, UsedQuota: 30,
		AllowUserQuotaQuery: true}
	require.NoError(t, model.DB.Create(&token).Error)
	// Redis reflects consumption not yet flushed to SQL by the batch updater.
	cached := token
	cached.Key, cached.RemainQuota = "", 70
	cacheKey := "token:" + common.GenerateHMAC(token.Key)
	require.NoError(t, common.RedisHSetObj(cacheKey, &cached, time.Minute))
	router := gin.New()
	router.GET("/api/usage/token/", middleware.TokenAuthReadOnly(), GetTokenUsage)
	for _, allow := range []bool{true, false} {
		require.NoError(t, model.DB.Model(&token).Update("allow_user_quota_query", allow).Error)
		req := httptest.NewRequest(http.MethodGet, "/api/usage/token/", nil)
		req.Header.Set("Authorization", "Bearer sk-"+token.Key)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		var response struct {
			Code bool           `json:"code"`
			Data map[string]any `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Code)
		assert.Equal(t, float64(70), response.Data["total_available"], "balance polling must use the live cached key quota")
		_, exposed := response.Data["user_quota"]
		assert.Equal(t, allow, exposed, "revoking permission must take effect even when the cached permission is stale")
		remaining, err := client.HGet(t.Context(), cacheKey, "RemainQuota").Int()
		require.NoError(t, err)
		assert.Equal(t, 70, remaining, "balance polling must not restore quota from stale SQL counters")
	}
}
