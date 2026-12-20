package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrTicketNotFound = errors.New("ticket not found")
	ErrTicketClosed   = errors.New("ticket is closed")
)

type CreateTicketInput struct {
	Subject         string
	Category        string
	Priority        string
	Body            string
	UsageRequestIDs []string
}

type TicketListFilter struct {
	Status   string
	Category string
	Priority string
	Keyword  string
	Page     int
	PageSize int
}

type TicketDetail struct {
	Ticket       model.Ticket
	Username     string
	Messages     []model.TicketMessage
	Attachments  []model.TicketAttachment
	RelatedUsage []model.TicketUsageReference
}

type TicketListRow struct {
	model.Ticket `gorm:"embedded"`
	Username     string
}

func CreateTicket(ctx context.Context, userID int, input CreateTicketInput) (*model.Ticket, error) {
	if userID <= 0 {
		return nil, errors.New("ticket user is required")
	}
	category := strings.TrimSpace(input.Category)
	if category == "" {
		category = model.TicketCategoryGeneral
	}
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = model.TicketPriorityNormal
	}
	now := common.GetTimestamp()
	ticket := &model.Ticket{
		UserID:         userID,
		Subject:        strings.TrimSpace(input.Subject),
		Category:       category,
		Status:         model.TicketStatusOpen,
		Priority:       priority,
		MessageCount:   1,
		UnreadForAdmin: 1,
		CreatedAt:      now,
		UpdatedAt:      now,
		LastMessageAt:  now,
	}
	message := &model.TicketMessage{
		AuthorID:   userID,
		AuthorRole: model.TicketAuthorRoleUser,
		Body:       strings.TrimSpace(input.Body),
		CreatedAt:  now,
	}
	if err := ticket.Validate(); err != nil {
		return nil, err
	}
	if err := message.Validate(); err != nil {
		return nil, err
	}
	if len(input.UsageRequestIDs) > 0 {
		records, err := getTicketUsageReferences(ctx, userID, input.UsageRequestIDs)
		if err != nil {
			return nil, err
		}
		data, err := common.Marshal(records)
		if err != nil {
			return nil, err
		}
		ticket.RelatedUsage = string(data)
	}
	if err := model.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(ticket).Error; err != nil {
			return err
		}
		message.TicketID = ticket.ID
		return tx.Create(message).Error
	}); err != nil {
		return nil, err
	}
	return ticket, nil
}

func ListTickets(ctx context.Context, userID int, isAdmin bool, filter TicketListFilter) ([]TicketListRow, int64, error) {
	if !isAdmin && userID <= 0 {
		return nil, 0, ErrTicketNotFound
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	query := model.DB.WithContext(ctx).Model(&model.Ticket{})
	if !isAdmin {
		query = query.Where("user_id = ?", userID)
	}
	if value := strings.TrimSpace(filter.Status); isAdmin && value == "awaiting_admin" {
		query = query.Where("status IN ?", []string{model.TicketStatusOpen, model.TicketStatusPendingAdmin})
	} else if !isAdmin && value == "unread" {
		query = query.Where("unread_for_user > ?", 0)
	} else if value != "" {
		query = query.Where("status = ?", value)
	}
	if value := strings.TrimSpace(filter.Category); value != "" {
		query = query.Where("category = ?", value)
	}
	if value := strings.TrimSpace(filter.Priority); value != "" {
		query = query.Where("priority = ?", value)
	}
	if value := strings.TrimSpace(filter.Keyword); value != "" {
		keyword := "%" + value + "%"
		id, numericErr := strconv.ParseInt(strings.TrimPrefix(value, "#"), 10, 64)
		if isAdmin {
			users := model.DB.WithContext(ctx).Unscoped().Model(&model.User{}).Select("id").Where("username LIKE ?", keyword)
			if numericErr == nil && id > 0 {
				query = query.Where("(subject LIKE ? OR id = ? OR user_id = ? OR user_id IN (?))", keyword, id, id, users)
			} else {
				query = query.Where("(subject LIKE ? OR user_id IN (?))", keyword, users)
			}
		} else if numericErr == nil && id > 0 {
			query = query.Where("(subject LIKE ? OR id = ?)", keyword, id)
		} else {
			query = query.Where("subject LIKE ?", keyword)
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]TicketListRow, 0)
	// Use a separate username lookup for the current page so all existing
	// filters and the total count continue to operate on tickets only.
	err := query.Select("tickets.*").Order("last_message_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	if err != nil || !isAdmin || len(items) == 0 {
		return items, total, err
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.UserID)
	}
	var users []model.User
	if err := model.DB.WithContext(ctx).Unscoped().Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, 0, err
	}
	names := make(map[int]string, len(users))
	for _, user := range users {
		names[user.Id] = user.Username
	}
	for i := range items {
		items[i].Username = names[items[i].UserID]
	}
	return items, total, err
}

