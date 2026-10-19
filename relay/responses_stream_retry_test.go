package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesRetryDoesNotSettleFailedAttemptAndBillsSuccessfulChannelOnce(t *testing.T) {
	service.InitHttpClient()
	configureStreamRecoveryBillingTest(t)
	oldEnabled, oldTimeout := constant.StreamUsageDrainEnabled, constant.StreamingTimeout
	constant.StreamUsageDrainEnabled, constant.StreamingTimeout = true, 30
	t.Cleanup(func() { constant.StreamUsageDrainEnabled, constant.StreamingTimeout = oldEnabled, oldTimeout })
	require.NoError(t, model.DB.Create(&model.User{Id: 881, Username: "retry-user"}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 882, Name: "failed"}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 884, Name: "successful"}).Error)
	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Codex-Turn-State", "failed-state")
		w.Header().Set(common.RequestIdKey, "failed-upstream-request-id")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_failed\"}}\n\n"+
			"data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_error\"}}}\n\n")
	}))
	t.Cleanup(failed.Close)
	succeeded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Codex-Turn-State", "successful-state")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_successful\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n")
	}))
	t.Cleanup(succeeded.Close)
	c, info, _ := newResponsesStreamRecoveryFixture(t, failed.URL, true)
	common.SetContextKey(c, constant.ContextKeyChannelId, 882)
	c.Request.Header.Set("User-Agent", "codex-cli")
	billing := &streamRecoveryBillingRecorder{preConsumed: 1250}
	info.UserId, info.TokenId, info.UsingGroup = 881, 883, "default"
	info.StartTime, info.Billing, info.FinalPreConsumedQuota = time.Now(), billing, 1250
	info.PriceData = types.PriceData{ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
		GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}
	firstErr := ResponsesHelper(c, info)
	require.NotNil(t, firstErr)
	assert.Equal(t, "upstream_stream_retry", string(firstErr.GetErrorCode()))
	assert.False(t, types.IsSkipRetryError(firstErr))
	assert.False(t, info.GetStreamRecoverySnapshot().Accepted)
	assert.False(t, info.ChannelAffinityResponseIDObserved)
	assert.Zero(t, info.ReceivedResponseCount)
	assert.Empty(t, billing.settled)
	assert.True(t, billing.NeedsRefund())
	assert.Empty(t, c.Writer.Header().Get("X-Codex-Turn-State"))
	assert.Empty(t, c.GetString(common.UpstreamRequestIdKey))
	var count int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&count).Error)
	assert.Zero(t, count)

	common.SetContextKey(c, constant.ContextKeyChannelId, 884)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, succeeded.URL)
	c.Request.Body = io.NopCloser(strings.NewReader(`{"model":"gpt-test","stream":true}`))
	require.Nil(t, ResponsesHelper(c, info))
	assert.Equal(t, []int{12}, billing.settled)
	assert.Equal(t, "successful-state", c.Writer.Header().Get("X-Codex-Turn-State"))
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, 884, logs[0].ChannelId)
	assert.Equal(t, 12, logs[0].Quota)
	assert.Empty(t, logs[0].UpstreamRequestId)
}
