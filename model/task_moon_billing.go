package model

import (
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrMoonSettlementBalanceRequired = errors.New("settlement_balance_required")
var ErrMoonBatchBillingUnsupported = errors.New("Moon video billing requires batch quota updates to be disabled")

// ReserveMoonTaskQuota commits the reservation and its durable task marker in
// one transaction. Deferred legacy quota batches must be disabled.
func ReserveMoonTaskQuota(submissionKey string, quota int, preference string, playground bool) (*Task, error) {
	if common.BatchUpdateEnabled {
		return nil, ErrMoonBatchBillingUnsupported
	}
	if quota < 0 {
		return nil, errors.New("negative Moon reservation")
	}
	var task Task
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("submission_key = ? AND lifecycle = ?", submissionKey, TaskLifecycleMoonV1).First(&task).Error; err != nil {
			return err
		}
		if task.MoonReservedAt != nil {
			if task.MoonSettledAt != nil || task.Quota != quota {
				return errors.New("Moon reservation is already closed or changed")
			}
			return nil
		}
		if strings.HasPrefix(strings.ToLower(task.Properties.OriginModelName), "seedance") {
			var pending int64
			if err := tx.Model(&Task{}).Where("user_id = ? AND lifecycle = ? AND moon_settled_at IS NULL AND fail_reason = ?", task.UserId, TaskLifecycleMoonV1, ErrMoonSettlementBalanceRequired.Error()).Count(&pending).Error; err != nil {
				return err
			}
			if pending > 0 {
				return ErrMoonSettlementBalanceRequired
			}
		}
		if task.MoonSettledAt != nil || task.SubmissionStage == nil || *task.SubmissionStage != TaskSubmissionStagePreWrite {
			return errors.New("Moon task is no longer reservable")
		}
		now := time.Now().Unix()
		claim := tx.Model(&Task{}).Where("id = ? AND moon_reserved_at IS NULL AND moon_settled_at IS NULL", task.ID).Update("moon_reserved_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return errors.New("Moon reservation was claimed concurrently")
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", task.UserId).First(&user).Error; err != nil {
			return err
		}
		task.PrivateData.BillingSource = "wallet"
		task.PrivateData.SubscriptionId = 0
		if playground {
			task.PrivateData.TokenId = 0
		}
		if task.PrivateData.TokenId > 0 {
			var token Token
			if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", task.PrivateData.TokenId, task.UserId).First(&token).Error; err != nil {
				return err
			}
		}
		var subs []UserSubscription
		if quota > 0 && preference != "wallet_only" {
			if err := lockForUpdate(tx).Where("user_id = ? AND status = ? AND end_time > ?", task.UserId, "active", now).Order("end_time asc, id asc").Find(&subs).Error; err != nil {
				return err
			}
		}
		useWallet := preference == "wallet_only" || (preference == "wallet_first" && user.Quota >= quota)
		if !useWallet && quota > 0 {
			for _, candidate := range subs {
				sub := candidate
				plan, err := getSubscriptionPlanByIdTx(tx, sub.PlanId)
				if err != nil {
					return err
				}
				if err := maybeResetUserSubscriptionWithPlanTx(tx, &sub, plan, now); err != nil {
					return err
				}
				if sub.AmountTotal > 0 && sub.AmountTotal-sub.AmountUsed < int64(quota) {
					continue
				}
				task.PrivateData.BillingSource = "subscription"
				task.PrivateData.SubscriptionId = sub.Id
				resetTime := sub.LastResetTime
				task.PrivateData.MoonSubscriptionResetTime = &resetTime
				break
			}
			if task.PrivateData.SubscriptionId == 0 {
				if preference == "subscription_only" {
					return ErrMoonSettlementBalanceRequired
				}
				if preference != "wallet_first" && len(subs) > 0 {
					allowWallet := false
					for _, sub := range subs {
						allowWallet = allowWallet || sub.AllowWalletOverflow
					}
					if !allowWallet {
						return ErrMoonSettlementBalanceRequired
					}
				}
			}
		}
		if err := adjustMoonTaskFunding(tx, &task, quota); err != nil {
			return err
		}
		if err := adjustMoonTaskToken(tx, &task, quota); err != nil {
			return err
		}
		task.Quota = quota
		task.MoonReservedQuota = quota
		task.MoonReservedAt = &now
		return tx.Model(&Task{}).Where("id = ?", task.ID).Updates(map[string]any{"private_data": task.PrivateData, "quota": quota, "moon_reserved_quota": quota}).Error
	})
	if err != nil {
		return nil, err
	}
	_ = InvalidateUserCache(task.UserId)
	_ = InvalidateUserTokensCache(task.UserId)
	return &task, nil
}

