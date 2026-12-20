package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTicketServiceTestDB(t *testing.T) {
	t.Helper()
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:ticket_service_%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Ticket{}, &model.TicketMessage{}, &model.TicketAttachment{}))
	model.DB = db
	t.Cleanup(func() { model.DB = previousDB })
}

func TestCreateTicketCreatesFirstMessageAtomically(t *testing.T) {
	setupTicketServiceTestDB(t)
	ticket, err := CreateTicket(context.Background(), 7, CreateTicketInput{
		Subject:  "Login failure",
		Category: model.TicketCategoryGeneral,
		Priority: model.TicketPriorityNormal,
		Body:     "The sign-in page returns an error.",
	})
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, 7, ticket.UserID)
	assert.Equal(t, model.TicketStatusOpen, ticket.Status)
	assert.Equal(t, 1, ticket.MessageCount)
	assert.Equal(t, 1, ticket.UnreadForAdmin)

	var messages []model.TicketMessage
	require.NoError(t, model.DB.Where("ticket_id = ?", ticket.ID).Find(&messages).Error)
	require.Len(t, messages, 1)
	assert.Equal(t, model.TicketAuthorRoleUser, messages[0].AuthorRole)
}

func TestTicketConversationTransitionsAndClosedReplyConflict(t *testing.T) {
	setupTicketServiceTestDB(t)
	ticket, err := CreateTicket(context.Background(), 7, CreateTicketInput{
		Subject: "Refund question", Category: model.TicketCategoryRefund, Priority: model.TicketPriorityHigh, Body: "I need a manual refund review.",
	})
	require.NoError(t, err)

	adminMessage, err := AddTicketMessage(context.Background(), ticket.ID, 1, model.TicketAuthorRoleAdmin, "Please send the order number.")
	require.NoError(t, err)
	assert.Equal(t, model.TicketAuthorRoleAdmin, adminMessage.AuthorRole)
	detail, err := GetTicketDetail(context.Background(), ticket.ID, 7, false)
	require.NoError(t, err)
	assert.Equal(t, model.TicketStatusPendingUser, detail.Ticket.Status)
	assert.Equal(t, 2, detail.Ticket.MessageCount)

	_, err = AddTicketMessage(context.Background(), ticket.ID, 7, model.TicketAuthorRoleUser, "Order number is 123.")
	require.NoError(t, err)
	detail, err = GetTicketDetail(context.Background(), ticket.ID, 7, false)
	require.NoError(t, err)
	assert.Equal(t, model.TicketStatusPendingAdmin, detail.Ticket.Status)

	_, err = UpdateTicketState(context.Background(), ticket.ID, model.TicketAuthorRoleAdmin, stringPtr(model.TicketStatusClosed), nil)
	require.NoError(t, err)
	_, err = AddTicketMessage(context.Background(), ticket.ID, 7, model.TicketAuthorRoleUser, "Another message")
	assert.ErrorIs(t, err, ErrTicketClosed)
	_, err = AddTicketMessage(context.Background(), ticket.ID, 1, model.TicketAuthorRoleAdmin, "Another reply")
	assert.ErrorIs(t, err, ErrTicketClosed)

	updated, err := UpdateTicketState(context.Background(), ticket.ID, model.TicketAuthorRoleAdmin, stringPtr(model.TicketStatusPendingAdmin), nil)
	require.NoError(t, err)
	assert.Equal(t, model.TicketStatusPendingAdmin, updated.Status)
}

func TestTicketReadsEnforceOwnershipAndAllowAdmin(t *testing.T) {
	setupTicketServiceTestDB(t)
	ticket, err := CreateTicket(context.Background(), 7, CreateTicketInput{
		Subject: "Private", Category: model.TicketCategoryGeneral, Priority: model.TicketPriorityNormal, Body: "Only owner can read this.",
	})
	require.NoError(t, err)

	_, err = GetTicketDetail(context.Background(), ticket.ID, 8, false)
	assert.ErrorIs(t, err, ErrTicketNotFound)
	adminDetail, err := GetTicketDetail(context.Background(), ticket.ID, 8, true)
	require.NoError(t, err)
	assert.Equal(t, ticket.ID, adminDetail.Ticket.ID)

	items, total, err := ListTickets(context.Background(), 8, false, TicketListFilter{})
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Zero(t, total)
	items, total, err = ListTickets(context.Background(), 8, true, TicketListFilter{})
	require.NoError(t, err)
	assert.Len(t, items, 1)
	assert.Equal(t, int64(1), total)
}

func TestPendingAdminTicketsCountTracksResponseState(t *testing.T) {
	setupTicketServiceTestDB(t)
	ctx := context.Background()
	input := CreateTicketInput{Subject: "Help", Body: "Please review."}
	first, err := CreateTicket(ctx, 7, input)
	require.NoError(t, err)
	second, err := CreateTicket(ctx, 8, input)
	require.NoError(t, err)

	filter := TicketListFilter{Status: "awaiting_admin", Page: 1, PageSize: 1}
	items, total, err := ListTickets(ctx, 1, true, filter)
	require.NoError(t, err)
	assert.Len(t, items, 1)
	assert.EqualValues(t, 2, total)

	_, err = GetTicketDetail(ctx, first.ID, 1, true)
	require.NoError(t, err)
	items, total, err = ListTickets(ctx, 1, true, filter)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total, "reading a ticket does not resolve it")
	require.Len(t, items, 1)

	_, err = AddTicketMessage(ctx, first.ID, 1, model.TicketAuthorRoleAdmin, "Please clarify.")
	require.NoError(t, err)
	items, total, err = ListTickets(ctx, 1, true, filter)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, second.ID, items[0].ID)

	_, err = AddTicketMessage(ctx, first.ID, 7, model.TicketAuthorRoleUser, "More information.")
	require.NoError(t, err)
	_, total, err = ListTickets(ctx, 1, true, filter)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)

	_, err = UpdateTicketState(ctx, second.ID, model.TicketAuthorRoleAdmin, stringPtr(model.TicketStatusClosed), nil)
	require.NoError(t, err)
	items, total, err = ListTickets(ctx, 1, true, filter)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, first.ID, items[0].ID)

	items, total, err = ListTickets(ctx, 9, false, filter)
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Zero(t, total)
}

