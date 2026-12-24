package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrDeferredTaskBalanceRequired = errors.New("deferred_task_balance_required")

// SettleDeferredTaskQuota applies the terminal quota and usage counters in one
// transaction. The task row is the durable idempotency boundary. A retry after
// a process restart sees the recorded usage marker and does not adjust funding
// a second time.
func SettleDeferredTaskQuota(candidate *Task, actualQuota int, success bool) (*Task, error) {
	if candidate == nil || actualQuota < 0 {
		return nil, errors.New("invalid deferred task settlement")
	}
	if common.BatchUpdateEnabled {
		return nil, errors.New("deferred task billing requires batch quota updates to be disabled")
	}

	var task Task
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", candidate.ID).First(&task).Error; err != nil {
			return err
		}

		if task.SubmissionBillingState != nil &&
			*task.SubmissionBillingState == TaskSubmissionBillingFinalized {
			return nil
		}
		if task.SubmissionBillingState == nil ||
			(*task.SubmissionBillingState != TaskSubmissionBillingPending &&
				*task.SubmissionBillingState != TaskSubmissionBillingFinalizing) {
			return errors.New("deferred task billing is not pending")
		}
		if task.SubmissionStage == nil || *task.SubmissionStage != TaskSubmissionStageCompleted {
			return errors.New("deferred task submission is not completed")
		}
		if task.PrivateData.BillingContext == nil ||
			!task.PrivateData.BillingContext.DeferUntilCompletion {
			return errors.New("task does not use deferred billing")
		}
		if task.SubmissionUsageRecordedAt != nil {
			return nil
		}
		if !success {
			actualQuota = 0
		}

		delta := actualQuota - task.Quota
		if err := adjustDeferredTaskFunding(tx, &task, delta); err != nil {
			return err
		}
		if err := adjustDeferredTaskToken(tx, &task, delta); err != nil {
			return err
		}

		now := time.Now().Unix()
		if success {
			userUpdate := tx.Model(&User{}).
				Where("id = ?", task.UserId).
				Updates(map[string]any{
					"used_quota":    gorm.Expr("used_quota + ?", actualQuota),
					"request_count": gorm.Expr("request_count + ?", 1),
				})
			if userUpdate.Error != nil {
				return userUpdate.Error
			}
			if userUpdate.RowsAffected != 1 {
				return errors.New("deferred task usage user is missing")
			}

			var channel Channel
			if err := tx.Select("id").Where("id = ?", task.ChannelId).First(&channel).Error; err != nil {
				return err
			}
			if err := tx.Model(&Channel{}).
				Where("id = ?", task.ChannelId).
				Update("used_quota", gorm.Expr("used_quota + ?", actualQuota)).Error; err != nil {
				return err
			}
		}

		state := TaskSubmissionBillingFinalizing
		task.Quota = actualQuota
		task.SubmissionBillingState = &state
		task.SubmissionUsageRecordedAt = &now
		result := tx.Model(&Task{}).
			Where("id = ? AND submission_usage_recorded_at IS NULL", task.ID).
			Updates(map[string]any{
				"quota":                        actualQuota,
				"private_data":                 task.PrivateData,
				"submission_billing_state":     state,
				"submission_usage_recorded_at": now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("deferred task usage was recorded concurrently")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = InvalidateUserCache(task.UserId)
	_ = InvalidateUserTokensCache(task.UserId)
	return &task, nil
}

func MarkDeferredTaskBillingFinalized(taskID int64) error {
	now := time.Now().Unix()
	result := DB.Model(&Task{}).
		Where("id = ? AND submission_billing_state = ? AND submission_usage_recorded_at IS NOT NULL",
			taskID, TaskSubmissionBillingFinalizing).
		Updates(map[string]any{
			"submission_billing_state":        TaskSubmissionBillingFinalized,
			"submission_log_recorded_at":      now,
			"submission_billing_finalized_at": now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}

	var task Task
	if err := DB.Select("submission_billing_state", "submission_log_recorded_at").
		Where("id = ?", taskID).First(&task).Error; err != nil {
		return err
	}
	if task.SubmissionBillingState != nil &&
		*task.SubmissionBillingState == TaskSubmissionBillingFinalized &&
		task.SubmissionLogRecordedAt != nil {
		return nil
	}
	return errors.New("deferred task billing is not finalizing")
}

func adjustDeferredTaskFunding(tx *gorm.DB, task *Task, delta int) error {
	if delta == 0 {
		return nil
	}
	if task.PrivateData.BillingSource == "subscription" {
		var subscription UserSubscription
		if err := lockForUpdate(tx).
			Where("id = ? AND user_id = ?", task.PrivateData.SubscriptionId, task.UserId).
			First(&subscription).Error; err != nil {
			return err
		}
		used := subscription.AmountUsed + int64(delta)
		if used < 0 {
			used = 0
		}
		if subscription.AmountTotal > 0 && used > subscription.AmountTotal {
			return ErrDeferredTaskBalanceRequired
		}
		return tx.Model(&subscription).Update("amount_used", used).Error
	}

	query := tx.Model(&User{}).Where("id = ?", task.UserId)
	if delta > 0 {
		query = query.Where("quota >= ?", delta)
	}
	result := query.Update("quota", gorm.Expr("quota - ?", delta))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDeferredTaskBalanceRequired
	}
	return nil
}

func adjustDeferredTaskToken(tx *gorm.DB, task *Task, delta int) error {
	if delta == 0 || task.PrivateData.TokenId <= 0 {
		return nil
	}

	var token Token
	if err := lockForUpdate(tx.Unscoped()).
		Where("id = ? AND user_id = ?", task.PrivateData.TokenId, task.UserId).
		First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if delta > 0 && !token.UnlimitedQuota && token.RemainQuota < delta {
		return ErrDeferredTaskBalanceRequired
	}
	return tx.Unscoped().
		Model(&Token{}).
		Where("id = ?", token.Id).
		Updates(map[string]any{
			"remain_quota":  gorm.Expr("remain_quota - ?", delta),
			"used_quota":    gorm.Expr("used_quota + ?", delta),
			"accessed_time": common.GetTimestamp(),
		}).Error
}
