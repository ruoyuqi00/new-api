package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanmusic"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

func runMoonTaskPollingOnce(ctx context.Context) int {
	tasks, err := model.GetMoonTasksForPolling(100)
	if err != nil {
		logger.LogError(ctx, "Moon polling query failed: "+err.Error())
		return 0
	}
	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		// Advance every attempted row, including unknown identities and failed
		// queries, so a full page of unavailable tasks cannot starve later work.
		next := time.Now().Add(time.Minute).Unix()
		if err := model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Update("moon_next_poll_at", next).Error; err != nil {
			continue
		}
		if task.MoonSettledAt != nil {
			if err := settleMoonTaskBilling(ctx, task, task.Quota, task.Status == model.TaskStatusSuccess); err != nil {
				logger.LogError(ctx, "Moon log retry pending: "+err.Error())
			}
			continue
		}
		if task.GetUpstreamTaskID() == "" {
			// Moon documents task-ID lookup only. Never substitute our public ID
			// or submit a second generation to try to recover an ambiguous write.
			if task.SubmitTime > 0 && time.Now().Unix()-task.SubmitTime >= 86400 && !task.PrivateData.MoonResultAvailable {
				task.FailReason = "task_result_unavailable_24h: task identity could not be recovered"
				if err := settleMoonTaskBilling(ctx, task, 0, false); err != nil {
					logger.LogError(ctx, "Moon unknown refund pending: "+err.Error())
				}
			}
			continue
		}
		ch, err := model.CacheGetChannel(task.ChannelId)
		if err != nil {
			logger.LogError(ctx, "Moon task channel unavailable: "+err.Error())
			continue
		}
		if (task.PrivateData.CangyuanVideo && !common.IsCangyuanVideoChannel(ch.Type, ch.GetBaseURL())) || (task.IsMusicTask() && !cangyuanmusic.IsChannel(ch.Type, ch.GetBaseURL())) {
			logger.LogError(ctx, "Video task channel configuration no longer matches its provider")
			continue
		}
		adaptor := GetTaskAdaptorFunc(task.Platform)
		if adaptor == nil {
			continue
		}
		adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: ch.Type, ChannelBaseUrl: ch.GetBaseURL(), ApiKey: ch.Key}})
		if err := updateMoonVideoTask(ctx, adaptor, ch, task); err != nil {
			logger.LogError(ctx, fmt.Sprintf("Moon task %s pending: %v", task.TaskID, err))
		}
	}
	return len(tasks)
}

