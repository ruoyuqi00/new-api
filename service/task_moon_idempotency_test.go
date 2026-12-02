package service

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func moonIdempotencyFixture(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.MoonVideoIdempotency{}))
	require.NoError(t, model.DB.Where("1 = 1").Delete(&model.MoonVideoIdempotency{}).Error)
	t.Cleanup(func() { require.NoError(t, model.DB.Where("1 = 1").Delete(&model.MoonVideoIdempotency{}).Error) })
}

func moonIdempotencyRequest(userID int, key, body string) (*gin.Context, *relaycommon.RelayInfo) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if key != "" {
		c.Request.Header.Set("Idempotency-Key", key)
	}
	info := &relaycommon.RelayInfo{
		UserId:        userID,
		ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: 2598, ChannelType: constant.ChannelTypeSora, ChannelBaseUrl: "https://moon.sixai.cc"},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{},
	}
	return c, info
}

func TestMoonIdempotencyValidatesClientKeyBeforeDurableWork(t *testing.T) {
	moonIdempotencyFixture(t)
	for _, key := range []string{"", "has space", " leading", "trailing ", "tab\t", "\x7f", "中文", strings.Repeat("x", 129)} {
		t.Run(key, func(t *testing.T) {
			c, info := moonIdempotencyRequest(101, key, `{"model":"minimax-h3","prompt":"hello"}`)
			_, taskErr := BeginMoonVideoIdempotency(c, info)
			require.NotNil(t, taskErr)
			assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
		})
	}
	var count int64
	require.NoError(t, model.DB.Model(&model.MoonVideoIdempotency{}).Count(&count).Error)
	assert.Zero(t, count)
	for _, key := range []string{"!", strings.Repeat("~", 128)} {
		c, info := moonIdempotencyRequest(101, key, `{"model":"minimax-h3","prompt":"hello"}`)
		replay, taskErr := BeginMoonVideoIdempotency(c, info)
		require.Nil(t, taskErr)
		assert.Nil(t, replay)
		assert.NotEmpty(t, info.PublicTaskID)
	}
}

