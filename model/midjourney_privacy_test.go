package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMidjourneyUserHistoryHidesChannelButPreservesAdminHistory(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Midjourney{}))
	t.Cleanup(func() { require.NoError(t, DB.Where("user_id = ?", 7242).Delete(&Midjourney{}).Error) })
	require.NoError(t, DB.Create(&Midjourney{
		UserId: 7242, ChannelId: 2640, MjId: "public-mj-task", Status: "FAILURE", Quota: 50,
		FailReason: "获取渠道信息失败，请联系管理员，渠道ID：2640",
	}).Error)

	userTasks := GetAllUserTask(7242, 0, 10, TaskQueryParams{})
	require.Len(t, userTasks, 1)
	assert.Zero(t, userTasks[0].ChannelId)
	assert.Equal(t, "public-mj-task", userTasks[0].MjId)
	assert.Equal(t, 50, userTasks[0].Quota)
	assert.NotEmpty(t, userTasks[0].FailReason)
	assert.NotContains(t, userTasks[0].FailReason, "2640")

	adminTasks := GetAllTasks(0, 10, TaskQueryParams{MjID: "public-mj-task"})
	require.Len(t, adminTasks, 1)
	assert.Equal(t, 2640, adminTasks[0].ChannelId)
	assert.Equal(t, "获取渠道信息失败，请联系管理员，渠道ID：2640", adminTasks[0].FailReason)
}
