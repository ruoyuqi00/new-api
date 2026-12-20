package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoTaskParametersSummaryKeepsBillingInputsWithoutMediaURLs(t *testing.T) {
	body := []byte(`{
		"model":"video-model",
		"prompt":"private creative prompt",
		"duration":8,
		"resolution":"720p",
		"size":"16:9",
		"seed":42,
		"generate_audio":false,
		"image_url":"https://private.example/image.png?signature=secret",
		"reference_videos":["https://private.example/video.mp4?signature=secret"]
	}`)

	got := relaycommon.VideoTaskParametersFromJSON(body)

	require.NotNil(t, got)
	require.NotNil(t, got.Duration)
	assert.Equal(t, float64(8), *got.Duration)
	assert.Equal(t, "720p", got.Resolution)
	assert.Equal(t, "16:9", got.AspectRatio)
	require.NotNil(t, got.Seed)
	assert.Equal(t, int64(42), *got.Seed)
	require.NotNil(t, got.GenerateAudio)
	assert.False(t, *got.GenerateAudio)
	assert.Equal(t, 1, got.ReferenceImageCount)
	assert.Equal(t, 1, got.ReferenceVideoCount)

	payload, err := common.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "private creative prompt")
	assert.NotContains(t, string(payload), "private.example")
	assert.NotContains(t, string(payload), "signature")
}

func TestVideoTaskParametersSummaryAcceptsNestedMetadataAndOmitsMalformedValues(t *testing.T) {
	got := relaycommon.VideoTaskParametersFromJSON([]byte(`{
		"metadata":{"parameters":{"durationSeconds":5,"aspect_ratio":"9:16","quality":"high"}},
		"duration":"not-a-number",
		"images":["one","two"]
	}`))

	require.NotNil(t, got)
	require.NotNil(t, got.Duration)
	assert.Equal(t, float64(5), *got.Duration)
	assert.Equal(t, "9:16", got.AspectRatio)
	assert.Equal(t, "high", got.Quality)
	assert.Equal(t, 2, got.ReferenceImageCount)
}

func TestVideoTaskHistoryShowsOnlyConfirmedAmountsAndLocalResult(t *testing.T) {
	stamp := int64(1)
	task := &model.Task{
		Lifecycle: model.TaskLifecycleMoonV1, Action: constant.TaskActionGenerate, TaskID: "task_public",
		Status: model.TaskStatusInProgress, Quota: 800, MoonReservedQuota: 800,
		Data: []byte(`{"url":"https://private.example/secret"}`),
		PrivateData: model.TaskPrivateData{
			Key: "secret-key", ResultURL: "https://private.example/secret",
		},
	}

	pending := TaskHistoryDto(task, false)
	require.NotNil(t, pending.Video)
	assert.Nil(t, pending.Video.Billing.ReservedQuota, "the intent alone is not a reservation")
	assert.Nil(t, pending.Video.Billing.FinalQuota)
	assert.Empty(t, pending.ResultURL)

	task.MoonReservedAt = &stamp
	task.Status = model.TaskStatusSuccess
	task.Quota = 0
	task.MoonSettledAt = &stamp
	settled := TaskHistoryDto(task, false)
	require.NotNil(t, settled.Video.Billing.FinalQuota)
	assert.Zero(t, *settled.Video.Billing.FinalQuota)
	assert.Equal(t, 800, *settled.Video.Billing.RefundedQuota)
	assert.Equal(t, "/v1/videos/task_public/content", settled.ResultURL)
	payload, err := common.Marshal(settled)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "private.example")
	assert.NotContains(t, string(payload), "secret-key")

	task.Status = model.TaskStatusFailure
	task.MoonSettledAt = nil
	failed := TaskHistoryDto(task, false)
	assert.Nil(t, failed.Video.Billing.FinalQuota)
	assert.Nil(t, failed.Video.Billing.RefundedQuota)
	assert.Empty(t, failed.ResultURL)

	state := model.TaskSubmissionBillingFinalized
	task.Lifecycle = ""
	task.SubmissionBillingState = &state
	task.Quota = 800
	legacyFailure := TaskHistoryDto(task, false)
	assert.Equal(t, "unknown", legacyFailure.Video.Billing.State)
	assert.Nil(t, legacyFailure.Video.Billing.RecordedQuota)
}