func TestMoonIdempotencyReplaysCanonicalTaskWithoutAnotherReservation(t *testing.T) {
	moonIdempotencyFixture(t)
	seedUser(t, 101, 400_000)
	c, info := moonIdempotencyRequest(101, "order-1", `{"prompt":"hello","model":"minimax-h3","options":{"seed":0,"audio":false}}`)
	replay, taskErr := BeginMoonVideoIdempotency(c, info)
	require.Nil(t, taskErr)
	require.Nil(t, replay)
	key := c.GetString("moon_upstream_idempotency_key")
	require.NotEmpty(t, key)
	assert.NotEqual(t, "order-1", key)
	require.NoError(t, model.DB.Create(&model.Task{TaskID: info.PublicTaskID, UserId: 101, Quota: 100_000, Status: model.TaskStatusQueued}).Error)
	require.NoError(t, FinishMoonVideoIdempotency(c, info, nil))

	c2, info2 := moonIdempotencyRequest(101, "order-1", " { \"options\":{\"audio\":false,\"seed\":0},\"model\":\"minimax-h3\",\"prompt\":\"hello\" } ")
	replay, taskErr = BeginMoonVideoIdempotency(c2, info2)
	require.Nil(t, taskErr)
	require.NotNil(t, replay)
	require.NotNil(t, replay.Task)
	assert.Equal(t, info.PublicTaskID, replay.PublicTaskID)
	assert.Equal(t, 100_000, replay.Task.Quota)
	assert.Equal(t, key, c2.GetString("moon_upstream_idempotency_key"))
	assert.False(t, info2.SubmissionIntentPersisted)
	var user model.User
	require.NoError(t, model.DB.First(&user, 101).Error)
	assert.Equal(t, 400_000, user.Quota)
	var count int64
	require.NoError(t, model.DB.Model(&model.Task{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestMoonIdempotencyRejectsChangedParametersIncludingLargeNumbersAndOperation(t *testing.T) {
	moonIdempotencyFixture(t)
	c, info := moonIdempotencyRequest(101, "order-precise", `{"model":"minimax-h3","seed":9007199254740992}`)
	_, taskErr := BeginMoonVideoIdempotency(c, info)
	require.Nil(t, taskErr)
	c2, info2 := moonIdempotencyRequest(101, "order-precise", `{"model":"minimax-h3","seed":9007199254740993}`)
	_, taskErr = BeginMoonVideoIdempotency(c2, info2)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusConflict, taskErr.StatusCode)
	c3, info3 := moonIdempotencyRequest(101, "order-precise", `{"model":"minimax-h3","seed":9007199254740992}`)
	c3.Request.URL.Path = "/v1/videos/another-task/remix"
	_, taskErr = BeginMoonVideoIdempotency(c3, info3)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusConflict, taskErr.StatusCode)
}

func TestMoonIdempotencyNamespacesSharedUpstreamAccountByUser(t *testing.T) {
	moonIdempotencyFixture(t)
	c1, info1 := moonIdempotencyRequest(101, "shared-key", `{"model":"minimax-h3"}`)
	c2, info2 := moonIdempotencyRequest(202, "shared-key", `{"model":"minimax-h3"}`)
	for _, request := range []struct {
		c    *gin.Context
		info *relaycommon.RelayInfo
	}{{c1, info1}, {c2, info2}} {
		replay, taskErr := BeginMoonVideoIdempotency(request.c, request.info)
		require.Nil(t, taskErr)
		require.Nil(t, replay)
	}
	assert.NotEqual(t, info1.PublicTaskID, info2.PublicTaskID)
	assert.NotEqual(t, c1.GetString("moon_upstream_idempotency_key"), c2.GetString("moon_upstream_idempotency_key"))
}

func TestMoonIdempotencyConcurrentRequestsGrantOnlyOneSubmissionOwner(t *testing.T) {
	moonIdempotencyFixture(t)
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*MoonVideoIdempotencyReplay, 2)
	errors := make([]*dto.TaskError, 2)
	infos := make([]*relaycommon.RelayInfo, 2)
	for i := range results {
		c, info := moonIdempotencyRequest(101, "concurrent-order", `{"model":"minimax-h3"}`)
		infos[i] = info
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errors[index] = BeginMoonVideoIdempotency(c, info)
		}(i)
	}
	close(start)
	wg.Wait()
	owners := 0
	for i := range results {
		require.Nil(t, errors[i])
		if results[i] == nil {
			owners++
		}
	}
	assert.Equal(t, 1, owners)
	assert.Equal(t, infos[0].PublicTaskID, infos[1].PublicTaskID)
}

func TestMoonIdempotencyCrashNeverReclaimsSubmissionEvenBeforeTaskInsert(t *testing.T) {
	moonIdempotencyFixture(t)
	for _, dispatch := range []bool{false, true} {
		key := "crashed-before-intent"
		if dispatch {
			key = "crashed-before-write"
		}
		c, info := moonIdempotencyRequest(101, key, `{"model":"minimax-h3"}`)
		_, taskErr := BeginMoonVideoIdempotency(c, info)
		require.Nil(t, taskErr)
		if dispatch {
			require.NoError(t, MarkMoonVideoIdempotencyWritePossible(c, info))
		}
		require.NoError(t, model.DB.Model(&model.MoonVideoIdempotency{}).Where("public_task_id = ?", info.PublicTaskID).Update("updated_at", int64(1)).Error)
		c2, info2 := moonIdempotencyRequest(101, key, `{"model":"minimax-h3"}`)
		replay, taskErr := BeginMoonVideoIdempotency(c2, info2)
		require.Nil(t, taskErr)
		require.NotNil(t, replay)
		assert.Nil(t, replay.Task)
		assert.Equal(t, info.PublicTaskID, replay.PublicTaskID)
	}
}

