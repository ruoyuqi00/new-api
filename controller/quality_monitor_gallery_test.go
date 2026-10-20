package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Gallery choices must cover accessible history beyond the first page while
// creation choices keep reflecting current abilities.
func TestQualityMonitorOptionsResultScopesIncludeAccessibleHistory(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"alpha":"Alpha","retired":"Historic","unused":"Unused"}`))
	channel := model.Channel{Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "local", Group: "alpha,beta,unused", Models: "gpt-6-astra"}
	require.NoError(t, db.Create(&channel).Error)
	for _, group := range []string{"alpha", "beta", "unused"} {
		require.NoError(t, db.Create(&model.Ability{Group: group, Model: "gpt-6-astra", ChannelId: channel.Id, Enabled: true}).Error)
	}
	published := model.QualityMonitorPlan{Name: "Published", Published: true, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}}
	private := model.QualityMonitorPlan{Name: "private-plan-secret", Groups: []string{"alpha"}, Models: []string{"private-config-secret"}}
	unused := model.QualityMonitorPlan{Name: "No results yet", Published: true, Groups: []string{"unused"}, Models: []string{"gpt-6-astra"}}
	require.NoError(t, db.Create(&published).Error)
	require.NoError(t, db.Create(&private).Error)
	require.NoError(t, db.Create(&unused).Error)
	// This historical group has no live ability and lies outside the first page.
	require.NoError(t, db.Create(&model.QualityMonitorResult{PlanID: published.ID, Group: "retired", Model: "historic-model", QuestionID: "old"}).Error)
	rows := make([]model.QualityMonitorResult, 20)
	for i := range rows {
		rows[i] = model.QualityMonitorResult{PlanID: published.ID, Group: "alpha", Model: "gpt-6-astra", QuestionID: []string{"q1", "q2"}[i%2], Prompt: "prompt-secret", Answer: "answer-secret", ChannelID: 91, ReviewedBy: 801, PromptRoutingRuleID: common.GetPointer("rule-secret")}
	}
	require.NoError(t, db.Create(&rows).Error)
	require.NoError(t, db.Create(&model.QualityMonitorResult{PlanID: private.ID, Group: "alpha", Model: "private-model"}).Error)
	require.NoError(t, db.Create(&model.QualityMonitorResult{PlanID: published.ID, Group: "beta", Model: "forbidden-model"}).Error)
	items, total, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{AllowedGroups: []string{"alpha", "retired", "unused"}})
	require.NoError(t, err)
	assert.EqualValues(t, 21, total)
	require.Len(t, items, 20)
	for _, item := range items {
		assert.Equal(t, "alpha", item.Group)
	}

	for _, actor := range []struct {
		name       string
		id, role   int
		wantScopes []map[string]any
	}{
		{
			name: "common user", id: 802, role: common.RoleCommonUser,
			wantScopes: []map[string]any{
				{"plan_id": float64(published.ID), "group": "alpha", "model": "gpt-6-astra"},
				{"plan_id": float64(published.ID), "group": "retired", "model": "historic-model"},
			},
		},
		{
			name: "administrator", id: 801, role: common.RoleAdminUser,
			wantScopes: []map[string]any{
				{"plan_id": float64(published.ID), "group": "alpha", "model": "gpt-6-astra"},
				{"plan_id": float64(published.ID), "group": "beta", "model": "forbidden-model"},
				{"plan_id": float64(published.ID), "group": "retired", "model": "historic-model"},
				{"plan_id": float64(private.ID), "group": "alpha", "model": "private-model"},
			},
		},
	} {
		t.Run(actor.name, func(t *testing.T) {
			ctx, recorder := qualityMonitorContext("GET", "/api/quality-monitor/options", "", actor.id, actor.role)
			GetQualityMonitorOptions(ctx)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var response struct {
				Success bool `json:"success"`
				Data    struct {
					Models       []string         `json:"models"`
					Groups       []map[string]any `json:"groups"`
					ResultScopes []map[string]any `json:"result_scopes"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.True(t, response.Success)
			assert.Equal(t, []string{"gpt-6-astra", "gpt-6.1-sol", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}, response.Data.Models)
			wantGroups := []map[string]any{{"name": "alpha", "models": []any{"gpt-6-astra"}}, {"name": "unused", "models": []any{"gpt-6-astra"}}}
			if actor.role == common.RoleAdminUser {
				wantGroups = append(wantGroups, map[string]any{"name": "beta", "models": []any{"gpt-6-astra"}})
			}
			assert.ElementsMatch(t, wantGroups, response.Data.Groups)
			assert.ElementsMatch(t, actor.wantScopes, response.Data.ResultScopes)
			for _, secret := range []string{"prompt-secret", "answer-secret", "rule-secret", "private-plan-secret", "private-config-secret", "channel_id", "reviewed_by"} {
				assert.NotContains(t, recorder.Body.String(), secret)
			}
		})
	}
}

func TestQualityMonitorOptionsResultScopesEmptyWhenNoGroupsAllowed(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{}`))
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 802).Update("group", "").Error)
	plan := model.QualityMonitorPlan{Name: "Published", Published: true}
	require.NoError(t, db.Create(&plan).Error)
	require.NoError(t, db.Create(&model.QualityMonitorResult{PlanID: plan.ID, Group: "alpha", Model: "gpt-6-astra"}).Error)
	ctx, recorder := qualityMonitorContext("GET", "/api/quality-monitor/options", "", 802, common.RoleCommonUser)
	GetQualityMonitorOptions(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, []any{}, response.Data["result_scopes"])
}
