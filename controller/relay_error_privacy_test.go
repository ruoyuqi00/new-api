package controller

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskErrorResponseHidesRoutingDetailsAndPreservesInternalError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousWriter := gin.DefaultErrorWriter
	var logs bytes.Buffer
	gin.DefaultErrorWriter = &logs
	t.Cleanup(func() { gin.DefaultErrorWriter = previousWriter })
	privateMessage := "分组 private-分组 下模型 gpt-test 无可用渠道（retry） channel #2581"
	for _, tc := range []struct {
		name, code string
		status     int
		apiError   bool
	}{
		{"retry selection", "get_channel_failed", http.StatusServiceUnavailable, false},
		{"locked channel", "setup_locked_channel_failed", http.StatusInternalServerError, false},
		{"pool lease", "channel_pool_acquire_failed", http.StatusServiceUnavailable, false},
		{"pool full", "channel_pool_full", http.StatusTooManyRequests, false},
		{"task fetch", "invalid_channel_id", http.StatusBadRequest, false},
		{"source credentials", "channel:no_available_key", http.StatusServiceUnavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var internalError error = errors.New(privateMessage)
			if tc.apiError {
				internalError = types.NewErrorWithStatusCode(internalError, types.ErrorCodeChannelNoAvailableKey, tc.status)
			}
			taskError := service.TaskErrorWrapperLocal(internalError, tc.code, tc.status)
			taskError.Data = map[string]any{"task_id": "public-task", "submission_state": "unknown"}
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
			c.Set(common.RequestIdKey, "req-task-privacy")
			respondTaskError(c, taskError)
			assert.Equal(t, tc.status, response.Code)
			var body dto.TaskError
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, tc.code, body.Code)
			assert.NotContains(t, response.Body.String(), "private-分组")
			assert.NotContains(t, response.Body.String(), "2581")
			assert.Contains(t, body.Message, "req-task-privacy")
			assert.Equal(t, taskError.Data, body.Data, "task tracking must remain available")
			assert.Equal(t, privateMessage, taskError.Message)
			assert.Equal(t, privateMessage, taskError.Error.Error())
			assert.Contains(t, logs.String(), privateMessage)
		})
	}
}

func TestTaskErrorResponsePreservesValidationDetails(t *testing.T) {
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	taskError := service.TaskErrorWrapperLocal(errors.New("duration must be positive"), "invalid_request", http.StatusBadRequest)
	respondTaskError(c, taskError)
	assert.Equal(t, http.StatusBadRequest, response.Code)
	var body dto.TaskError
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
	assert.Equal(t, "duration must be positive", body.Message)
	assert.Equal(t, "invalid_request", body.Code)
}
