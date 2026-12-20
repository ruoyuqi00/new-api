package dto

import (
	"encoding/json"
)

type TaskError struct {
	Code            string `json:"code"`
	Message         string `json:"message"`
	Data            any    `json:"data"`
	StatusCode      int    `json:"-"`
	LocalError      bool   `json:"-"`
	Error           error  `json:"-"`
	submissionState TaskSubmissionState
}

type TaskSubmissionState string

const (
	TaskSubmissionNotSent   TaskSubmissionState = "not_sent"
	TaskSubmissionRejected  TaskSubmissionState = "rejected"
	TaskSubmissionAmbiguous TaskSubmissionState = "ambiguous"
	TaskSubmissionAccepted  TaskSubmissionState = "accepted"
)

func (e *TaskError) WithSubmissionState(state TaskSubmissionState) *TaskError {
	if e != nil {
		e.submissionState = state
	}
	return e
}

func (e *TaskError) SubmissionState() TaskSubmissionState {
	if e == nil || e.submissionState == "" {
		return TaskSubmissionNotSent
	}
	return e.submissionState
}

type TaskData interface {
	SunoDataResponse | []SunoDataResponse | string | any
}

const TaskSuccessCode = "success"

type TaskResponse[T TaskData] struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

func (t *TaskResponse[T]) IsSuccess() bool {
	return t.Code == TaskSuccessCode
}

type TaskDto struct {
	ID         int64             `json:"id"`
	CreatedAt  int64             `json:"created_at"`
	UpdatedAt  int64             `json:"updated_at"`
	TaskID     string            `json:"task_id"`
	Platform   string            `json:"platform"`
	UserId     int               `json:"user_id"`
	Group      string            `json:"group"`
	ChannelId  int               `json:"channel_id"`
	Quota      int               `json:"quota"`
	Action     string            `json:"action"`
	Status     string            `json:"status"`
	FailReason string            `json:"fail_reason"`
	ResultURL  string            `json:"result_url,omitempty"` // 任务结果 URL（视频地址等）
	SubmitTime int64             `json:"submit_time"`
	StartTime  int64             `json:"start_time"`
	FinishTime int64             `json:"finish_time"`
	Progress   string            `json:"progress"`
	Properties any               `json:"properties"`
	Username   string            `json:"username,omitempty"`
	Data       json.RawMessage   `json:"data"`
	Video      *VideoTaskSummary `json:"video,omitempty"`
	Music      *MusicTaskSummary `json:"music,omitempty"`
}

type MusicTaskSummary struct {
	Model         string `json:"model"`
	AssetCount    int    `json:"asset_count"`
	ReservedQuota *int   `json:"reserved_quota,omitempty"`
	FinalQuota    *int   `json:"final_quota,omitempty"`
}

type VideoTaskParameters struct {
	Duration            *float64 `json:"duration,omitempty"`
	Resolution          string   `json:"resolution,omitempty"`
	Size                string   `json:"size,omitempty"`
	AspectRatio         string   `json:"aspect_ratio,omitempty"`
	Quality             string   `json:"quality,omitempty"`
	Seed                *int64   `json:"seed,omitempty"`
	GenerateAudio       *bool    `json:"generate_audio,omitempty"`
	ReferenceImageCount int      `json:"reference_image_count,omitempty"`
	ReferenceVideoCount int      `json:"reference_video_count,omitempty"`
}

type VideoTaskRate struct {
	Unit           string  `json:"unit"`
	UnitPriceQuota int64   `json:"unit_price_quota,omitempty"`
	Seconds        float64 `json:"seconds,omitempty"`
}

type VideoTaskBilling struct {
	State           string         `json:"state"`
	Source          string         `json:"source,omitempty"`
	Rate            *VideoTaskRate `json:"rate,omitempty"`
	ReservedQuota   *int           `json:"reserved_quota,omitempty"`
	FinalQuota      *int           `json:"final_quota,omitempty"`
	RefundedQuota   *int           `json:"refunded_quota,omitempty"`
	AdditionalQuota *int           `json:"additional_quota,omitempty"`
	RecordedQuota   *int           `json:"recorded_quota,omitempty"`
	VideoTokens     *int           `json:"video_tokens,omitempty"`
	ModelRatio      *float64       `json:"model_ratio,omitempty"`
	GroupRatio      *float64       `json:"group_ratio,omitempty"`
}

type VideoTaskSummary struct {
	Model      string               `json:"model,omitempty"`
	Parameters *VideoTaskParameters `json:"parameters,omitempty"`
	Output     *VideoTaskParameters `json:"output,omitempty"`
	Billing    VideoTaskBilling     `json:"billing"`
}

type FetchReq struct {
	IDs []string `json:"ids"`
}
