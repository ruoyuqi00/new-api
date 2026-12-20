package relay

import (
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// TaskHistoryDto adds the dashboard summary without changing relay responses.
func TaskHistoryDto(task *model.Task, admin bool) *dto.TaskDto {
	var result *dto.TaskDto
	if admin {
		result = TaskModel2Dto(task)
	} else {
		result = TaskModel2UserDto(task)
	}
	if task.IsMusicTask() {
		result.Music = &dto.MusicTaskSummary{Model: task.Properties.OriginModelName, AssetCount: len(task.MusicAssetURLs())}
		if task.MoonSettledAt != nil {
			result.Music.FinalQuota = &task.Quota
		} else if task.MoonReservedAt != nil {
			result.Music.ReservedQuota = &task.MoonReservedQuota
		}
		result.Data = nil
		result.ResultURL = ""
		result.Properties = model.Properties{OriginModelName: task.Properties.OriginModelName}
		return result
	}
	if !constant.IsVideoTaskAction(task.Action) && task.Lifecycle != model.TaskLifecycleMoonV1 {
		return result
	}

	private := task.PrivateData
	billing := dto.VideoTaskBilling{State: "unknown", Rate: private.VideoRate}
	if context := private.BillingContext; context != nil {
		if context.ModelRatio > 0 {
			billing.ModelRatio = &context.ModelRatio
		}
		if context.GroupRatio > 0 {
			billing.GroupRatio = &context.GroupRatio
		}
	}
	switch private.BillingSource {
	case "wallet", "subscription":
		billing.Source = private.BillingSource
	}
	if task.Lifecycle == model.TaskLifecycleMoonV1 {
		if task.MoonReservedAt != nil {
			billing.ReservedQuota = &task.MoonReservedQuota
		}
		switch {
		case task.MoonSettledAt != nil:
			billing.State = "settled"
			billing.FinalQuota = &task.Quota
			if billing.ReservedQuota != nil {
				if diff := task.Quota - *billing.ReservedQuota; diff > 0 {
					billing.AdditionalQuota = &diff
				} else if diff < 0 {
					refund := -diff
					billing.RefundedQuota = &refund
				}
			}
			if !private.CangyuanVideo && (private.MoonTotalTokens > 0 ||
				task.Status == model.TaskStatusSuccess && private.VideoRate != nil && private.VideoRate.Unit == "per_1m_video_tokens") {
				billing.VideoTokens = &private.MoonTotalTokens
			}
		case private.MoonResultAvailable:
			billing.State = "awaiting_settlement"
		case task.Status != model.TaskStatusFailure:
			billing.State = "pending"
		}
	} else if task.Status == model.TaskStatusSuccess || (task.Status != model.TaskStatusFailure && task.SubmissionBillingState != nil &&
		*task.SubmissionBillingState == model.TaskSubmissionBillingFinalized) {
		billing.State = "recorded"
		billing.RecordedQuota = &task.Quota
	}

	result.Video = &dto.VideoTaskSummary{
		Model: task.Properties.OriginModelName, Parameters: private.VideoParameters,
		Output: private.VideoOutput, Billing: billing,
	}
	result.ResultURL = ""
	if task.Status == model.TaskStatusSuccess {
		if result.Video.Output == nil {
			result.Video.Output = relaycommon.VideoTaskOutputFromJSON(task.Data)
		}
		result.FailReason = ""
		location := strings.TrimSpace(task.GetResultURL())
		if task.TaskID != "" && (strings.HasPrefix(location, "http://") ||
			strings.HasPrefix(location, "https://") || strings.HasPrefix(location, "data:") ||
			location == "/v1/videos/"+task.TaskID+"/content") {
			result.ResultURL = "/v1/videos/" + url.PathEscape(task.TaskID) + "/content"
		}
	}
	if !admin {
		// The dashboard renders the typed summary and uses the authenticated
		// content endpoint. Provider payloads can contain signed media URLs.
		result.Data = nil
		result.Properties = model.Properties{OriginModelName: task.Properties.OriginModelName}
		result.FailReason = ""
		if task.Status == model.TaskStatusFailure {
			result.FailReason = "Video generation failed"
		}
	}
	return result
}
