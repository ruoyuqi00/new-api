package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIncompleteLogFilterKeepsOriginalConsumptionAndUserScope(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	rows := []Log{
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, RequestId: "incomplete", Quota: 12, Other: `{"response_status":"incomplete"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, RequestId: "failed", Quota: 8, Other: `{"response_status":"failed"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, RequestId: "completed-estimate", Quota: 15, Other: `{"response_status":"completed","usage_source":"estimated"}`},
		{Type: LogTypeConsume, UserId: 2, CreatedAt: now, Group: "vip", ChannelId: 7, RequestId: "other-user", Quota: 17, Other: `{"response_status":"incomplete"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "other", ChannelId: 8, RequestId: "other-group", Quota: 19, Other: `{"response_status":"incomplete"}`},
		{Type: LogTypeError, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, RequestId: "intermediate", Other: `{"response_status":"incomplete"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, Quota: 21, Other: `{"response_status":"client_disconnected"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, Quota: 23, Other: `{"usage_source":"estimated"}`},
		{Type: LogTypeConsume, UserId: 1, CreatedAt: now, Group: "vip", ChannelId: 7, Quota: 25, Other: `{"responseXstatus":"incomplete"}`},
	}
	require.NoError(t, LOG_DB.Create(&rows).Error)
	// -1 is a query-only filter; stored consumption types and quota stay intact.
	logs, total, err := GetAllLogs(-1, now-1, now+1, "", "", "", 0, 20, 7, "vip", "", "")
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	ids := make([]string, 0, len(logs))
	for _, row := range logs {
		ids = append(ids, row.RequestId)
		assert.Equal(t, LogTypeConsume, row.Type)
	}
	assert.ElementsMatch(t, []string{"incomplete", "failed", "other-user"}, ids)
	self, total, err := GetUserLogs(1, -1, now-1, now+1, "", "", 0, 20, "vip", "", "")
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	require.Len(t, self, 2)
	stat, err := SumUsedQuota(-1, now-1, now+1, "", "", "", 7, "vip", "", "")
	require.NoError(t, err)
	assert.Equal(t, 37, stat.Quota)
	all, err := SumUsedQuota(0, now-1, now+1, "", "", "", 7, "vip", "", "")
	require.NoError(t, err)
	assert.Equal(t, 121, all.Quota)
}