func TestTicketSearchPaginationAndUnreadScope(t *testing.T) {
	setupTicketServiceTestDB(t)
	ctx := context.Background()
	require.NoError(t, model.DB.Create(&model.User{Id: 7, Username: "support_customer", Password: "fixture", AffCode: "test7"}).Error)
	require.NoError(t, model.DB.Create(&model.User{Id: 8, Username: "other_customer", Password: "fixture", AffCode: "test8"}).Error)
	first, err := CreateTicket(ctx, 7, CreateTicketInput{Subject: "Connection", Body: "Need help."})
	require.NoError(t, err)
	_, err = CreateTicket(ctx, 7, CreateTicketInput{Subject: "Billing", Body: "Need help."})
	require.NoError(t, err)
	other, err := CreateTicket(ctx, 8, CreateTicketInput{Subject: "Connection", Body: "Need help."})
	require.NoError(t, err)

	items, total, err := ListTickets(ctx, 1, true, TicketListFilter{Keyword: "support_customer", Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 2, total)
	assert.Equal(t, "support_customer", items[0].Username)
	items, total, err = ListTickets(ctx, 1, true, TicketListFilter{Keyword: "7"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	assert.Len(t, items, 2)
	items, total, err = ListTickets(ctx, 7, false, TicketListFilter{Keyword: fmt.Sprintf("#%d", other.ID)})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, items)

	_, err = AddTicketMessage(ctx, first.ID, 1, model.TicketAuthorRoleAdmin, "We are checking.")
	require.NoError(t, err)
	_, err = AddTicketMessage(ctx, other.ID, 1, model.TicketAuthorRoleAdmin, "We are checking.")
	require.NoError(t, err)
	items, total, err = ListTickets(ctx, 7, false, TicketListFilter{Status: "unread"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, first.ID, items[0].ID)
	assert.Empty(t, items[0].Username)
	detail, err := GetTicketDetail(ctx, first.ID, 1, true)
	require.NoError(t, err)
	assert.Equal(t, "support_customer", detail.Username)
	_, err = GetTicketDetail(ctx, first.ID, 7, false)
	require.NoError(t, err)
	_, total, err = ListTickets(ctx, 7, false, TicketListFilter{Status: "unread"})
	require.NoError(t, err)
	assert.Zero(t, total)
	_, total, err = ListTickets(ctx, 8, false, TicketListFilter{Status: "unread"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
}

func TestTicketRelatedUsageIsOwnedAndPreservedAfterLogCleanup(t *testing.T) {
	setupTicketServiceTestDB(t)
	previousLogDB := model.LOG_DB
	logDB, err := gorm.Open(sqlite.Open("file:ticket_usage_reference?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, logDB.AutoMigrate(&model.Log{}))
	model.LOG_DB = logDB
	t.Cleanup(func() { model.LOG_DB = previousLogDB })
	ctx := context.Background()
	now := common.GetTimestamp()
	logs := []model.Log{
		{UserId: 7, Type: model.LogTypeConsume, RequestId: "own-request", CreatedAt: now, ModelName: "model-a", Quota: 100, PromptTokens: 20, CompletionTokens: 10},
		{UserId: 7, Type: model.LogTypeConsume, RequestId: "own-request", CreatedAt: now, ModelName: "model-a", Quota: 50, PromptTokens: 5, CompletionTokens: 2},
		{UserId: 8, Type: model.LogTypeConsume, RequestId: "foreign-request", CreatedAt: now, ModelName: "model-b", Quota: 999},
		{UserId: 7, Type: model.LogTypeError, RequestId: "error-request", CreatedAt: now, ModelName: "model-a", Quota: 0},
	}
	require.NoError(t, logDB.Create(&logs).Error)
	records, err := ListTicketUsageReferences(ctx, 7, "")
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, "own-request", records[0].RequestID)
	assert.EqualValues(t, 150, records[0].Quota)
	assert.EqualValues(t, 25, records[0].PromptTokens)
	_, err = CreateTicket(ctx, 7, CreateTicketInput{
		Subject: "Billing", Body: "Please review.", Category: model.TicketCategoryBilling, UsageRequestIDs: []string{"foreign-request"},
	})
	require.Error(t, err)
	ticket, err := CreateTicket(ctx, 7, CreateTicketInput{
		Subject: "Billing", Body: "Please review.", Category: model.TicketCategoryBilling, UsageRequestIDs: []string{"own-request"},
	})
	require.NoError(t, err)
	require.NoError(t, logDB.Where("request_id = ?", "own-request").Delete(&model.Log{}).Error)
	detail, err := GetTicketDetail(ctx, ticket.ID, 7, false)
	require.NoError(t, err)
	assert.Equal(t, model.TicketCategoryBilling, detail.Ticket.Category)
	assert.Equal(t, records, detail.RelatedUsage)
	_, err = GetTicketDetail(ctx, ticket.ID, 8, false)
	assert.ErrorIs(t, err, ErrTicketNotFound)
	detail, err = GetTicketDetail(ctx, ticket.ID, 1, true)
	require.NoError(t, err)
	assert.Equal(t, records, detail.RelatedUsage)
}

func stringPtr(value string) *string { return &value }
