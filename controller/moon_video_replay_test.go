package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMoonVideoReplayReturnsSamePublicTaskWithoutPrivateBilling(t *testing.T) {
	for _, task := range []*model.Task{nil, {TaskID: "task_original", Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{Key: "secret-provider-key"}, Data: []byte(`{"billing":{"unit_price":0.01},"id":"provider-private-id"}`)}} {
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		respondMoonVideoReplay(c, &service.MoonVideoIdempotencyReplay{PublicTaskID: "task_original", Task: task})
		if task == nil {
			assert.Equal(t, http.StatusAccepted, r.Code)
		} else {
			assert.Equal(t, http.StatusOK, r.Code)
		}
		assert.Contains(t, r.Body.String(), "task_original")
		assert.NotContains(t, r.Body.String(), "secret-provider-key")
		assert.NotContains(t, r.Body.String(), "provider-private-id")
		assert.NotContains(t, r.Body.String(), "unit_price")
	}
}

type moonReplayTransport struct{ calls *int }

func (transport moonReplayTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	*transport.calls++
	return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("unexpected upstream call")), Header: make(http.Header), Request: request}, nil
}

func TestRelayTaskMoonDuplicateReturnsExistingTaskAndDoesNotSpend(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.User{}, &model.MoonVideoIdempotency{}))
	previousDB := model.DB
	model.DB = db
	calls := 0
	installMoonHTTPTransport(t, moonReplayTransport{calls: &calls})
	t.Cleanup(func() { model.DB = previousDB })
	require.NoError(t, db.Create(&model.User{Id: 46, Username: "duplicate-test", Quota: 1000000}).Error)
	requestBody := `{"model":"minimax-h3","prompt":"Sea","seconds":5}`
	first, _ := gin.CreateTestContext(httptest.NewRecorder())
	first.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(requestBody))
	first.Request.Header.Set("Idempotency-Key", "same-order")
	info := &relaycommon.RelayInfo{UserId: 46, TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://moon.sixai.cc"}}
	replay, taskErr := service.BeginMoonVideoIdempotency(first, info)
	require.Nil(t, taskErr)
	require.Nil(t, replay)
	require.NoError(t, db.Create(&model.Task{TaskID: info.PublicTaskID, UserId: 46, Status: model.TaskStatusQueued, Quota: 150000}).Error)
	require.NoError(t, service.FinishMoonVideoIdempotency(first, info, nil))
	for _, body := range []string{requestBody, `{"model":"minimax-h3","prompt":"Changed","seconds":5}`} {
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("Idempotency-Key", "same-order")
		common.SetContextKey(c, constant.ContextKeyUserId, 46)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "minimax-h3")
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://moon.sixai.cc")
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
		RelayTask(c)
		if body == requestBody {
			assert.Equal(t, http.StatusAccepted, r.Code, r.Body.String())
			assert.Contains(t, r.Body.String(), info.PublicTaskID)
		} else {
			assert.Equal(t, http.StatusConflict, r.Code, r.Body.String())
		}
	}
	assert.Zero(t, calls)
	var user model.User
	require.NoError(t, db.First(&user, 46).Error)
	assert.Equal(t, 1000000, user.Quota)
	var tasks int64
	require.NoError(t, db.Model(&model.Task{}).Count(&tasks).Error)
	assert.EqualValues(t, 1, tasks)
}
