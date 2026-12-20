package model

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

type MusicAsset struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type MusicTaskResponse struct {
	ID          string       `json:"id"`
	Object      string       `json:"object"`
	Type        string       `json:"type"`
	Model       string       `json:"model"`
	Status      string       `json:"status"`
	Progress    string       `json:"progress"`
	CreatedAt   int64        `json:"created_at"`
	CompletedAt *int64       `json:"completed_at"`
	Data        []MusicAsset `json:"data"`
	Billing     struct {
		ReservedAmount float64  `json:"reserved_amount"`
		ChargedAmount  *float64 `json:"charged_amount"`
	} `json:"billing"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (t *Task) MusicAssetURLs() []string {
	if t.PrivateData.MusicAssets == nil {
		return nil
	}
	return *t.PrivateData.MusicAssets
}

func (t *Task) IsMusicTask() bool { return t.Platform == constant.TaskPlatformMusic }

func (t *Task) PublicMusicTask() MusicTaskResponse {
	result := MusicTaskResponse{ID: t.TaskID, Object: "audio.task", Type: "music", Model: t.Properties.OriginModelName, Status: "queued", Progress: t.Progress, CreatedAt: t.SubmitTime, Data: []MusicAsset{}}
	if result.Progress == "" {
		result.Progress = "0%"
	}
	switch t.Status {
	case TaskStatusInProgress:
		result.Status = "in_progress"
	case TaskStatusUnknown:
		result.Status = "submission_unknown"
	case TaskStatusSuccess:
		result.Status = "completed"
		for i := range t.MusicAssetURLs() {
			root := strings.TrimRight(system_setting.GetAPIAddress(), "/")
			result.Data = append(result.Data, MusicAsset{Kind: "audio", URL: fmt.Sprintf("%s/v1/music/%s/content/%d", root, t.TaskID, i)})
		}
	case TaskStatusFailure:
		result.Status = "failed"
		result.Error = &struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}{Message: "Audio task failed", Code: "music_task_failed"}
	}
	// The candidate is rendered inside the settlement transaction before its
	// committed timestamps have been assigned. API reads always use the saved row.
	if t.FinishTime > 0 {
		result.CompletedAt = &t.FinishTime
	}
	if t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure {
		amount := 0.0
		if t.Status == TaskStatusSuccess {
			amount = float64(t.Quota) / common.QuotaPerUnit
		}
		result.Billing.ChargedAmount = &amount
	} else {
		result.Billing.ReservedAmount = float64(t.Quota) / common.QuotaPerUnit
	}
	return result
}
