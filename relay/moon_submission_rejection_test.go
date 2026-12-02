package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMoonDefinitiveCreateRejectionRefundsReservationOnce(t *testing.T) {
	for _, status := range []int{http.StatusPaymentRequired, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			require.NoError(t, db.AutoMigrate(&model.Task{}, &model.MoonVideoIdempotency{}, &model.User{}, &model.Token{}, &model.Channel{}, &model.Log{}))
			previousDB, previousLogDB := model.DB, model.LOG_DB
			previousBatch, previousRedis := common.BatchUpdateEnabled, common.RedisEnabled
			model.DB, model.LOG_DB = db, db
			common.BatchUpdateEnabled, common.RedisEnabled = false, false
			t.Cleanup(func() {
				model.DB, model.LOG_DB = previousDB, previousLogDB
				common.BatchUpdateEnabled, common.RedisEnabled = previousBatch, previousRedis
			})
			const initialQuota = 100_000_000
			require.NoError(t, db.Create(&model.User{Id: 101, Username: "moon-rejection", Quota: initialQuota}).Error)
			require.NoError(t, db.Create(&model.Token{Id: 301, UserId: 101, Key: "moon-rejection-token", RemainQuota: initialQuota}).Error)
			require.NoError(t, db.Create(&model.Channel{Id: 2598}).Error)
			paths := make(chan string, 2)
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				paths <- request.URL.Path
				assert.Equal(t, "moon.sixai.cc", request.URL.Hostname())
				var user model.User
				assert.NoError(t, db.First(&user, 101).Error)
				w.Header().Set("Content-Type", "application/json")
				if request.URL.Path == "/v1/video/quote" {
					assert.Equal(t, initialQuota, user.Quota, "free preflight must not reserve funds")
					_, _ = io.WriteString(w, `{}`)
					return
				}
				assert.Equal(t, "/v1/videos", request.URL.Path)
				assert.Less(t, user.Quota, initialQuota, "generation must reserve before writing upstream")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"code":"rejected","message":"request rejected"}}`)
			}))
			defer proxy.Close()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(`{"model":"minimax-h3","prompt":"sea","seconds":5}`))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("Idempotency-Key", "rejected-order")
			common.SetContextKey(c, constant.ContextKeyChannelId, 2598)
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeSora)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "http://moon.sixai.cc")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "minimax-h3")
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{Proxy: proxy.URL})
			info := &relaycommon.RelayInfo{UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "minimax-h3", TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
			info.UserSetting.BillingPreference = "wallet_only"
			info.InitChannelMeta(c)
			replay, taskErr := service.BeginMoonVideoIdempotency(c, info)
			require.Nil(t, taskErr)
			require.Nil(t, replay)
			result, taskErr := RelayTaskSubmit(c, info)
			require.Nil(t, result)
			require.NotNil(t, taskErr)
			assert.Equal(t, status, taskErr.StatusCode)
			require.Equal(t, dto.TaskSubmissionRejected, taskErr.SubmissionState())
			assert.Equal(t, []string{"/v1/video/quote", "/v1/videos"}, []string{<-paths, <-paths})
			for range 2 {
				require.NoError(t, service.DeleteTaskSubmissionIntent(info))
				require.NoError(t, service.FinalizeTaskSubmissionBilling(c, info, taskErr, 0))
			}
			var user model.User
			var token model.Token
			var task model.Task
			require.NoError(t, db.First(&user, 101).Error)
			require.NoError(t, db.First(&token, 301).Error)
			require.NoError(t, db.Where("task_id = ?", info.PublicTaskID).First(&task).Error)
			assert.Equal(t, initialQuota, user.Quota)
			assert.Equal(t, initialQuota, token.RemainQuota)
			assert.Zero(t, token.UsedQuota)
			assert.Zero(t, task.Quota)
			assert.EqualValues(t, model.TaskStatusFailure, task.Status)
			var logs int64
			require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeRefund).Count(&logs).Error)
			assert.EqualValues(t, 1, logs)
		})
	}
}

func TestOtherProvidersKeepConservativeRejectionClassification(t *testing.T) {
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://other-provider.example"}, TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	info.BeginRequestAttempt().MarkRequestWritten()
	for _, status := range []int{http.StatusPaymentRequired, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType} {
		assert.Equal(t, dto.TaskSubmissionAmbiguous, classifyTaskSubmissionResponse(info, status))
	}
}