func TestMoonIdempotencyRetriesOnlyCompletedSafePreflightFailure(t *testing.T) {
	moonIdempotencyFixture(t)
	c, info := moonIdempotencyRequest(101, "preflight", `{"model":"minimax-h3"}`)
	_, taskErr := BeginMoonVideoIdempotency(c, info)
	require.Nil(t, taskErr)
	require.NoError(t, FinishMoonVideoIdempotency(c, info, TaskErrorWrapperLocal(errors.New("quote temporarily unavailable"), "quote_failed", http.StatusServiceUnavailable)))
	c2, info2 := moonIdempotencyRequest(101, "preflight", `{"model":"minimax-h3"}`)
	replay, taskErr := BeginMoonVideoIdempotency(c2, info2)
	require.Nil(t, taskErr)
	assert.Nil(t, replay)
	assert.Equal(t, info.PublicTaskID, info2.PublicTaskID)
	require.NoError(t, MarkMoonVideoIdempotencyWritePossible(c2, info2))
	rejection := TaskErrorWrapperLocal(errors.New("provider declined"), "provider_rejected", http.StatusTooManyRequests).WithSubmissionState(dto.TaskSubmissionRejected)
	require.NoError(t, FinishMoonVideoIdempotency(c2, info2, rejection))
	c3, info3 := moonIdempotencyRequest(101, "preflight", `{"model":"minimax-h3"}`)
	_, taskErr = BeginMoonVideoIdempotency(c3, info3)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusTooManyRequests, taskErr.StatusCode)
	assert.Equal(t, "provider_rejected", taskErr.Code)
}

func TestMoonIdempotencyLeavesOtherProvidersUnchanged(t *testing.T) {
	moonIdempotencyFixture(t)
	c, info := moonIdempotencyRequest(101, "", `not JSON`)
	info.ChannelBaseUrl = "https://another.example"
	replay, taskErr := BeginMoonVideoIdempotency(c, info)
	assert.Nil(t, taskErr)
	assert.Nil(t, replay)
	assert.Empty(t, info.PublicTaskID)
	var count int64
	require.NoError(t, model.DB.Model(&model.MoonVideoIdempotency{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestMoonIdempotencyPreventsRetryIntoMoonWithoutOwnership(t *testing.T) {
	moonIdempotencyFixture(t)
	c, info := moonIdempotencyRequest(101, "order-gate", `{"model":"minimax-h3"}`)
	taskErr := RequireMoonVideoIdempotencyOwner(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusConflict, taskErr.StatusCode)
	_, taskErr = BeginMoonVideoIdempotency(c, info)
	require.Nil(t, taskErr)
	assert.Nil(t, RequireMoonVideoIdempotencyOwner(c, info))
	other, otherInfo := moonIdempotencyRequest(101, "", "not JSON")
	otherInfo.ChannelBaseUrl = "https://another.example"
	assert.Nil(t, RequireMoonVideoIdempotencyOwner(other, otherInfo))
}

func TestMoonIdempotencyNormalizesNumericValuesWithoutPrecisionLoss(t *testing.T) {
	moonIdempotencyFixture(t)
	c, info := moonIdempotencyRequest(101, "numeric-order", `{"model":"minimax-h3","seed":123,"duration":4.0}`)
	_, taskErr := BeginMoonVideoIdempotency(c, info)
	require.Nil(t, taskErr)
	c2, info2 := moonIdempotencyRequest(101, "numeric-order", `{"duration":4e0,"seed":1.2300e2,"model":"minimax-h3"}`)
	replay, taskErr := BeginMoonVideoIdempotency(c2, info2)
	require.Nil(t, taskErr)
	require.NotNil(t, replay)
	assert.Equal(t, info.PublicTaskID, replay.PublicTaskID)
}
