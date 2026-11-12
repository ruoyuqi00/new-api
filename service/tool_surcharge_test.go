package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolSurchargesUseAllExecutedToolsAndKeepTokenMultipliersSeparate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		usage      dto.Usage
		fixed      bool
		otherRatio float64
		want       int
	}{
		{name: "tokens and multiple search types", usage: dto.Usage{PromptTokens: 10, CompletionTokens: 5}, want: 52530},
		{name: "tools with explicit zero token usage", want: 52500},
		{name: "fixed request price plus tools", fixed: true, want: 62500},
		{name: "token multiplier does not multiply tool prices", usage: dto.Usage{PromptTokens: 10, CompletionTokens: 5}, otherRatio: 1.5, want: 52545},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			info := &relaycommon.RelayInfo{
				OriginModelName: "gpt-4o", StartTime: time.Now(),
				PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 1, UsePrice: tc.fixed,
					ModelPrice: 0.01, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 2}},
				ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
					"web_search": {CallCount: 2}, "web_search_preview": {CallCount: 1}, "file_search": {CallCount: 3},
				}},
			}
			if tc.otherRatio > 0 {
				info.PriceData.OtherRatios = map[string]float64{"test": tc.otherRatio}
			}
			summary := calculateTextQuotaSummary(ctx, info, &tc.usage)
			assert.Equal(t, int64(52500), summary.ToolCallSurchargeQuota.IntPart())
			assert.Equal(t, tc.want, summary.Quota)
		})
	}
}

func TestUnifiedToolUsageSuppressesLegacyClaudeSearchCounter(t *testing.T) {
	for _, count := range []int{0, 2} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("claude_web_search_requests", 9)
		info := &relaycommon.RelayInfo{OriginModelName: "claude-sonnet-4", StartTime: time.Now(),
			PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 1, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
			ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
				"web_search": {CallCount: count},
			}},
		}
		summary := calculateTextQuotaSummary(ctx, info, &dto.Usage{PromptTokens: 1})
		require.Equal(t, int64(count*5000), summary.ToolCallSurchargeQuota.IntPart())
		assert.Equal(t, count*5000+1, summary.Quota)
	}
}

func TestUnconfiguredClientToolsHaveNoSurcharge(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-test", StartTime: time.Now(),
		PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 1, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
			"apply_patch": {CallCount: 4}, "shell": {CallCount: 3}, "mcp": {CallCount: 2},
		}},
	}
	summary := calculateTextQuotaSummary(ctx, info, &dto.Usage{PromptTokens: 10, CompletionTokens: 5})
	assert.True(t, summary.ToolCallSurchargeQuota.IsZero())
	assert.Equal(t, 15, summary.Quota)
}

func TestConfiguredClaudeServerToolsUseModelPricesAndOneFinalRounding(t *testing.T) {
	previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"tool_search":4,"tool_search:claude*":8,"code_execution":3,"web_fetch":0}`))
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{OriginModelName: "claude-sonnet-4", StartTime: time.Now(),
		PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 1, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
			"tool_search": {CallCount: 2}, "code_execution": {CallCount: 1}, "web_fetch": {CallCount: 9},
		}},
	}
	summary := calculateTextQuotaSummary(ctx, info, &dto.Usage{PromptTokens: 100})
	assert.Equal(t, int64(9500), summary.ToolCallSurchargeQuota.IntPart())
	assert.Equal(t, 9600, summary.Quota)
	require.Len(t, summary.ToolSurchargeItems, 3)

	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"tool_search":0.01,"code_execution":0.01}`))
	info.PriceData.GroupRatioInfo.GroupRatio = 0.1
	info.ResponsesUsageInfo.BuiltInTools["tool_search"].CallCount = 1
	summary = calculateTextQuotaSummary(ctx, info, &dto.Usage{})
	assert.Equal(t, "1", summary.ToolCallSurchargeQuota.String())
	assert.Equal(t, 1, summary.Quota, "round the aggregate once, rather than rounding each tool line")
}

func TestUnconfirmedClaudeFixedPriceRetainsOnlyVerifiedToolFees(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	info := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "claude-test",
		RequestURLPath: "/v1/messages", FinalRequestRelayFormat: types.RelayFormatClaude,
		StartTime: time.Now(), Billing: billing, IsStream: true,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{UsePrice: true, ModelPrice: 1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
			"web_search": {CallCount: 1},
		}},
	}
	info.EnableStreamRecovery()
	info.MarkStreamAccepted()
	t.Cleanup(info.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	require.NoError(t, SettleAcceptedTextBilling(ctx, info, &dto.Usage{UsageSource: "estimated", UsageSemantic: "anthropic"}))
	assert.Equal(t, []int{5000}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", info.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, 5000, logs[0].Quota)
}
