package service

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type QualityMonitorGroupRemoval struct {
	UpdatedPlans   int   `json:"updated_plans"`
	DeletedResults int64 `json:"deleted_results"`
}

// Retire only monitoring targets, never the gateway's business group. The
// active-key reservation shares admission with paid probe tasks and is removed
// in the same transaction, so neither a scheduler nor a manual run can start
// while configuration and optional history cleanup are being committed.
func RemoveQualityMonitorGroup(group string, clearHistory bool) (QualityMonitorGroupRemoval, error) {
	result := QualityMonitorGroupRemoval{}
	if strings.TrimSpace(group) == "" || len(group) > 191 {
		return result, errors.New("invalid monitor group")
	}
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		key := model.SystemTaskTypeQualityMonitor
		id, err := model.GenerateSystemTaskID()
		if err != nil {
			return err
		}
		guard := model.SystemTask{TaskID: id, Type: key, Status: model.SystemTaskStatusPending, ActiveKey: &key}
		reserved := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&guard)
		if reserved.Error != nil {
			return reserved.Error
		}
		if reserved.RowsAffected != 1 {
			return ErrQualityMonitorBusy
		}
		var active int64
		if err := tx.Model(&model.SystemTask{}).Where("type = ? AND task_id <> ? AND status IN ?", key, id, []model.SystemTaskStatus{model.SystemTaskStatusPending, model.SystemTaskStatusRunning}).Count(&active).Error; err != nil {
			return err
		}
		if active > 0 {
			return ErrQualityMonitorBusy
		}
		var plans []model.QualityMonitorPlan
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Order("id").Find(&plans).Error; err != nil {
			return err
		}
		for _, plan := range plans {
			groups := make([]string, 0, len(plan.Groups))
			for _, name := range plan.Groups {
				if name != group {
					groups = append(groups, name)
				}
			}
			if len(groups) == len(plan.Groups) {
				continue
			}
			encoded, err := common.Marshal(groups)
			if err != nil {
				return err
			}
			updates := map[string]any{"groups_json": string(encoded), "updated_at": common.GetTimestamp()}
			if len(groups) == 0 {
				updates["enabled"], updates["next_run_at"] = false, 0
			}
			if err := tx.Model(&model.QualityMonitorPlan{}).Where("id = ?", plan.ID).Updates(updates).Error; err != nil {
				return err
			}
			result.UpdatedPlans++
		}
		if clearHistory {
			deleted := tx.Where(map[string]any{"group": group}).Delete(&model.QualityMonitorResult{})
			if deleted.Error != nil {
				return deleted.Error
			}
			result.DeletedResults = deleted.RowsAffected
		}
		return tx.Where("task_id = ?", id).Delete(&model.SystemTask{}).Error
	})
	if err != nil {
		return QualityMonitorGroupRemoval{}, err
	}
	return result, nil
}