func GetTicketDetail(ctx context.Context, ticketID int64, userID int, isAdmin bool) (*TicketDetail, error) {
	if ticketID <= 0 {
		return nil, ErrTicketNotFound
	}
	var detail TicketDetail
	err := model.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Where("id = ?", ticketID)
		if !isAdmin {
			query = query.Where("user_id = ?", userID)
		}
		if err := query.First(&detail.Ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTicketNotFound
			}
			return err
		}
		if err := tx.Where("ticket_id = ?", ticketID).Order("created_at ASC, id ASC").Find(&detail.Messages).Error; err != nil {
			return err
		}
		if err := tx.Where("ticket_id = ?", ticketID).Order("id ASC").Find(&detail.Attachments).Error; err != nil {
			return err
		}
		if isAdmin {
			if err := tx.Unscoped().Model(&model.User{}).Select("username").Where("id = ?", detail.Ticket.UserID).Scan(&detail.Username).Error; err != nil {
				return err
			}
		}
		updates := map[string]interface{}{}
		if isAdmin {
			updates["unread_for_admin"] = 0
		} else {
			updates["unread_for_user"] = 0
		}
		// A reply arriving after this snapshot must remain unread.
		return tx.Model(&model.Ticket{}).Where("id = ? AND message_count = ?", ticketID, detail.Ticket.MessageCount).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	if detail.Ticket.RelatedUsage != "" {
		if err := common.UnmarshalJsonStr(detail.Ticket.RelatedUsage, &detail.RelatedUsage); err != nil {
			common.SysLog("invalid stored ticket usage reference")
		}
	}
	return &detail, nil
}

func AddTicketMessage(ctx context.Context, ticketID int64, authorID int, authorRole string, body string) (*model.TicketMessage, error) {
	message := &model.TicketMessage{TicketID: ticketID, AuthorID: authorID, AuthorRole: authorRole, Body: strings.TrimSpace(body), CreatedAt: common.GetTimestamp()}
	if err := message.Validate(); err != nil {
		return nil, err
	}
	if authorRole != model.TicketAuthorRoleAdmin && authorRole != model.TicketAuthorRoleUser {
		return nil, fmt.Errorf("invalid ticket author role")
	}
	err := model.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ticket model.Ticket
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", ticketID)
		if authorRole == model.TicketAuthorRoleUser {
			query = query.Where("user_id = ?", authorID)
		}
		if err := query.First(&ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTicketNotFound
			}
			return err
		}
		if ticket.Status == model.TicketStatusClosed {
			return ErrTicketClosed
		}
		if err := tx.Create(message).Error; err != nil {
			return err
		}
		updates := map[string]interface{}{
			"status":          model.TicketStatusPendingAdmin,
			"message_count":   gorm.Expr("message_count + ?", 1),
			"last_message_at": message.CreatedAt,
			"updated_at":      message.CreatedAt,
		}
		if authorRole == model.TicketAuthorRoleAdmin {
			updates["status"] = model.TicketStatusPendingUser
			updates["unread_for_user"] = gorm.Expr("unread_for_user + ?", 1)
		} else {
			updates["unread_for_admin"] = gorm.Expr("unread_for_admin + ?", 1)
		}
		return tx.Model(&model.Ticket{}).Where("id = ?", ticketID).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	return message, nil
}

func UpdateTicketState(ctx context.Context, ticketID int64, actorRole string, status *string, priority *string) (*model.Ticket, error) {
	if actorRole != model.TicketAuthorRoleAdmin {
		return nil, errors.New("only administrators can update ticket state")
	}
	if status == nil && priority == nil {
		return nil, errors.New("ticket update is empty")
	}
	updates := map[string]interface{}{"updated_at": common.GetTimestamp()}
	if status != nil {
		if !validTicketStatusValue(*status) {
			return nil, fmt.Errorf("invalid ticket status %q", *status)
		}
		updates["status"] = *status
	}
	if priority != nil {
		if !validTicketPriorityValue(*priority) {
			return nil, fmt.Errorf("invalid ticket priority %q", *priority)
		}
		updates["priority"] = *priority
	}
	var ticket model.Ticket
	err := model.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", ticketID).First(&ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTicketNotFound
			}
			return err
		}
		if err := tx.Model(&model.Ticket{}).Where("id = ?", ticketID).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", ticketID).First(&ticket).Error
	})
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

func validTicketStatusValue(value string) bool {
	switch value {
	case model.TicketStatusOpen, model.TicketStatusPendingUser, model.TicketStatusPendingAdmin, model.TicketStatusClosed:
		return true
	default:
		return false
	}
}

func validTicketPriorityValue(value string) bool {
	switch value {
	case model.TicketPriorityNormal, model.TicketPriorityHigh, model.TicketPriorityUrgent:
		return true
	default:
		return false
	}
}
