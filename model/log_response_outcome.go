package model

import "gorm.io/gorm"

// LogTypeIncompleteFilter selects abnormal consumption records without changing
// their stored type, quota, or accounting semantics.
const LogTypeIncompleteFilter = -1

func applyIncompleteResponseLogFilter(tx *gorm.DB) (*gorm.DB, error) {
	condition, incomplete, err := buildLogLikeCondition("logs.other", `%"response_status":"incomplete"%`)
	if err != nil {
		return nil, err
	}
	_, failed, err := buildLogLikeCondition("logs.other", `%"response_status":"failed"%`)
	if err != nil {
		return nil, err
	}
	return tx.Where("logs.type = ?", LogTypeConsume).Where("("+condition+" OR "+condition+")", incomplete, failed), nil
}