func updateMoonVideoTask(ctx context.Context, adaptor TaskPollingAdaptor, ch *model.Channel, task *model.Task) error {
	if task.MoonSettledAt != nil {
		return settleMoonTaskBilling(ctx, task, task.Quota, task.Status == model.TaskStatusSuccess)
	}
	upstreamID := task.GetUpstreamTaskID()
	if upstreamID == "" {
		return errors.New("Moon upstream task identity unavailable; reservation retained")
	}
	key := ch.Key
	if task.PrivateData.Key != "" {
		key = task.PrivateData.Key
	}
	var resp *http.Response
	var err error
	lookup := map[string]any{"task_id": upstreamID, "action": task.Action}
	if fetcher, ok := adaptor.(interface {
		FetchTaskWithContext(context.Context, string, string, map[string]any, string) (*http.Response, error)
	}); ok {
		resp, err = fetcher.FetchTaskWithContext(ctx, ch.GetBaseURL(), key, lookup, ch.GetSetting().Proxy)
	} else {
		resp, err = adaptor.FetchTask(ch.GetBaseURL(), key, lookup, ch.GetSetting().Proxy)
	}
	if err != nil {
		return err
	}
	if resp == nil || resp.Body == nil {
		return errors.New("empty Moon task response")
	}
	defer resp.Body.Close()
	var reader io.Reader = resp.Body
	if task.IsMusicTask() {
		reader = io.LimitReader(reader, 1<<20)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		// A missing result must be confirmed by a final lookup at expiry;
		// transient upstream errors never turn into an automatic failure.
		if resp.StatusCode == http.StatusNotFound && task.SubmitTime > 0 && time.Now().Unix()-task.SubmitTime >= 86400 && !task.PrivateData.MoonResultAvailable {
			task.FailReason = "task_result_unavailable_24h"
			return settleMoonTaskBilling(ctx, task, 0, false)
		}
		return fmt.Errorf("Moon task lookup returned %d", resp.StatusCode)
	}
	var musicReport cangyuanmusic.UpstreamTask
	if task.IsMusicTask() && (common.Unmarshal(body, &musicReport) != nil || musicReport.ID != upstreamID) {
		return errors.New("unexpected audio task identity")
	}
	var result *relaycommon.TaskInfo
	if parser, ok := adaptor.(interface {
		ParseTaskResultWithModel([]byte, string) (*relaycommon.TaskInfo, error)
	}); ok {
		result, err = parser.ParseTaskResultWithModel(body, taskModelName(task))
	} else {
		result, err = adaptor.ParseTaskResult(body)
	}
	if err != nil {
		return err
	}
	if result == nil {
		return errors.New("empty Moon task status")
	}
	// Billing consumes the upstream usage, never the sanitised response's estimate.
	task.Data = body
	var upstream struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if err := common.Unmarshal(body, &upstream); err == nil {
		status := upstream.Status
		if status == "" && len(upstream.Data) > 0 {
			var nested struct {
				Status string `json:"status"`
			}
			if common.Unmarshal(upstream.Data, &nested) == nil {
				status = nested.Status
			}
		}
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "completed", "succeeded", "success", "done", "usage_pending", "funding_pending", "commit_pending", "settlement_pending", "settlement_balance_required":
			task.PrivateData.MoonResultAvailable = true
		}
	}
	if result.Url != "" {
		task.PrivateData.MoonResultAvailable = true
	}
	if result.Status == model.TaskStatusSuccess {
		actual, authoritative := task.Quota, false
		if task.IsMusicTask() {
			assets, err := musicReport.Assets()
			if err != nil {
				return err
			}
			task.PrivateData.MusicAssets = &assets
			authoritative = true
		} else if task.PrivateData.CangyuanVideo {
			if finalQuota := task.PrivateData.CangyuanFinalQuota; finalQuota != nil {
				actual, authoritative = *finalQuota, true
			} else if billing, ok := adaptor.(interface {
				CangyuanActualQuota(context.Context, string, string, *model.Task) (int, bool)
			}); ok {
				actual, authoritative = billing.CangyuanActualQuota(ctx, key, ch.GetSetting().Proxy, task)
				if authoritative {
					task.PrivateData.CangyuanFinalQuota = &actual
				}
			}
		} else if billing, ok := adaptor.(interface {
			MoonActualQuota(*model.Task, *relaycommon.TaskInfo) (int, bool)
		}); ok {
			actual, authoritative = billing.MoonActualQuota(task, result)
		}
		if authoritative {
			if !task.IsMusicTask() {
				task.PrivateData.VideoOutput = relaycommon.VideoTaskOutputFromJSON(body)
			}
			task.PrivateData.MoonTotalTokens = result.TotalTokens
			task.Status = model.TaskStatusSuccess
			task.Progress = "100%"
			task.FailReason = ""
			if !task.IsMusicTask() {
				task.PrivateData.ResultURL = result.Url
			}
			task.Data = moonPublicTaskData(task)
			if err := settleMoonTaskBilling(ctx, task, actual, true); err == nil {
				return nil
			} else if !errors.Is(err, model.ErrMoonSettlementBalanceRequired) && !errors.Is(err, model.ErrMoonBatchBillingUnsupported) {
				return err
			}
			task.FailReason = model.ErrMoonSettlementBalanceRequired.Error()
			task.PrivateData.ResultURL = ""
		}
	}
	if result.Status == model.TaskStatusFailure {
		if task.PrivateData.MoonResultAvailable {
			return errors.New("Moon returned failure after making a result available; reservation retained")
		}
		task.FailReason = common.SanitizeTaskFailureReason(result.Reason)
		task.Status = model.TaskStatusFailure
		task.Data = moonPublicTaskData(task)
		return settleMoonTaskBilling(ctx, task, 0, false)
	}
	if task.SubmitTime > 0 && time.Now().Unix()-task.SubmitTime >= 86400 && !task.PrivateData.MoonResultAvailable {
		task.FailReason = "video_result_unavailable_24h"
		task.Status = model.TaskStatusFailure
		task.Data = moonPublicTaskData(task)
		return settleMoonTaskBilling(ctx, task, 0, false)
	}
	task.Status = model.TaskStatusInProgress
	if result.Status == model.TaskStatusQueued || result.Status == model.TaskStatusSubmitted {
		task.Status = model.TaskStatus(result.Status)
	}
	task.Progress = result.Progress
	if task.Progress == "" || task.Progress == "100%" {
		task.Progress = "50%"
	}
	task.Data = moonPublicTaskData(task)
	next := time.Now().Add(15 * time.Second).Unix()
	if task.PrivateData.MoonResultAvailable {
		next = time.Now().Add(time.Minute).Unix()
	}
	return model.DB.Model(&model.Task{}).Where("id = ? AND lifecycle = ? AND moon_settled_at IS NULL", task.ID, model.TaskLifecycleMoonV1).Updates(map[string]any{
		"status": task.Status, "progress": task.Progress, "data": task.Data, "private_data": task.PrivateData, "fail_reason": task.FailReason, "moon_next_poll_at": next,
	}).Error
}

func moonPublicTaskData(task *model.Task) []byte {
	if task.IsMusicTask() {
		body, _ := common.Marshal(task.PublicMusicTask())
		return body
	}
	video := task.ToOpenAIVideo()
	if task.Status == model.TaskStatusFailure && !task.PrivateData.CangyuanVideo {
		video.Error = &dto.OpenAIVideoError{Message: common.SanitizeTaskFailureReason(task.FailReason), Code: "moon_video_failed"}
	}
	body, _ := common.Marshal(video)
	return body
}
