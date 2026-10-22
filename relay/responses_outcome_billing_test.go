package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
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

func TestIncompleteResponseKeepsOneConsumptionAndOneSettlement(t *testing.T) {
	service.InitHttpClient()
	configureStreamRecoveryBillingTest(t)
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	require.NoError(t, model.DB.Create(&model.User{Id: 895, Username: "outcome-user"}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 896, Name: "outcome-channel"}).Error)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial answer\"}\n\n"+
			"data: {\"type\":\"response.incomplete\",\"response\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n")
	}))
	t.Cleanup(upstream.Close)
	c, info, _ := newResponsesStreamRecoveryFixture(t, upstream.URL, true)
	common.SetContextKey(c, constant.ContextKeyChannelId, 896)
	billing := &streamRecoveryBillingRecorder{preConsumed: 1250}
	info.UserId, info.TokenId, info.UsingGroup = 895, 897, "default"
	info.StartTime, info.Billing, info.FinalPreConsumedQuota = time.Now(), billing, 1250
	info.PriceData = types.PriceData{ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
		GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}
	require.Nil(t, ResponsesHelper(c, info))
	require.Len(t, billing.settled, 1)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, model.LogTypeConsume, logs[0].Type)
	assert.Equal(t, billing.settled[0], logs[0].Quota)
	var outcome map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &outcome))
	assert.Equal(t, "incomplete", outcome["response_status"])
	assert.Equal(t, "error", outcome["stream_status"].(map[string]interface{})["status"])
}
