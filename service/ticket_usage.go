package service

import (
	"context"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const maxTicketUsageReferences = 5

// ListTicketUsageReferences presents the user's recent consumption requests or
// a specific request ID. Only fields useful for reviewing a charge are returned.
func ListTicketUsageReferences(ctx context.Context, userID int, requestID string) ([]model.TicketUsageReference, error) {
	if userID <= 0 {
		return nil, ErrTicketNotFound
	}
	requestID = strings.TrimSpace(requestID)
	if len(requestID) > 64 {
		return nil, errors.New("invalid request id")
	}
	query := model.LOG_DB.WithContext(ctx).Model(&model.Log{}).
		Where("user_id = ? AND type = ? AND request_id <> ?", userID, model.LogTypeConsume, "")
	if requestID != "" {
		query = query.Where("request_id = ?", requestID)
	} else {
		query = query.Where("created_at >= ?", common.GetTimestamp()-7*86400)
	}
	records := make([]model.TicketUsageReference, 0)
	err := query.Select("request_id, MAX(created_at) AS created_at, MAX(model_name) AS model_name, SUM(quota) AS quota, SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens").
		Group("request_id").Order("created_at DESC, request_id DESC").Limit(20).Scan(&records).Error
	return records, err
}

func getTicketUsageReferences(ctx context.Context, userID int, requestIDs []string) ([]model.TicketUsageReference, error) {
	if len(requestIDs) > maxTicketUsageReferences {
		return nil, errors.New("too many related usage records")
	}
	seen := make(map[string]bool, len(requestIDs))
	records := make([]model.TicketUsageReference, 0, len(requestIDs))
	for _, requestID := range requestIDs {
		requestID = strings.TrimSpace(requestID)
		if requestID == "" || seen[requestID] {
			return nil, errors.New("invalid related usage request id")
		}
		seen[requestID] = true
		matches, err := ListTicketUsageReferences(ctx, userID, requestID)
		if err != nil {
			return nil, err
		}
		if len(matches) != 1 {
			return nil, errors.New("related usage record is unavailable")
		}
		records = append(records, matches[0])
	}
	return records, nil
}
