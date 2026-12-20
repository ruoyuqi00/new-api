package service

import (
	"context"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMusicSettlementChargesOnceForMultipleTracksAndRefundsFailure(t *testing.T) {
	for _, test := range []struct {
		name, body, status          string
		charge, trackCount, logType int
	}{
		{name: "multiple tracks", body: `{"id":"task_provider","status":"completed","data":[{"url":"https://tmp.cangyuansuanli.cn/track-1.mp3"},{"url":"https://tmp.cangyuansuanli.cn/track-2.mp3"}]}`, status: model.TaskStatusSuccess, charge: 300, trackCount: 2, logType: model.LogTypeConsume},
		{name: "failure", body: `{"id":"task_provider","status":"failed","data":[]}`, status: model.TaskStatusFailure, logType: model.LogTypeRefund},
	} {
		t.Run(test.name, func(t *testing.T) {
			truncate(t)
			task := seedReservedMoonTask(t, false)
			task.Platform = constant.TaskPlatformMusic
			task.Action = constant.TaskActionMusic
			task.PrivateData.UpstreamTaskID = "task_provider"
			require.NoError(t, task.Update())
			var channel model.Channel
			require.NoError(t, model.DB.First(&channel, 101).Error)
			fixture := &moonPollingFixture{body: test.body, result: relaycommon.TaskInfo{Status: test.status}}
			require.NoError(t, updateMoonVideoTask(context.Background(), fixture, &channel, task))
			require.NoError(t, updateMoonVideoTask(context.Background(), fixture, &channel, task))
			assert.Equal(t, 1000-test.charge, getUserQuota(t, 101))
			assert.Equal(t, test.charge, getTokenUsedQuota(t, 101))
			assert.Equal(t, int64(1), countLogs(t))
			assert.Equal(t, test.logType, getLastLog(t).Type)
			require.NoError(t, model.DB.First(task, task.ID).Error)
			public := task.PublicMusicTask()
			assert.Len(t, public.Data, test.trackCount)
			require.NotNil(t, public.Billing.ChargedAmount)
			assert.Equal(t, float64(test.charge)/common.QuotaPerUnit, *public.Billing.ChargedAmount)
			for _, asset := range public.Data {
				assert.True(t, strings.Contains(asset.URL, "/v1/music/"+task.TaskID+"/content/"))
				assert.NotContains(t, asset.URL, "cangyuansuanli")
			}
		})
	}
}
