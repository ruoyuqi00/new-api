package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
)

func TestMidjourneyAPIFetchHidesStoredChannelFailure(t *testing.T) {
	task := &model.Midjourney{
		MjId: "public-mj-task", ChannelId: 2640, Status: "FAILURE",
		FailReason: "获取渠道信息失败，请联系管理员，渠道ID：2640",
	}
	public := coverMidjourneyTaskDto(nil, task)
	assert.Equal(t, "public-mj-task", public.MjId)
	assert.NotEmpty(t, public.FailReason)
	assert.NotContains(t, public.FailReason, "2640")
	assert.Contains(t, task.FailReason, "2640")
}
