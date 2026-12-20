package sora

import (
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanvideo"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCangyuanVideoQuoteUsesUpstreamUnits(t *testing.T) {
	for _, tc := range []struct {
		model, body string
		want        float64
	}{
		{"omni-fast", `{"duration":8}`, 0.792},
		{"seedance-2.0", `{"resolution":"480p","duration":9}`, 4.32},
		{"seedance-2.0", `{"duration":5}`, 5.52},
		{"grok-imagine-video-1.5", `{"resolution":"1080p","duration":5}`, 1.92},
		{"grok-imagine-video-1.5", `{}`, 0.8352},
		{"sd23-seedance-2.5-s", `{"resolution":"1080p","duration":5,"reference_videos":["https://example.com/ref.mp4"]}`, 36},
		{"wan3.0-video", `{"resolution":"720P","duration":5}`, 2.052},
	} {
		t.Run(tc.model+tc.body, func(t *testing.T) {
			amount, err := cangyuanvideo.Quote(tc.model, []byte(tc.body))
			require.NoError(t, err)
			assert.InDelta(t, tc.want, amount, 0.00000001)
		})
	}
	for _, tc := range []struct{ model, body string }{
		{"omni-fast", `{"n":2}`},
		{"grok-imagine-video-1.5", `{"duration":0}`},
		{"grok-imagine-video-1.5", `{"resolution":"720FOO"}`},
		{"topaz-video-upscale", `{"pts":0.15}`},
		{"MAGI-2", `{}`},
	} {
		_, err := cangyuanvideo.Quote(tc.model, []byte(tc.body))
		require.Error(t, err, tc.model)
	}
}

func TestCangyuanSubmitMasksUpstreamResponse(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	info := &relaycommon.RelayInfo{OriginModelName: "site-model", TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
	adaptor := &TaskAdaptor{cangyuan: true}
	upstream := `{"id":"private-id","model":"private-route","status":"queued","video_url":"https://upstream.example/video","billing":{"amount":4}}`
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(upstream)), StatusCode: http.StatusOK}
	id, taskData, taskErr := adaptor.DoResponse(c, resp, info)
	require.Nil(t, taskErr)
	assert.Equal(t, "private-id", id)
	for _, body := range []string{string(taskData), recorder.Body.String()} {
		assert.Contains(t, body, "task_public")
		assert.Contains(t, body, "site-model")
		assert.NotContains(t, body, "private-id")
		assert.NotContains(t, body, "private-route")
		assert.NotContains(t, body, "upstream.example")
		assert.NotContains(t, body, "billing")
	}
}

func TestCangyuanCompletedTaskKeepsResultPrivate(t *testing.T) {
	adaptor := &TaskAdaptor{cangyuan: true}
	data := []byte(`{"id":"private-id","status":"completed","progress":"100%","data":[{"url":"https://upstream.example/video.mp4"}]}`)
	parsed, err := adaptor.ParseTaskResult(data)
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusSuccess, parsed.Status)
	assert.Equal(t, "https://upstream.example/video.mp4", parsed.Url)

	task := &model.Task{TaskID: "task_public", Status: model.TaskStatusSuccess, Progress: "100%", PrivateData: model.TaskPrivateData{CangyuanVideo: true, ResultURL: parsed.Url}}
	body, err := adaptor.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	var reply struct {
		VideoURL string `json:"video_url"`
		Data     []struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(body, &reply))
	require.True(t, strings.HasSuffix(reply.VideoURL, "/v1/videos/task_public/content"), string(body))
	require.Len(t, reply.Data, 1)
	assert.Equal(t, reply.VideoURL, reply.Data[0].URL)
	assert.NotContains(t, string(body), "upstream.example")

	task.Status = model.TaskStatusNotStart
	body, err = adaptor.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"status":"queued"`)
	assert.NotContains(t, string(body), `"video_url"`)
}

func TestCangyuanSettlementMatchesExactTask(t *testing.T) {
	task := &model.Task{
		Properties:  model.Properties{UpstreamModelName: "grok-imagine-video"},
		PrivateData: model.TaskPrivateData{UpstreamTaskID: "private-task", BillingContext: &model.TaskBillingContext{GroupRatio: 1}},
	}
	logs := `{"success":true,"data":[{"type":2,"model_name":"grok-imagine-video","quota":99999,"other":"{\"task_id\":\"other-task\",\"actual_quota\":99999,\"group_ratio\":1}"},{"type":2,"model_name":"grok-imagine-video","quota":40000,"other":"{\"task_id\":\"private-task\",\"actual_quota\":40000,\"group_ratio\":1}"}]}`
	quota, ok := cangyuanLogQuota(strings.NewReader(logs), task)
	require.True(t, ok)
	assert.Equal(t, 48000, quota)
	_, ok = cangyuanLogQuota(strings.NewReader(strings.ReplaceAll(logs, "private-task", "another-task")), task)
	assert.False(t, ok)
}

func TestCangyuanSettlementUsesFrozenSiteRateAndMeasuredSeconds(t *testing.T) {
	unitPrice := 0.396
	frozen := 123456
	task := &model.Task{
		Properties:  model.Properties{UpstreamModelName: "happywan-TE-s"},
		PrivateData: model.TaskPrivateData{UpstreamTaskID: "test-task", BillingContext: &model.TaskBillingContext{GroupRatio: 1}, CangyuanMeterUnitPrice: &unitPrice},
	}
	logs := `{"success":true,"data":[{"type":2,"model_name":"happywan-TE-s","quota":2500000,"other":"{\"task_id\":\"test-task\",\"actual_quota\":2500000,\"group_ratio\":1,\"actual_usage\":{\"known\":true,\"vs\":10,\"ivs\":5}}"}]}`
	quota, ok := cangyuanLogQuota(strings.NewReader(logs), task)
	require.True(t, ok)
	assert.Equal(t, 2970000, quota)
	task.PrivateData.CangyuanQuotedQuota = &frozen
	quota, ok = cangyuanLogQuota(strings.NewReader(logs), task)
	require.True(t, ok)
	assert.Equal(t, frozen, quota)
}
