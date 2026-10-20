package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Selecting only the normal highest-priority channel, relaxing scope/protocol
// checks, or reserving a customer allowance must break these monitor runs.
func TestQualityMonitorPromptRoutingDoesNotConsumeCustomerAllowance(t *testing.T) {
	for _, tc := range []struct {
		name, pattern, kind, targetGroup string
		targetType, targetStatus         int
		cooldown, full, disabled         bool
		firstUnavailable                 bool
		matched, applied                 bool
		reason                           string
	}{
		{name: "preferred target on every question", pattern: "鹈鹕|svg|html", kind: "regex", matched: true, applied: true, reason: "applied"},
		{name: "next eligible target before ordinary fallback", pattern: "鹈鹕", kind: "contains", firstUnavailable: true, matched: true, applied: true, reason: "applied"},
		{name: "literal contains remains literal", pattern: "鹈鹕、svg、html", kind: "contains", reason: "no_match"},
		{name: "scope mismatch", pattern: "鹈鹕", kind: "contains", targetGroup: "beta", matched: true, reason: "targets_unavailable"},
		{name: "unsupported protocol", pattern: "鹈鹕", kind: "contains", targetType: constant.ChannelTypeCodex, matched: true, reason: "targets_unavailable"},
		{name: "disabled target", pattern: "鹈鹕", kind: "contains", targetStatus: common.ChannelStatusManuallyDisabled, matched: true, reason: "targets_unavailable"},
		{name: "cooling target", pattern: "鹈鹕", kind: "contains", cooldown: true, matched: true, reason: "targets_unavailable"},
		{name: "full target", pattern: "鹈鹕", kind: "contains", full: true, matched: true, reason: "targets_unavailable"},
		{name: "disabled routing", pattern: "鹈鹕", kind: "contains", disabled: true, reason: "disabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := qualityMonitorFixture(t)
			db := model.DB
			require.NoError(t, db.AutoMigrate(&model.PromptRoutingUsage{}))
			customerUsage := model.PromptRoutingUsage{OwnerUserID: 801, RuleID: "artwork", SubjectHash: "real-customer", Used: 1}
			require.NoError(t, db.Create(&customerUsage).Error)
			oldEnabled, oldRules := operation_setting.IsPromptRoutingEnabled(), operation_setting.GetPromptRoutingRulesJSON()
			t.Cleanup(func() {
				config.UpdateConfigFromMap(config.GlobalConfig.Get("prompt_routing_setting"), map[string]string{"enabled": fmt.Sprint(oldEnabled), "rules": oldRules})
			})
			channelType, status, group := constant.ChannelTypeOpenAI, common.ChannelStatusEnabled, "alpha"
			if tc.targetType != 0 {
				channelType = tc.targetType
			}
			if tc.targetStatus != 0 {
				status = tc.targetStatus
			}
			if tc.targetGroup != "" {
				group = tc.targetGroup
			}
			target := model.Channel{Name: "preferred", Type: channelType, Status: status, Key: "unused", Models: "gpt-6-astra", Group: group}
			if tc.full {
				target.OtherSettings = `{"channel_pool_concurrency_limit":1}`
			}
			require.NoError(t, db.Create(&target).Error)
			priority := int64(1)
			require.NoError(t, db.Create(&model.Ability{Group: group, Model: "gpt-6-astra", ChannelId: target.Id, Enabled: true, Priority: &priority, Weight: 100}).Error)
			if tc.cooldown {
				model.CooldownChannelPool(target.Id, "alpha", "gpt-6-astra", 60, "local fixture")
			}
			if tc.full {
				lease, acquired, err := model.AcquireChannelPoolLease(&target)
				require.NoError(t, err)
				require.True(t, acquired)
				t.Cleanup(lease.Release)
			}
			channelIDs := []int{target.Id}
			if tc.firstUnavailable {
				unavailable := model.Channel{Name: "first unavailable", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusManuallyDisabled, Key: "unused", Models: "gpt-6-astra", Group: "alpha"}
				require.NoError(t, db.Create(&unavailable).Error)
				require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: "gpt-6-astra", ChannelId: unavailable.Id, Enabled: true, Weight: 100}).Error)
				channelIDs = []int{unavailable.Id, target.Id}
			}
			rules, err := common.Marshal([]operation_setting.PromptRoutingRule{{ID: "artwork", Name: "artwork", Enabled: true, Priority: 10, Groups: []string{"alpha"}, Models: []string{"gpt-6-astra"}, MatchType: tc.kind, Pattern: tc.pattern, ChannelIDs: channelIDs, LimitEnabled: true, MaxRequests: 1}})
			require.NoError(t, err)
			config.UpdateConfigFromMap(config.GlobalConfig.Get("prompt_routing_setting"), map[string]string{"enabled": fmt.Sprint(!tc.disabled), "rules": string(rules)})
			plan.Questions = []model.QualityMonitorQuestion{{ID: "q1", Prompt: "帮我用代码生成一个鹈鹕骑车的循环动画", MatchType: "manual"}, {ID: "q2", Prompt: "帮我用代码生成一个鹈鹕骑车的循环动画", MatchType: "manual"}}
			require.NoError(t, model.SaveQualityMonitorPlan(&plan, true))
			task, err := StartQualityMonitorRun(plan.ID)
			require.NoError(t, err)
			claimed, acquired, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "routing-runner", common.GetTimestamp()+60)
			require.NoError(t, err)
			require.True(t, acquired)
			selectedIDs := []int{}
			require.NoError(t, RunQualityMonitorTask(context.Background(), claimed, "routing-runner", func(_ context.Context, channel *model.Channel, _ model.QualityMonitorPlan, _ model.QualityMonitorQuestion) (QualityMonitorProbeResult, error) {
				selectedIDs = append(selectedIDs, channel.Id)
				return QualityMonitorProbeResult{Answer: "<svg></svg>"}, nil
			}))
			require.Len(t, selectedIDs, 2)
			for _, id := range selectedIDs {
				if tc.applied {
					assert.Equal(t, target.Id, id)
				} else {
					assert.NotEqual(t, target.Id, id)
				}
			}
			items, _, err := model.ListQualityMonitorResults(model.QualityMonitorResultFilter{Admin: true})
			require.NoError(t, err)
			require.Len(t, items, 2)
			for _, item := range items {
				payload, err := common.Marshal(item)
				require.NoError(t, err)
				var fields map[string]any
				require.NoError(t, common.Unmarshal(payload, &fields))
				assert.Equal(t, tc.matched, fields["prompt_routing_matched"])
				assert.Equal(t, tc.applied, fields["prompt_routing_applied"])
				assert.Equal(t, tc.reason, fields["prompt_routing_reason"])
				if tc.matched {
					assert.Equal(t, "artwork", fields["prompt_routing_rule_id"])
					assert.Equal(t, tc.pattern, fields["prompt_routing_rule_pattern"])
					assert.Equal(t, true, fields["prompt_routing_limit_bypassed"])
					assert.EqualValues(t, target.Id, fields["prompt_routing_target_channel_id"], "fallback diagnostics must retain the intended target")
				}
			}
			var customerCounts int64
			require.NoError(t, db.Model(&model.PromptRoutingUsage{}).Count(&customerCounts).Error)
			assert.EqualValues(t, 1, customerCounts)
			var afterCustomerUsage model.PromptRoutingUsage
			require.NoError(t, db.First(&afterCustomerUsage, customerUsage.ID).Error)
			assert.Equal(t, customerUsage, afterCustomerUsage)
			assert.JSONEq(t, string(rules), operation_setting.GetPromptRoutingRulesJSON(), "bypassing a monitor allowance must not mutate saved rules")
		})
	}
}
