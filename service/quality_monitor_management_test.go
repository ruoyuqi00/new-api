package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQualityMonitorDiscoversCurrentGPTTextModels(t *testing.T) {
	plan := qualityMonitorFixture(t)
	for _, name := range []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-5.6-luna", "gpt-image-2.6-flare", "gpt-5.5-openai-compact", "gpt-6-audio"} {
		channel := model.Channel{Type: constant.ChannelTypeOpenAI, Name: name, Status: common.ChannelStatusEnabled}
		require.NoError(t, model.DB.Create(&channel).Error)
		require.NoError(t, model.DB.Create(&model.Ability{Group: "alpha", Model: name, ChannelId: channel.Id, Enabled: true}).Error)
	}
	options, err := GetQualityMonitorOptions(map[string]string{"alpha": "Alpha"})
	require.NoError(t, err)
	require.Len(t, options.Groups, 1)
	for _, name := range []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-5.6-luna"} {
		assert.Contains(t, options.Models, name)
		assert.Contains(t, options.Groups[0].Models, name)
		assert.True(t, QualityMonitorChannelSupported(constant.ChannelTypeOpenAI, name))
		assert.False(t, QualityMonitorChannelSupported(constant.ChannelTypeCodex, name), "preserve the output budget guarantee")
	}
	for _, name := range []string{"gpt-image-2.6-flare", "gpt-5.5-openai-compact", "gpt-6-audio"} {
		assert.NotContains(t, options.Models, name)
		assert.NotContains(t, options.Groups[0].Models, name)
	}
	plan.Models = []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-5.6-luna", "gpt-6-astra", "gpt-6.1-sol"}
	require.NoError(t, ValidateQualityMonitorPlan(&plan))
	plan.Models = []string{"gpt-99-unconfigured"}
	assert.Error(t, ValidateQualityMonitorPlan(&plan), "discovery must not admit arbitrary unconfigured targets")
}

func TestRemoveQualityMonitorGroupPreservesHistoryUnlessRequested(t *testing.T) {
	for _, clearHistory := range []bool{false, true} {
		t.Run(map[bool]string{false: "retain", true: "clear"}[clearHistory], func(t *testing.T) {
			plan := qualityMonitorFixture(t)
			plan.Groups = []string{"alpha", "beta"}
			require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
			plan.Enabled = true
			require.NoError(t, model.SaveQualityMonitorPlan(&plan, false))
			other := plan
			other.ID, other.Groups = 0, []string{"alpha"}
			require.NoError(t, model.SaveQualityMonitorPlan(&other, true))
			for _, row := range []model.QualityMonitorResult{{PlanID: plan.ID, Group: "alpha"}, {PlanID: other.ID, Group: "alpha"}, {PlanID: 9999, Group: "alpha"}, {PlanID: plan.ID, Group: "beta"}} {
				require.NoError(t, model.DB.Create(&row).Error)
			}
			result, err := RemoveQualityMonitorGroup("alpha", clearHistory)
			require.NoError(t, err)
			assert.Equal(t, 2, result.UpdatedPlans)
			saved, err := model.GetQualityMonitorPlan(plan.ID)
			require.NoError(t, err)
			assert.Equal(t, []string{"beta"}, saved.Groups)
			assert.True(t, saved.Enabled)
			empty, err := model.GetQualityMonitorPlan(other.ID)
			require.NoError(t, err)
			assert.Empty(t, empty.Groups)
			assert.False(t, empty.Enabled)
			assert.Zero(t, empty.NextRunAt)
			_, err = StartQualityMonitorRun(empty.ID)
			assert.Error(t, err, "a plan with no targets cannot enqueue a paid probe")
			var remaining int64
			require.NoError(t, model.DB.Model(&model.QualityMonitorResult{}).Where(map[string]any{"group": "alpha"}).Count(&remaining).Error)
			if clearHistory {
				assert.Zero(t, remaining)
				assert.EqualValues(t, 3, result.DeletedResults)
			} else {
				assert.EqualValues(t, 3, remaining)
				assert.Zero(t, result.DeletedResults)
			}
			var unaffected int64
			require.NoError(t, model.DB.Model(&model.QualityMonitorResult{}).Where(map[string]any{"group": "beta"}).Count(&unaffected).Error)
			assert.EqualValues(t, 1, unaffected)
			options, err := GetQualityMonitorOptions(nil)
			require.NoError(t, err)
			assert.Equal(t, "alpha", options.Groups[0].Name, "the business channel group remains available")
		})
	}
}

func TestRemoveQualityMonitorGroupRejectsAnActiveProbe(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	_, err := StartQualityMonitorRun(plan.ID)
	require.NoError(t, err)
	_, err = RemoveQualityMonitorGroup("alpha", true)
	require.ErrorIs(t, err, ErrQualityMonitorBusy)
	saved, err := model.GetQualityMonitorPlan(plan.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"alpha"}, saved.Groups)
}

func TestStaleQueuedMonitorSnapshotCannotProbeRemovedGroups(t *testing.T) {
	plan := qualityMonitorFixture(t)
	require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
	frozen := plan
	_, err := RemoveQualityMonitorGroup("alpha", true)
	require.NoError(t, err)
	task, err := model.CreateSystemTask(model.SystemTaskTypeQualityMonitor, qualityMonitorTaskPayload{Plan: &frozen}, map[string]any{"plan_id": plan.ID})
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "stale-monitor", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	calls := 0
	require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "stale-monitor", func(context.Context, *model.Channel, model.QualityMonitorPlan, model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
		calls++
		return QualityMonitorProbeResult{Answer: "42"}, nil
	}))
	assert.Zero(t, calls)
	var rows int64
	require.NoError(t, model.DB.Model(&model.QualityMonitorResult{}).Count(&rows).Error)
	assert.Zero(t, rows, "a queued old snapshot cannot recreate cleared history")
}
