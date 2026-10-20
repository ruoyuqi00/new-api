package model

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PromptRoutingUsage stores rule preference counts separately from consumption
// logs. Neither a new conversation nor routine log cleanup resets this budget.
type PromptRoutingUsage struct {
	ID          int    `gorm:"primaryKey"`
	OwnerUserID int    `gorm:"not null;uniqueIndex:uidx_prompt_routing_usage,priority:1"`
	RuleID      string `gorm:"size:64;not null;uniqueIndex:uidx_prompt_routing_usage,priority:2"`
	SubjectHash string `gorm:"size:64;not null;uniqueIndex:uidx_prompt_routing_usage,priority:3"`
	Used        int64  `gorm:"not null"`
}

func AcquirePromptRoutingUsage(ownerUserID int, ruleID, subjectHash string, maximum int) (bool, error) {
	if ownerUserID <= 0 || ruleID == "" || len(ruleID) > 64 || subjectHash == "" || len(subjectHash) > 64 || maximum < 1 || maximum > 1000000 {
		return false, fmt.Errorf("invalid prompt routing usage scope or maximum")
	}
	if strings.ContainsFunc(ruleID, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') }) {
		return false, fmt.Errorf("prompt routing usage requires a lowercase rule ID")
	}
	usage := PromptRoutingUsage{OwnerUserID: ownerUserID, RuleID: ruleID, SubjectHash: subjectHash}
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_user_id"}, {Name: "rule_id"}, {Name: "subject_hash"}},
		DoNothing: true,
	}).Create(&usage).Error; err != nil {
		return false, err
	}
	result := DB.Model(&PromptRoutingUsage{}).
		Where("owner_user_id = ? AND rule_id = ? AND subject_hash = ? AND used < ?", ownerUserID, ruleID, subjectHash, maximum).
		UpdateColumn("used", gorm.Expr("used + ?", 1))
	return result.RowsAffected == 1, result.Error
}

func ReleasePromptRoutingUsage(ownerUserID int, ruleID, subjectHash string) error {
	return DB.Model(&PromptRoutingUsage{}).
		Where("owner_user_id = ? AND rule_id = ? AND subject_hash = ? AND used > ?", ownerUserID, ruleID, subjectHash, 0).
		UpdateColumn("used", gorm.Expr("used - ?", 1)).Error
}
