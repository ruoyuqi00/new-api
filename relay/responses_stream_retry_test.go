package relay

import (
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesRemoteCompactionDiskBodyPreservesReplayGuards(t *testing.T) {
	service.InitHttpClient()
	service.InitTokenEncoders()
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	configureStreamRecoveryBillingTest(t)
	oldDiskConfig := common.GetDiskCacheConfig()
	common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: true, ThresholdMB: 1, MaxSizeMB: 512, Path: t.TempDir()})
	t.Cleanup(func() { common.SetDiskCacheConfig(oldDiskConfig) })
	for _, test := range []struct {
		name, extra string
		retry       bool
	}{
		{name: "stateless", retry: true},
		{name: "response_chain", extra: `,"previous_response_id":"resp_existing"`},
		{name: "background", extra: `,"background":true`},
		{name: "provider_tool", extra: `,"tools":[{"type":"web_search"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{"model":"gpt-test","stream":true,"instructions":"` + strings.Repeat("context ", 150000) + `","input":"compact"` + test.extra + `}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, sha256.Sum256([]byte(body)), sha256.Sum256(data), "disk inspection must preserve the forwarded payload")
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"unknown\"}}}\n\n")
			}))
			t.Cleanup(server.Close)
			c, info, _ := newResponsesStreamRecoveryFixture(t, server.URL, true)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Codex-Beta-Features", "remote_compaction_v2")
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: true})
			storage, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			require.True(t, storage.IsDisk())
			require.NoError(t, common.UnmarshalBodyReusable(c, info.Request))
			newAPIError := ResponsesHelper(c, info)
			if test.retry {
				require.NotNil(t, newAPIError)
				assert.Equal(t, types.ErrorCodeUpstreamStreamRetry, newAPIError.GetErrorCode())
				assert.False(t, c.Writer.Written())
			} else {
				assert.Nil(t, newAPIError)
				assert.True(t, info.ResponsesStreamRetryDisabled)
			}
		})
	}
}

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
	assert.Nil(t, info.ResponsesDiagnostics, "discarded attempts must not become the final response outcome")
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
	var outcome map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &outcome))
	assert.Equal(t, "completed", outcome["response_status"])
}
