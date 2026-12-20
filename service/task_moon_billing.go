package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

func ReserveMoonTaskBilling(c *gin.Context, info *relaycommon.RelayInfo, quota int) *types.NewAPIError {
	if info == nil || info.TaskRelayInfo == nil || !info.SubmissionIntentPersisted {
		return types.NewError(errors.New("missing Moon submission intent"), types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	task, err := model.ReserveMoonTaskQuota(info.PublicTaskID, quota, common.NormalizeBillingPreference(info.UserSetting.BillingPreference), info.IsPlayground)
	if err != nil {
		if errors.Is(err, model.ErrMoonBatchBillingUnsupported) {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeUpdateDataError, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
	}
	info.FinalPreConsumedQuota = task.Quota
	info.BillingSource = task.PrivateData.BillingSource
	info.SubscriptionId = task.PrivateData.SubscriptionId
	info.Billing = &moonTaskReservation{taskID: task.ID, quota: task.Quota}
	return nil
}

type moonTaskReservation struct {
	taskID int64
	quota  int
}

func (r *moonTaskReservation) GetPreConsumedQuota() int { return r.quota }
func (r *moonTaskReservation) NeedsRefund() bool        { return true }
func (r *moonTaskReservation) Reserve(target int) error {
	if target != r.quota {
		return errors.New("Moon reservation is frozen")
	}
	return nil
}
func (r *moonTaskReservation) Settle(actual int) error {
	if actual != r.quota {
		return errors.New("Moon task settlement requires durable lifecycle")
	}
	return nil
}
func (r *moonTaskReservation) Refund(c *gin.Context) {
	var task model.Task
	if err := model.DB.First(&task, r.taskID).Error; err != nil {
		return
	}
	if task.SubmissionStage == nil || (*task.SubmissionStage != model.TaskSubmissionStagePreWrite && *task.SubmissionStage != model.TaskSubmissionStageRejected) {
		return
	}
	task.FailReason = "Task submission rejected"
	_ = settleMoonTaskBilling(c, &task, 0, false)
}

func settleMoonTaskBilling(ctx context.Context, task *model.Task, actualQuota int, success bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if task.MoonSettledAt == nil {
		task.Status = model.TaskStatusFailure
		if success {
			task.Status = model.TaskStatusSuccess
		}
		task.Progress = "100%"
		task.Data = moonPublicTaskData(task)
	}
	settled, err := model.SettleMoonTaskQuota(task, actualQuota, success)
	if err != nil {
		return err
	}
	*task = *settled
	if task.SubmissionLogRecordedAt != nil {
		return nil
	}
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["is_task"] = true
	attachTaskNodeAdminInfo(other, task)
	key := "moon:" + task.TaskID
	if task.Status == model.TaskStatusSuccess {
		content := "Moon video completed"
		if task.PrivateData.CangyuanVideo {
			content = "Video completed"
		}
		path := "/v1/videos/"
		if task.IsMusicTask() {
			content = "Audio task completed"
			path = "/v1/music/"
			other["billing_path"] = "music_task"
		}
		c, _ := gin.CreateTestContext(nil)
		c.Request, _ = http.NewRequestWithContext(ctx, http.MethodGet, path+task.TaskID, nil)
		if err := model.RecordConsumeLogWithError(c, task.UserId, model.RecordConsumeLogParams{SubmissionKey: key, ChannelId: task.ChannelId, ModelName: taskModelName(task), Quota: task.Quota, TokenId: task.PrivateData.TokenId, Group: task.Group, Content: content, CompletionTokens: task.PrivateData.MoonTotalTokens, Other: other}); err != nil {
			return err
		}
	} else {
		log := &model.Log{SubmissionKey: &key, UserId: task.UserId, CreatedAt: time.Now().Unix(), Type: model.LogTypeRefund, Quota: task.MoonReservedQuota, Content: task.FailReason, ChannelId: task.ChannelId, TokenId: task.PrivateData.TokenId, ModelName: taskModelName(task), Group: task.Group, Other: common.MapToJsonStr(other), RequestId: common.NewRequestId()}
		if err := model.LOG_DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "submission_key"}}, DoNothing: true}).Create(log).Error; err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	state := model.TaskSubmissionBillingFinalized
	if err := model.DB.Model(&model.Task{}).Where("id = ? AND moon_settled_at IS NOT NULL AND submission_log_recorded_at IS NULL", task.ID).Updates(map[string]any{"submission_log_recorded_at": now, "submission_billing_finalized_at": now, "submission_billing_state": state}).Error; err != nil {
		return err
	}
	task.SubmissionLogRecordedAt = &now
	task.SubmissionBillingState = &state
	return nil
}
