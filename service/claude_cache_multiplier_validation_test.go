package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfiguredClaudeCacheMultiplierSettlesLargeAdjustedUsage(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	previousUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = previousUnit })
	billing := &recordingTaskBillingSettler{preConsumed: 2000}
	const expr = `p * 2 + c * 4 + cr * 0.2 + cc * 2.5`
	info := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "claude-cache-test",
		RequestURLPath: "/v1/messages", FinalRequestRelayFormat: types.RelayFormatClaude,
		StartTime: time.Now(), Billing: billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201, ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(100.0)}},
		PriceData:   types.PriceData{QuotaToPreConsume: 2000, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: billingexpr.BillingModeTieredExpr, ExprString: expr, ExprHash: billingexpr.ExprHashString(expr),
			GroupRatio: 1, QuotaPerUnit: 500000,
		},
	}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	// 200,000 upstream cache reads become 20,000,000 through the trusted
	// channel setting. Ordinary input/output/thinking remain unchanged.
	usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
		UsageSource: "upstream", UsageSemantic: "anthropic",
		PromptTokensDetails:    dto.InputTokenDetails{CachedTokens: 20_000_000},
		CompletionTokenDetails: dto.OutputTokenDetails{ReasoningTokens: 10},
	}
	require.NoError(t, postTextConsumeQuota(ctx, info, usage, nil))
	assert.Equal(t, []int{2_000_140}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", 101).Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, 2_000_140, logs[0].Quota)
	assert.Equal(t, 100, logs[0].PromptTokens)
	assert.Equal(t, 20, logs[0].CompletionTokens)
	assert.NotContains(t, logs[0].Other, `"usage_unconfirmed":true`)
	assert.Contains(t, logs[0].Other, `"cache_tokens":20000000`)
}

func TestLargeAdjustedClaudeUsageRequiresTrustedBoundedMultiplier(t *testing.T) {
	usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
		UsageSource: "upstream", UsageSemantic: "anthropic",
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 20_000_000}}
	assert.False(t, ValidClaudeTextUsage(usage), "public validation keeps its original limit")
	assert.False(t, ValidGPTTextUsage(&dto.Usage{PromptTokens: 20_000_000, CompletionTokens: 1, TotalTokens: 20_000_001}))
	for _, test := range []struct {
		name       string
		multiplier *float64
		want       bool
	}{
		{name: "no setting"},
		{name: "disabled", multiplier: common.GetPointer(1.0)},
		{name: "below one", multiplier: common.GetPointer(0.5)},
		{name: "invalid factor", multiplier: common.GetPointer(101.0)},
		{name: "trusted factor", multiplier: common.GetPointer(100.0), want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{FinalRequestRelayFormat: types.RelayFormatClaude,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: test.multiplier}}}
			assert.Equal(t, test.want, isAuthoritativeTextUsage(nil, info, usage))
		})
	}
	info := &relaycommon.RelayInfo{FinalRequestRelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(100.0)}}}
	for _, test := range []struct {
		name  string
		usage dto.Usage
	}{
		{name: "ordinary input", usage: dto.Usage{PromptTokens: 10_000_001, CompletionTokens: 1, TotalTokens: 10_000_002}},
		{name: "ordinary output", usage: dto.Usage{PromptTokens: 1, CompletionTokens: 10_000_001, TotalTokens: 10_000_002}},
		{name: "thinking", usage: dto.Usage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3, CompletionTokenDetails: dto.OutputTokenDetails{ReasoningTokens: 10_000_001}}},
		{name: "cache above adjusted limit", usage: dto.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 1_000_000_001}}},
		{name: "inconsistent total", usage: dto.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 3, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 20_000_000}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.usage.UsageSource, test.usage.UsageSemantic = "upstream", "anthropic"
			assert.False(t, isAuthoritativeTextUsage(nil, info, &test.usage))
		})
	}
}

func TestAdjustedClaudeCacheValidationAllowsIndependentBucketRounding(t *testing.T) {
	info := &relaycommon.RelayInfo{FinalRequestRelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
	// Raw counts read=1, write5m=1 and write1h=9,999,998 total exactly
	// 10,000,000. Three ceil operations produce a combined 12,000,002.
	usage := &dto.Usage{UsageSource: "upstream", UsageSemantic: "anthropic",
		PromptTokensDetails:         dto.InputTokenDetails{CachedTokens: 2, CachedCreationTokens: 12_000_000},
		ClaudeCacheCreation5mTokens: 2, ClaudeCacheCreation1hTokens: 11_999_998}
	assert.True(t, isAuthoritativeTextUsage(nil, info, usage))
	assert.False(t, ValidClaudeTextUsage(usage))
	usage.ClaudeCacheCreation1hTokens++
	usage.PromptTokensDetails.CachedCreationTokens++
	assert.False(t, isAuthoritativeTextUsage(nil, info, usage), "rounding slack remains strictly bounded")
	info.ChannelSetting.ClaudeCacheTokenMultiplier = common.GetPointer(99.99999999)
	usage = &dto.Usage{UsageSource: "upstream", UsageSemantic: "anthropic", PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 1_000_000_000}}
	assert.True(t, isAuthoritativeTextUsage(nil, info, usage))
	usage.PromptTokensDetails.CachedTokens++
	assert.False(t, isAuthoritativeTextUsage(nil, info, usage), "rounding slack never exceeds the configured maximum of 100 times the raw bound")
}

func TestConfiguredClaudeInputOutputMultiplierKeepsLargeUsageAuthoritative(t *testing.T) {
	info := &relaycommon.RelayInfo{FinalRequestRelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: common.GetPointer(100.0)}}}
	usage := &dto.Usage{UsageSource: "upstream", UsageSemantic: "anthropic", PromptTokens: 20_000_000, CompletionTokens: 2000, TotalTokens: 20_002_000}
	assert.True(t, isAuthoritativeTextUsage(nil, info, usage))
	info.ChannelSetting.ClaudeInputOutputTokenMultiplier = nil
	assert.False(t, isAuthoritativeTextUsage(nil, info, usage))
}