// SettleMoonTaskQuota atomically applies the final funding delta, token delta,
// usage counters, and terminal marker. Logs are replayed separately by key.
func SettleMoonTaskQuota(candidate *Task, actualQuota int, success bool) (*Task, error) {
	if candidate == nil || actualQuota < 0 {
		return nil, errors.New("invalid Moon settlement")
	}
	var task Task
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ? AND lifecycle = ?", candidate.ID, TaskLifecycleMoonV1).First(&task).Error; err != nil {
			return err
		}
		if task.MoonSettledAt != nil {
			return nil
		}
		if task.MoonReservedAt == nil {
			return errors.New("Moon reservation is not committed")
		}
		if !success && candidate.SubmissionStage != nil && (*candidate.SubmissionStage == TaskSubmissionStagePreWrite || *candidate.SubmissionStage == TaskSubmissionStageRejected) {
			if task.SubmissionStage == nil || *task.SubmissionStage != *candidate.SubmissionStage {
				return errors.New("Moon submission stage changed before refund")
			}
		}
		var user User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", task.UserId).First(&user).Error; err != nil {
			return err
		}
		now := time.Now().Unix()
		claim := tx.Model(&Task{}).Where("id = ? AND moon_settled_at IS NULL", task.ID).Update("moon_settled_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return errors.New("Moon settlement was claimed concurrently")
		}
		if !success {
			actualQuota = 0
		}
		delta := actualQuota - task.Quota
		if delta > 0 && common.BatchUpdateEnabled {
			return ErrMoonBatchBillingUnsupported
		}
		if err := adjustMoonTaskFunding(tx, &task, delta); err != nil {
			return err
		}
		if err := adjustMoonTaskToken(tx, &task, delta); err != nil {
			return err
		}
		state := TaskSubmissionBillingFinalizing
		task.SubmissionBillingState = &state
		task.MoonSettledAt = &now
		task.Quota = actualQuota
		task.Status = TaskStatusFailure
		if success {
			task.Status = TaskStatusSuccess
			result := tx.Model(&User{}).Where("id = ?", task.UserId).Updates(map[string]any{"used_quota": gorm.Expr("used_quota + ?", actualQuota), "request_count": gorm.Expr("request_count + ?", 1)})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("Moon usage user is missing")
			}
			var channel Channel
			if err := tx.Select("id").Where("id = ?", task.ChannelId).First(&channel).Error; err != nil {
				return err
			}
			if err := tx.Model(&Channel{}).Where("id = ?", task.ChannelId).Update("used_quota", gorm.Expr("used_quota + ?", actualQuota)).Error; err != nil {
				return err
			}
			task.SubmissionUsageRecordedAt = &now
		}
		task.Progress = "100%"
		task.FinishTime = now
		task.FailReason = candidate.FailReason
		if success {
			task.FailReason = ""
		}
		task.Data = candidate.Data
		task.PrivateData.ResultURL = candidate.PrivateData.ResultURL
		task.PrivateData.VideoOutput = candidate.PrivateData.VideoOutput
		task.PrivateData.MusicAssets = candidate.PrivateData.MusicAssets
		task.PrivateData.MoonResultAvailable = task.PrivateData.MoonResultAvailable || candidate.PrivateData.MoonResultAvailable
		task.PrivateData.MoonTotalTokens = candidate.PrivateData.MoonTotalTokens
		task.PrivateData.CangyuanFinalQuota = candidate.PrivateData.CangyuanFinalQuota
		return tx.Model(&Task{}).Where("id = ?", task.ID).Updates(map[string]any{
			"quota": task.Quota, "status": task.Status, "progress": task.Progress, "finish_time": now, "fail_reason": task.FailReason, "data": task.Data, "private_data": task.PrivateData,
			"submission_billing_state": state, "submission_usage_recorded_at": task.SubmissionUsageRecordedAt,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	_ = InvalidateUserCache(task.UserId)
	_ = InvalidateUserTokensCache(task.UserId)
	return &task, nil
}

func adjustMoonTaskFunding(tx *gorm.DB, task *Task, delta int) error {
	if delta == 0 {
		return nil
	}
	if task.PrivateData.BillingSource == "subscription" {
		var sub UserSubscription
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", task.PrivateData.SubscriptionId, task.UserId).First(&sub).Error; err != nil {
			return err
		}
		used := sub.AmountUsed + int64(delta)
		if delta < 0 && task.PrivateData.MoonSubscriptionResetTime != nil && *task.PrivateData.MoonSubscriptionResetTime != sub.LastResetTime {
			return nil
		}
		if used < 0 {
			used = 0
		}
		if sub.AmountTotal > 0 && used > sub.AmountTotal {
			return ErrMoonSettlementBalanceRequired
		}
		return tx.Model(&sub).Update("amount_used", used).Error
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
		return ErrMoonSettlementBalanceRequired
	}
	return nil
}

func adjustMoonTaskToken(tx *gorm.DB, task *Task, delta int) error {
	if delta == 0 || task.PrivateData.TokenId <= 0 {
		return nil
	}
	var token Token
	if err := lockForUpdate(tx.Unscoped()).Where("id = ? AND user_id = ?", task.PrivateData.TokenId, task.UserId).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if delta > 0 && !token.UnlimitedQuota && token.RemainQuota < delta {
		return ErrMoonSettlementBalanceRequired
	}
	return tx.Unscoped().Model(&Token{}).Where("id = ?", token.Id).Updates(map[string]any{"remain_quota": gorm.Expr("remain_quota - ?", delta), "used_quota": gorm.Expr("used_quota + ?", delta), "accessed_time": common.GetTimestamp()}).Error
}

func HasMoonTaskPollingWork() bool {
	var count int64
	return DB.Model(&Task{}).Where("lifecycle = ? AND moon_reserved_at IS NOT NULL", TaskLifecycleMoonV1).
		Where("moon_settled_at IS NULL OR submission_log_recorded_at IS NULL").Limit(1).Count(&count).Error == nil && count > 0
}

func GetMoonTasksForPolling(limit int) ([]*Task, error) {
	if limit <= 0 {
		limit = 100
	}
	var tasks []*Task
	err := DB.Where("lifecycle = ? AND moon_reserved_at IS NOT NULL", TaskLifecycleMoonV1).
		Where("moon_settled_at IS NULL OR submission_log_recorded_at IS NULL").
		Where("moon_next_poll_at IS NULL OR moon_next_poll_at <= ?", time.Now().Unix()).
		Order("moon_next_poll_at asc, id asc").Limit(limit).Find(&tasks).Error
	return tasks, err
}
