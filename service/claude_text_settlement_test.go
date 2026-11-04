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

func TestClaudeCachedUsageChargesActualTokensAcrossClientProtocols(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
		t.Run(path, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			previousUnit := common.QuotaPerUnit
			common.QuotaPerUnit = 500000
			t.Cleanup(func() { common.QuotaPerUnit = previousUnit })
			billing := &recordingTaskBillingSettler{preConsumed: 2000}
			expr := `p * 2 + c * 4 + cr * 0.2 + cc * 2.5`
			info := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "enterprise-alias",
				RequestURLPath: path, FinalRequestRelayFormat: types.RelayFormatClaude,
				StartTime: time.Now(), IsStream: true, Billing: billing,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData:   types.PriceData{QuotaToPreConsume: 2000, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{
					BillingMode: billingexpr.BillingModeTieredExpr, ExprString: expr,
					ExprHash: billingexpr.ExprHashString(expr), GroupRatio: 1, QuotaPerUnit: 500000,
				},
			}
			info.SetEstimatePromptTokens(50000)
			info.EnableStreamRecovery()
			info.MarkStreamAccepted()
			info.MarkStreamTerminalUsage()
			t.Cleanup(info.FinishStreamRecovery)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, nil)
			usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
				UsageSource: "anthropic", UsageSemantic: "anthropic",
				PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 10000, CachedCreationTokens: 200}}

			require.NoError(t, postTextConsumeQuota(c, info, usage, nil))
			assert.Equal(t, []int{1390}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", 101).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, 1390, logs[0].Quota)
			assert.Equal(t, 20, logs[0].CompletionTokens)
			assert.Contains(t, logs[0].Other, `"usage_source":"anthropic"`)
			assert.Contains(t, logs[0].Other, `"cache_tokens":10000`)
			assert.NotContains(t, logs[0].Other, `"estimated_cache_assumed"`)
		})
	}
}

func TestClaudeTextUsageValidationPreservesExclusiveCacheSemantics(t *testing.T) {
	for _, test := range []struct {
		name  string
		usage *dto.Usage
		valid bool
	}{
		{name: "cache-only input", usage: &dto.Usage{PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 10000}}, valid: true},
		{name: "cache write split", usage: &dto.Usage{CompletionTokens: 20, TotalTokens: 20, ClaudeCacheCreation5mTokens: 10000, ClaudeCacheCreation1hTokens: 2000}, valid: true},
		{name: "empty terminal", usage: &dto.Usage{}},
		{name: "negative input", usage: &dto.Usage{PromptTokens: -1, CompletionTokens: 20}},
		{name: "negative cache", usage: &dto.Usage{PromptTokens: 100, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: -1}}},
		{name: "negative cache write", usage: &dto.Usage{PromptTokens: 100, PromptTokensDetails: dto.InputTokenDetails{CachedCreationTokens: -1}}},
		{name: "inconsistent total", usage: &dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 500}},
		{name: "inconsistent input alias", usage: &dto.Usage{PromptTokens: 100, InputTokens: 200, CompletionTokens: 20}},
		{name: "combined input exceeds bound", usage: &dto.Usage{PromptTokens: 1000000, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 9500000}}},
		{name: "split cache exceeds bound", usage: &dto.Usage{ClaudeCacheCreation5mTokens: 6000000, ClaudeCacheCreation1hTokens: 6000000}},
	} {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.valid, ValidClaudeTextUsage(test.usage))
		})
	}
}

func TestClaudeModelOnOpenAIChannelDoesNotUsePlaceholderBilling(t *testing.T) {
	for _, name := range []string{"claude-opus-4-6", "anthropic/claude-opus-4-6", "us.anthropic.claude-sonnet-4-6"} {
		t.Run(name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			info := &relaycommon.RelayInfo{UserId: 101, TokenId: 301, OriginModelName: name,
				RequestURLPath: "/v1/chat/completions", FinalRequestRelayFormat: types.RelayFormatOpenAI,
				StartTime: time.Now(), Billing: billing, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 2, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
			info.SetEstimatePromptTokens(400)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			require.NoError(t, postTextConsumeQuota(c, info, &dto.Usage{UsageSource: "estimated"}, nil))
			assert.Equal(t, []int{0}, billing.settled)
			var log model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", 101).First(&log).Error)
			assert.Zero(t, log.Quota)
			assert.Zero(t, log.CompletionTokens)
			assert.NotContains(t, log.Other, `"estimated_cache_assumed"`)
		})
	}
}
