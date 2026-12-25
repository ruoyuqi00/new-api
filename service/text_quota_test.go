package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPTTextMalformedUsageIsNeverAuthoritative(t *testing.T) {
	info := &relaycommon.RelayInfo{RequestURLPath: "/v1/responses"}
	usage := &dto.Usage{
		PromptTokens:     math.MaxInt,
		CompletionTokens: 1,
		TotalTokens:      math.MaxInt,
		UsageSource:      "upstream",
	}

	require.False(t, isAuthoritativeTextUsage(nil, info, usage))
}

func TestGPTTextUsageValidationDoesNotChangeImageSettlement(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("image_generation_call", true)
	info := &relaycommon.RelayInfo{RequestURLPath: "/v1/responses"}
	usage := &dto.Usage{
		PromptTokens:     10_000_001,
		CompletionTokens: 1,
		TotalTokens:      10_000_002,
		UsageSource:      "upstream",
	}

	require.True(t, isAuthoritativeTextUsage(ctx, info, usage))
}

func TestNormalizeTextSettlementUsageOnlyAddsPlaceholderForEstimatedGPTText(t *testing.T) {
	authoritative := &dto.Usage{
		PromptTokens: 400,
		TotalTokens:  400,
		UsageSource:  "upstream",
	}

	gotAuthoritative := normalizeTextSettlementUsage(nil, authoritative, true, true)
	require.Equal(t, 0, gotAuthoritative.CompletionTokens)
	require.Equal(t, 400, gotAuthoritative.TotalTokens)
	require.Equal(t, "upstream", gotAuthoritative.UsageSource)

	gotEstimated := normalizeTextSettlementUsage(nil, &dto.Usage{
		PromptTokens: 400,
		TotalTokens:  400,
		UsageSource:  "estimated",
	}, false, true)
	require.Equal(t, 1, gotEstimated.CompletionTokens)
	require.Equal(t, 401, gotEstimated.TotalTokens)
	require.Equal(t, "estimated", gotEstimated.UsageSource)
	require.Equal(t, 400, gotEstimated.PromptCacheHitTokens)
	require.Equal(t, 400, gotEstimated.PromptTokensDetails.CachedTokens)
	require.NotNil(t, gotEstimated.InputTokensDetails)
	require.Equal(t, 400, gotEstimated.InputTokensDetails.CachedTokens)
}

func TestClaudeMessagesUnconfirmedUsageDoesNotCharge(t *testing.T) {
	tests := []struct {
		name   string
		settle func(*gin.Context, *relaycommon.RelayInfo) error
	}{
		{
			name: "ordinary response with estimated usage",
			settle: func(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) error {
				return postTextConsumeQuota(ctx, relayInfo, &dto.Usage{
					PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420,
					UsageSource: "estimated", UsageSemantic: "anthropic",
				}, nil)
			},
		},
		{
			name: "ordinary response without usage fields",
			settle: func(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) error {
				return postTextConsumeQuota(ctx, relayInfo, &dto.Usage{}, nil)
			},
		},
		{
			name: "accepted stream without terminal usage",
			settle: func(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) error {
				relayInfo.IsStream = true
				relayInfo.EnableStreamRecovery()
				relayInfo.MarkStreamAccepted()
				defer relayInfo.FinishStreamRecovery()
				return SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
					PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420,
					UsageSource: "estimated", UsageSemantic: "anthropic",
				})
			},
		},
		{
			name: "ambiguous upstream submission",
			settle: func(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) error {
				relayInfo.SetEstimatePromptTokens(400)
				attempt := relayInfo.BeginUpstreamRequestAttempt()
				attempt.MarkRequestWritten()
				attempt.MarkAmbiguousIfPotentiallySent()
				return SettleAmbiguousTextBilling(ctx, relayInfo)
			},
		},
	}

	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
		for _, tt := range tests {
			t.Run(path+"/"+tt.name, func(t *testing.T) {
				truncate(t)
				seedUser(t, 101, 0)
				seedChannel(t, 201)
				billing := &recordingTaskBillingSettler{preConsumed: 1250}
				relayInfo := &relaycommon.RelayInfo{
					UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "claude-test",
					RequestURLPath: path, FinalRequestRelayFormat: types.RelayFormatClaude,
					StartTime: time.Now(), Billing: billing,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
					PriceData: types.PriceData{
						ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
						GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
					},
				}
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, path, nil)

				require.NoError(t, tt.settle(ctx, relayInfo))
				require.Equal(t, []int{0}, billing.settled)

				var logs []model.Log
				require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
				if tt.name == "ambiguous upstream submission" {
					require.Empty(t, logs)
					return
				}
				require.Len(t, logs, 1)
				require.Zero(t, logs[0].Quota)
				require.Contains(t, logs[0].Other, `"usage_unconfirmed":true`)
				require.Contains(t, logs[0].Other, `"unconfirmed_usage_charge_refunded":true`)
				require.Contains(t, logs[0].Content, "unconfirmed Claude Messages usage; pre-consumed quota refunded")
			})
		}
	}
}

func TestClaudeMessagesAuthoritativeUsageStillChargesActualTokens(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "claude-test",
		RequestURLPath: "/v1/messages", FinalRequestRelayFormat: types.RelayFormatClaude,
		StartTime: time.Now(), Billing: billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	require.NoError(t, postTextConsumeQuota(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420,
		UsageSource: "upstream", UsageSemantic: "anthropic",
	}, nil))
	require.Equal(t, []int{440}, billing.settled)

	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 440, logs[0].Quota)
	require.NotContains(t, logs[0].Other, `"unconfirmed_usage_charge_refunded":true`)
}

func TestShouldObserveConfirmedChannelAffinityUsage(t *testing.T) {
	tests := []struct {
		name       string
		canceled   bool
		relayInfo  *relaycommon.RelayInfo
		usage      *dto.Usage
		wantResult bool
	}{
		{
			name:       "non-stream success",
			relayInfo:  &relaycommon.RelayInfo{RequestURLPath: "/v1/other"},
			usage:      &dto.Usage{},
			wantResult: true,
		},
		{
			name:      "client canceled",
			canceled:  true,
			relayInfo: &relaycommon.RelayInfo{},
			usage:     &dto.Usage{},
		},
		{
			name: "stream completed",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:       true,
				RequestURLPath: "/v1/other",
				StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonDone, false),
			},
			usage:      &dto.Usage{},
			wantResult: true,
		},
		{
			name: "stream without terminal status",
			relayInfo: &relaycommon.RelayInfo{
				IsStream: true,
			},
			usage: &dto.Usage{},
		},
		{
			name: "responses stream missing terminal usage",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:                      true,
				RequestURLPath:                "/v1/responses",
				RelayFormat:                   types.RelayFormatOpenAIResponses,
				StreamStatus:                  streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonDone, false),
				StreamTerminalMarkersRequired: true,
				StreamTerminalSuccess:         true,
			},
			usage: &dto.Usage{PromptTokens: 100},
		},
		{
			name: "responses stream exact terminal usage",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:                      true,
				RequestURLPath:                "/v1/responses",
				RelayFormat:                   types.RelayFormatOpenAIResponses,
				StreamStatus:                  streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonDone, false),
				StreamTerminalMarkersRequired: true,
				StreamTerminalSuccess:         true,
				StreamTerminalUsageSeen:       true,
			},
			usage:      &dto.Usage{PromptTokens: 100, CompletionTokens: 1, TotalTokens: 101},
			wantResult: true,
		},
		{
			name: "responses adapter authoritative usage",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:       true,
				RequestURLPath: "/v1/other",
				RelayFormat:    types.RelayFormatOpenAIResponses,
				StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonDone, false),
			},
			usage:      &dto.Usage{PromptTokens: 100},
			wantResult: true,
		},
		{
			name: "stream client gone",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:     true,
				StreamStatus: streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonClientGone, false),
			},
			usage: &dto.Usage{},
		},
		{
			name: "stream eof with incomplete error",
			relayInfo: &relaycommon.RelayInfo{
				IsStream:     true,
				StreamStatus: streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonEOF, true),
			},
			usage: &dto.Usage{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			requestCtx, cancel := context.WithCancel(context.Background())
			if tt.canceled {
				cancel()
			} else {
				t.Cleanup(cancel)
			}
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(requestCtx)

			require.Equal(t, tt.wantResult, shouldObserveConfirmedChannelAffinityUsage(ctx, tt.relayInfo, tt.usage))
		})
	}
}

func streamStatusForAffinityUsageTest(reason relaycommon.StreamEndReason, withError bool) *relaycommon.StreamStatus {
	status := relaycommon.NewStreamStatus()
	status.SetEndReason(reason, nil)
	if withError {
		status.RecordError("upstream stream ended before completion")
	}
	return status
}

func TestCalculateTextQuotaSummaryUnifiedForClaudeSemantic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 200,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         100,
			CachedCreationTokens: 50,
		},
		ClaudeCacheCreation5mTokens: 10,
		ClaudeCacheCreation1hTokens: 20,
	}

	priceData := types.PriceData{
		ModelRatio:           1,
		CompletionRatio:      2,
		CacheRatio:           0.1,
		CacheCreationRatio:   1.25,
		CacheCreation5mRatio: 1.25,
		CacheCreation1hRatio: 2,
		GroupRatioInfo: types.GroupRatioInfo{
			GroupRatio: 1,
		},
	}

	chatRelayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData:               priceData,
		StartTime:               time.Now(),
	}
	messageRelayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatClaude,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData:               priceData,
		StartTime:               time.Now(),
	}

	chatSummary := calculateTextQuotaSummary(ctx, chatRelayInfo, usage)
	messageSummary := calculateTextQuotaSummary(ctx, messageRelayInfo, usage)

	require.Equal(t, messageSummary.Quota, chatSummary.Quota)
	require.Equal(t, messageSummary.CacheCreationTokens5m, chatSummary.CacheCreationTokens5m)
	require.Equal(t, messageSummary.CacheCreationTokens1h, chatSummary.CacheCreationTokens1h)
	require.True(t, chatSummary.IsClaudeUsageSemantic)
	require.Equal(t, 1488, chatSummary.Quota)
}

func TestCalculateTextQuotaSummaryUsesSplitClaudeCacheCreationRatios(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData: types.PriceData{
			ModelRatio:           1,
			CompletionRatio:      1,
			CacheRatio:           0,
			CacheCreationRatio:   1,
			CacheCreation5mRatio: 2,
			CacheCreation1hRatio: 3,
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: 1,
			},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 0,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedCreationTokens: 10,
		},
		ClaudeCacheCreation5mTokens: 2,
		ClaudeCacheCreation1hTokens: 3,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// 100 + remaining(5)*1 + 2*2 + 3*3 = 118
	require.Equal(t, 118, summary.Quota)
}

func TestCalculateTextQuotaSummaryUsesAnthropicUsageSemanticFromUpstreamUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			ModelRatio:           1,
			CompletionRatio:      2,
			CacheRatio:           0.1,
			CacheCreationRatio:   1.25,
			CacheCreation5mRatio: 1.25,
			CacheCreation1hRatio: 2,
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: 1,
			},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 200,
		UsageSemantic:    "anthropic",
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         100,
			CachedCreationTokens: 50,
		},
		ClaudeCacheCreation5mTokens: 10,
		ClaudeCacheCreation1hTokens: 20,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	require.True(t, summary.IsClaudeUsageSemantic)
	require.Equal(t, "anthropic", summary.UsageSemantic)
	require.Equal(t, 1488, summary.Quota)
}

func TestCacheWriteTokensTotal(t *testing.T) {
	t.Run("split cache creation", func(t *testing.T) {
		summary := textQuotaSummary{
			CacheCreationTokens:   50,
			CacheCreationTokens5m: 10,
			CacheCreationTokens1h: 20,
		}
		require.Equal(t, 50, cacheWriteTokensTotal(summary))
	})

	t.Run("legacy cache creation", func(t *testing.T) {
		summary := textQuotaSummary{CacheCreationTokens: 50}
		require.Equal(t, 50, cacheWriteTokensTotal(summary))
	})

	t.Run("split cache creation without aggregate remainder", func(t *testing.T) {
		summary := textQuotaSummary{
			CacheCreationTokens5m: 10,
			CacheCreationTokens1h: 20,
		}
		require.Equal(t, 30, cacheWriteTokensTotal(summary))
	})
}

func TestCalculateTextQuotaSummaryHandlesLegacyClaudeDerivedOpenAIUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			ModelRatio:           1,
			CompletionRatio:      5,
			CacheRatio:           0.1,
			CacheCreationRatio:   1.25,
			CacheCreation5mRatio: 1.25,
			CacheCreation1hRatio: 2,
			GroupRatioInfo:       types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     62,
		CompletionTokens: 95,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 3544,
		},
		ClaudeCacheCreation5mTokens: 586,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// 62 + 3544*0.1 + 586*1.25 + 95*5 = 1624.9 => 1624
	require.Equal(t, 1624, summary.Quota)
}

func TestCalculateTextQuotaSummarySeparatesOpenRouterCacheReadFromPromptBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "openai/gpt-4.1",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			ModelRatio:         1,
			CompletionRatio:    1,
			CacheRatio:         0.1,
			CacheCreationRatio: 1.25,
			GroupRatioInfo:     types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 2432,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// OpenRouter OpenAI-format display keeps prompt_tokens as total input,
	// but billing still separates normal input from cache read tokens.
	// quota = (2604 - 2432) + 2432*0.1 + 383 = 798.2 => 798
	require.Equal(t, 2604, summary.PromptTokens)
	require.Equal(t, 798, summary.Quota)
}

func TestCalculateTextQuotaSummarySeparatesOpenRouterCacheCreationFromPromptBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "openai/gpt-4.1",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			ModelRatio:         1,
			CompletionRatio:    1,
			CacheCreationRatio: 1.25,
			GroupRatioInfo:     types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedCreationTokens: 100,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// prompt_tokens is still logged as total input, but cache creation is billed separately.
	// quota = (2604 - 100) + 100*1.25 + 383 = 3012
	require.Equal(t, 2604, summary.PromptTokens)
	require.Equal(t, 3012, summary.Quota)
}

func TestCalculateTextQuotaSummaryKeepsPrePRClaudeOpenRouterBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "anthropic/claude-3.7-sonnet",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			ModelRatio:         1,
			CompletionRatio:    1,
			CacheRatio:         0.1,
			CacheCreationRatio: 1.25,
			GroupRatioInfo:     types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 2432,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// Pre-PR PostClaudeConsumeQuota behavior for OpenRouter:
	// prompt = 2604 - 2432 = 172
	// quota = 172 + 2432*0.1 + 383 = 798.2 => 798
	require.True(t, summary.IsClaudeUsageSemantic)
	require.Equal(t, 172, summary.PromptTokens)
	require.Equal(t, 798, summary.Quota)
}

func TestComposeTieredTextQuotaKeepsToolCallSurcharges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Set("image_generation_call", true)
	ctx.Set("image_generation_call_quality", "low")
	ctx.Set("image_generation_call_size", "1024x1024")

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "o1",
		PriceData: types.PriceData{
			ModelRatio:      1,
			CompletionRatio: 1,
			GroupRatioInfo:  types.GroupRatioInfo{GroupRatio: 1},
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
				dto.BuildInToolWebSearchPreview: &relaycommon.BuildInToolInfo{
					CallCount: 1,
				},
				dto.BuildInToolFileSearch: &relaycommon.BuildInToolInfo{
					CallCount: 2,
				},
			},
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			GroupRatio:                1,
			EstimatedQuotaBeforeGroup: 1000,
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 50,
		TotalTokens:      150,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
	quota := composeTieredTextQuota(relayInfo, summary, 1000, &billingexpr.TieredResult{
		ActualQuotaBeforeGroup: 1000,
		ActualQuotaAfterGroup:  1000,
	})

	require.Equal(t, int64(13000), summary.ToolCallSurchargeQuota.Round(0).IntPart())
	require.Equal(t, 14000, quota)
}

func TestCalculateTextQuotaSummaryBillsCurrentWebSearchTool(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "gpt-4.1",
		PriceData: types.PriceData{
			ModelRatio:      1,
			CompletionRatio: 1,
			GroupRatioInfo:  types.GroupRatioInfo{GroupRatio: 0.2},
		},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
				dto.BuildInToolWebSearch: {CallCount: 1},
			},
		},
		StartTime: time.Now(),
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, &dto.Usage{
		PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2,
	})

	require.Equal(t, 1, summary.WebSearchCallCount)
	require.Equal(t, 10.0, summary.WebSearchPrice)
	require.Equal(t, int64(1_000), summary.ToolCallSurchargeQuota.Round(0).IntPart())
}

func TestCalculateTextQuotaSummaryDoesNotDoubleBillThinkingBreakdown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "claude-fable-5-1",
		PriceData: types.PriceData{
			ModelRatio:      5,
			CompletionRatio: 5,
			GroupRatioInfo:  types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}
	baseUsage := &dto.Usage{
		PromptTokens: 1_000, CompletionTokens: 10_000, TotalTokens: 11_000,
		UsageSemantic: "anthropic",
	}
	thinkingUsage := *baseUsage
	thinkingUsage.CompletionTokenDetails.ReasoningTokens = 8_000

	withoutBreakdown := calculateTextQuotaSummary(ctx, relayInfo, baseUsage)
	withBreakdown := calculateTextQuotaSummary(ctx, relayInfo, &thinkingUsage)

	require.Equal(t, withoutBreakdown.Quota, withBreakdown.Quota)
	require.Equal(t, 10_000, withBreakdown.CompletionTokens)
}

func TestCalculateTextQuotaSummaryImageGenerationOnlyBillingForGPTImage2(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Set("image_generation_call", true)
	ctx.Set("image_generation_call_quality", "high")
	ctx.Set("image_generation_call_size", "1024x1024")

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "gpt-image-2",
		PriceData: types.PriceData{
			ModelPrice:                  0.01,
			UsePrice:                    true,
			GroupRatioInfo:              types.GroupRatioInfo{GroupRatio: 0.5},
			CompletionRatio:             1,
			ImageResolutionPricingModel: "gpt-image-2",
			ImageResolutionTier:         "1k",
			ImageResolutionUnitPrice:    0.01,
			ImageResolutionImageCount:   1,
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2309,
		CompletionTokens: 48,
		TotalTokens:      2357,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	require.True(t, summary.ImageGenerationOnlyBilling)
	require.Equal(t, 0.0, summary.ModelPrice)
	require.Equal(t, 0.0, summary.CompletionRatio)
	require.InDelta(t, 0.01, summary.ImageGenerationCallPrice, 1e-12)
	require.Equal(t, 2500, summary.Quota)
}

func TestImageGenerationOnlyBillingRecognizesGPTImage2Aliases(t *testing.T) {
	require.True(t, isImageGenerationOnlyBillingModel("gpt-image-2-1k"))
	require.True(t, isImageGenerationOnlyBillingModel("openai/gpt-image-2-4k"))
	require.False(t, isImageGenerationOnlyBillingModel("gpt-image-1.5"))
}

func TestCalculateTextQuotaSummaryBillsOpenAICacheWriteTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "gpt-5.1",
		PriceData: types.PriceData{
			ModelRatio:         1,
			CompletionRatio:    2,
			CacheRatio:         0.1,
			CacheCreationRatio: 1.25,
			GroupRatioInfo:     types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	t.Run("uncached remainder stays positive", func(t *testing.T) {
		usage := &dto.Usage{
			PromptTokens:     1473,
			CompletionTokens: 19,
			PromptTokensDetails: dto.InputTokenDetails{
				CacheWriteTokens: 1470,
			},
		}

		summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
		require.Equal(t, 1470, summary.CacheCreationTokens)
		require.Equal(t, 1879, summary.Quota)
	})

	t.Run("overlapping prefixes clamp uncached remainder", func(t *testing.T) {
		usage := &dto.Usage{
			PromptTokens:     3619,
			CompletionTokens: 36,
			PromptTokensDetails: dto.InputTokenDetails{
				CachedTokens:     2921,
				CacheWriteTokens: 3616,
			},
		}

		summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
		require.Equal(t, 3616, summary.CacheCreationTokens)
		require.Equal(t, 4884, summary.Quota)
	})
}

func TestComposeTieredTextQuotaFallbackKeepsToolCallSurcharges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Set("claude_web_search_requests", 2)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			ModelRatio:      1,
			CompletionRatio: 1,
			GroupRatioInfo:  types.GroupRatioInfo{GroupRatio: 1.25},
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			GroupRatio:                1.25,
			EstimatedQuotaBeforeGroup: 1000,
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 50,
		TotalTokens:      150,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
	quota := composeTieredTextQuota(relayInfo, summary, 1250, nil)

	require.Equal(t, int64(12500), summary.ToolCallSurchargeQuota.Round(0).IntPart())
	require.Equal(t, 13750, quota)
}

func TestComposeTieredTextQuotaErrorFallbackUsesPreConsumedQuota(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Set("claude_web_search_requests", 2)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			ModelRatio:      1,
			CompletionRatio: 1,
			GroupRatioInfo:  types.GroupRatioInfo{GroupRatio: 1.25},
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			GroupRatio:                1.25,
			EstimatedQuotaBeforeGroup: 1000,
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 50,
		TotalTokens:      150,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// tieredResult=nil simulates a settlement error where TryTieredSettle
	// falls back to FinalPreConsumedQuota (2000), which differs from
	// EstimatedQuotaBeforeGroup * GroupRatio (1250).
	preConsumedFallback := 2000
	quota := composeTieredTextQuota(relayInfo, summary, preConsumedFallback, nil)

	require.Equal(t, int64(12500), summary.ToolCallSurchargeQuota.Round(0).IntPart())
	require.Equal(t, 14500, quota)
}

func TestComposeTieredTextQuotaSaturatesFallbackTotal(t *testing.T) {
	summary := textQuotaSummary{
		ToolCallSurchargeQuota: decimal.NewFromInt(100),
	}

	quota := composeTieredTextQuota(&relaycommon.RelayInfo{}, summary, math.MaxInt32-50, nil)

	require.Equal(t, math.MaxInt32, quota)
}

func TestComposeTieredTextQuotaSaturatesTieredResultTotal(t *testing.T) {
	relayInfo := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			GroupRatio: 1,
		},
	}
	summary := textQuotaSummary{
		ToolCallSurchargeQuota: decimal.NewFromInt(100),
	}

	quota := composeTieredTextQuota(relayInfo, summary, 0, &billingexpr.TieredResult{
		ActualQuotaBeforeGroup: float64(math.MaxInt32 - 50),
	})

	require.Equal(t, math.MaxInt32, quota)
}

func TestApplyPreConsumedQuotaFloor(t *testing.T) {
	tests := []struct {
		name          string
		relayInfo     *relaycommon.RelayInfo
		calculated    int
		wantQuota     int
		wantPreserved bool
	}{
		{
			name: "incomplete accepted stream keeps pre-consumed quota",
			relayInfo: &relaycommon.RelayInfo{
				PreservePreConsumedQuota: true,
				FinalPreConsumedQuota:    1000,
			},
			calculated:    250,
			wantQuota:     1000,
			wantPreserved: true,
		},
		{
			name: "higher actual charge remains unchanged",
			relayInfo: &relaycommon.RelayInfo{
				PreservePreConsumedQuota: true,
				FinalPreConsumedQuota:    1000,
			},
			calculated: 1250,
			wantQuota:  1250,
		},
		{
			name: "unconfirmed terminal usage cannot raise charge above frozen reservation",
			relayInfo: &relaycommon.RelayInfo{
				PreservePreConsumedQuota:      true,
				FinalPreConsumedQuota:         1000,
				StreamTerminalMarkersRequired: true,
			},
			calculated: 2500,
			wantQuota:  2500,
		},
		{
			name: "trusted billing uses frozen price estimate when no quota was reserved",
			relayInfo: &relaycommon.RelayInfo{
				PreservePreConsumedQuota:      true,
				StreamTerminalMarkersRequired: true,
				PriceData:                     types.PriceData{QuotaToPreConsume: 1400},
			},
			calculated: 2500,
			wantQuota:  2500,
		},
		{
			name: "current tiered estimate is the frozen reservation",
			relayInfo: &relaycommon.RelayInfo{
				PreservePreConsumedQuota:      true,
				StreamTerminalMarkersRequired: true,
				PriceData:                     types.PriceData{QuotaToPreConsume: 1400},
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{
					BillingMode:              "tiered_expr",
					EstimatedQuotaAfterGroup: 900,
				},
			},
			calculated: 2500,
			wantQuota:  2500,
		},
		{
			name: "ordinary stream can settle below pre-consume",
			relayInfo: &relaycommon.RelayInfo{
				FinalPreConsumedQuota: 1000,
			},
			calculated: 250,
			wantQuota:  250,
		},
		{
			name:       "nil relay info",
			calculated: 250,
			wantQuota:  250,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			quota, preserved := applyPreConsumedQuotaFloor(tt.relayInfo, tt.calculated)

			require.Equal(t, tt.wantQuota, quota)
			require.Equal(t, tt.wantPreserved, preserved)
		})
	}
}

func TestAmbiguousTextSubmissionReleasesReservationWithoutConsumption(t *testing.T) {
	for _, test := range []struct {
		name, path, model string
		format            types.RelayFormat
		perCall           bool
	}{
		{name: "GPT ratio", path: "/v1/responses", model: "gpt-test"},
		{name: "GPT fixed call", path: "/v1/chat/completions", model: "gpt-test", perCall: true},
		{name: "Gemini native", path: "/v1beta/models/gemini-test:generateContent", model: "gemini-test", format: types.RelayFormatGemini},
		{name: "Claude", path: "/v1/messages", model: "claude-test", format: types.RelayFormatClaude},
	} {
		t.Run(test.name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			info := &relaycommon.RelayInfo{UserId: 101, TokenId: 301, OriginModelName: test.model, UsingGroup: "default", RequestURLPath: test.path, RelayFormat: test.format, StartTime: time.Now(), Billing: billing, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201}, PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
			if test.perCall {
				info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: billingexpr.BillingModePerCallExpr, ExprString: `tier("call",1)`, ExprHash: billingexpr.ExprHashString(`tier("call",1)`), QuotaPerUnit: 500000, GroupRatio: 1, EstimatedQuotaAfterGroup: 1250}
			}
			info.SetEstimatePromptTokens(3200)
			attempt := info.BeginUpstreamRequestAttempt()
			attempt.MarkRequestWritten()
			attempt.MarkAmbiguousIfPotentiallySent()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, test.path, nil)
			require.NoError(t, SettleAmbiguousTextBilling(c, info))
			assert.Equal(t, []int{0}, billing.settled)
			assert.False(t, info.PreservePreConsumedQuota)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", 101).Find(&logs).Error)
			assert.Empty(t, logs, "an unconfirmed failed submission must not create a consume record")
			var user model.User
			require.NoError(t, model.DB.First(&user, 101).Error)
			assert.Zero(t, user.UsedQuota)
			assert.Zero(t, user.RequestCount)
			var channel model.Channel
			require.NoError(t, model.DB.First(&channel, 201).Error)
			assert.Zero(t, channel.UsedQuota)
		})
	}
}

func TestAmbiguousMediaSubmissionKeepsExistingEstimatedSettlement(t *testing.T) {
	for _, test := range []struct {
		name, path, model, upstreamModel string
		request                          *dto.OpenAIResponsesRequest
	}{
		{name: "Responses image tool", path: "/v1/responses", model: "gpt-test", request: &dto.OpenAIResponsesRequest{Tools: []byte(`[{"type":"image_generation"}]`)}},
		{name: "Chat image model", path: "/v1/chat/completions", model: "gemini-flash-image"},
		{name: "Chat mapped image model", path: "/v1/chat/completions", model: "custom-model", upstreamModel: "gemini-flash-image"},
	} {
		t.Run(test.name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			info := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, OriginModelName: test.model, UsingGroup: "default", RequestURLPath: test.path,
				StartTime: time.Now(), Billing: billing, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201, UpstreamModelName: test.upstreamModel},
				PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 1, CacheRatio: 0.1, QuotaToPreConsume: 1250, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
			}
			if test.request != nil {
				info.Request = test.request
			}
			info.SetEstimatePromptTokens(3200)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, test.path, nil)
			require.NoError(t, SettleAmbiguousTextBilling(c, info))
			assert.Equal(t, []int{321}, billing.settled)
			assert.True(t, info.PreservePreConsumedQuota)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", 101).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, 321, logs[0].Quota)
		})
	}
}

func TestAmbiguousTextBillingDoesNotRecordConsumptionWhenSettlementFails(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{settleErr: errors.New("settlement failed")}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		StartTime: time.Now(), Billing: billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData:   types.PriceData{QuotaToPreConsume: 1250, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	attempt := relayInfo.BeginUpstreamRequestAttempt()
	attempt.MarkRequestWritten()
	attempt.MarkAmbiguousIfPotentiallySent()
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	err := SettleAmbiguousTextBilling(ctx, relayInfo)

	require.Error(t, err)
	require.Equal(t, []int{0}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Empty(t, logs)
	var user model.User
	require.NoError(t, model.DB.First(&user, relayInfo.UserId).Error)
	require.Zero(t, user.UsedQuota)
	var channel model.Channel
	require.NoError(t, model.DB.First(&channel, relayInfo.ChannelId).Error)
	require.Zero(t, channel.UsedQuota)
}

func TestAcceptedStreamBillingDoesNotRecordConsumptionWhenSettlementFails(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250, settleErr: errors.New("settlement failed")}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		StartTime: time.Now(), Billing: billing, FinalPreConsumedQuota: 1250,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.SetEstimatePromptTokens(400)
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{})

	require.Error(t, err)
	require.Equal(t, []int{1}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Empty(t, logs)
	var user model.User
	require.NoError(t, model.DB.First(&user, relayInfo.UserId).Error)
	require.Zero(t, user.UsedQuota)
	var channel model.Channel
	require.NoError(t, model.DB.First(&channel, relayInfo.ChannelId).Error)
	require.Zero(t, channel.UsedQuota)
}

func TestGPTTextEstimatedSettlementUsesObservedTokensInsteadOfReservation(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)

	tests := []struct {
		name  string
		path  string
		usage *dto.Usage
		want  int
	}{
		{
			name: "observed prompt and completion estimate",
			path: "/v1/responses",
			usage: &dto.Usage{
				PromptTokens:     400,
				CompletionTokens: 20,
				UsageSource:      "estimated",
			},
			want: 80,
		},
		{
			name:  "zero token estimate",
			path:  "/v1/responses",
			usage: &dto.Usage{UsageSource: "estimated"},
			want:  0,
		},
		{
			name: "chat completions uses the same estimate rule",
			path: "/v1/chat/completions",
			usage: &dto.Usage{
				PromptTokens:     400,
				CompletionTokens: 20,
				UsageSource:      "estimated",
			},
			want: 80,
		},
		{
			name: "unconfirmed cache details are not treated as authoritative",
			path: "/v1/responses",
			usage: &dto.Usage{
				PromptTokens:     400,
				CompletionTokens: 20,
				UsageSource:      "estimated",
				PromptTokensDetails: dto.InputTokenDetails{
					CachedTokens: 111,
				},
				InputTokensDetails: &dto.InputTokenDetails{CachedTokens: 111},
			},
			want: 80,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			relayInfo := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
				RequestURLPath: tt.path,
				StartTime:      time.Now(),
				Billing:        billing,
				ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData: types.PriceData{
					ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1, QuotaToPreConsume: 1250,
					GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
				},
			}
			relayInfo.EnableStreamRecovery()
			relayInfo.MarkStreamAccepted()
			t.Cleanup(relayInfo.FinishStreamRecovery)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, tt.path, nil)

			err := SettleAcceptedTextBilling(ctx, relayInfo, tt.usage)

			require.NoError(t, err)
			require.Equal(t, []int{tt.want}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, tt.want, logs[0].Quota)
			require.Contains(t, logs[0].Other, fmt.Sprintf(`"cache_tokens":%d`, tt.usage.PromptTokens))
			require.Contains(t, logs[0].Other, `"estimated_cache_assumed":true`)
			require.NotContains(t, logs[0].Other, `"settled_from_reservation":true`)

			require.NoError(t, model.DB.Exec("UPDATE users SET used_quota = 0, request_count = 0 WHERE id = ?", relayInfo.UserId).Error)
			require.NoError(t, model.DB.Exec("UPDATE channels SET used_quota = 0 WHERE id = ?", relayInfo.ChannelId).Error)
			require.NoError(t, model.LOG_DB.Exec("DELETE FROM logs").Error)
		})
	}
}

func TestGPTTextEstimatedSettlementCountsAsAffinityCacheHit(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath:          "/v1/responses",
		FinalRequestRelayFormat: types.RelayFormatOpenAIResponses,
		StartTime:               time.Now(),
		Billing:                 billing,
		ChannelMeta:             &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	defer relayInfo.FinishStreamRecovery()
	ctx := buildChannelAffinityStatsContextForTest("estimated_cache", "default", "estimated-cache-fp")
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	require.NoError(t, SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "estimated",
	}))

	stats := GetChannelAffinityUsageCacheStats("estimated_cache", "default", "estimated-cache-fp")
	require.EqualValues(t, 1, stats.Total)
	require.EqualValues(t, 1, stats.Hit)
	require.EqualValues(t, 400, stats.CachedTokens)
	require.Zero(t, stats.Unknown)
}

func TestUnconfirmedAcceptedTextStreamsSettleObservedUsage(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)

	for _, reason := range []relaycommon.StreamEndReason{
		relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonHandlerStop,
	} {
		t.Run(string(reason), func(t *testing.T) {
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			relayInfo := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
				RequestURLPath: "/v1/responses",
				StartTime:      time.Now(),
				IsStream:       true,
				StreamStatus:   streamStatusForAffinityUsageTest(reason, true),
				Billing:        billing,
				ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData: types.PriceData{
					ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
					GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
				},
			}
			relayInfo.EnableStreamRecovery()
			relayInfo.MarkStreamAccepted()
			t.Cleanup(relayInfo.FinishStreamRecovery)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

			err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
				PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "estimated",
			})

			require.NoError(t, err)
			assert.Equal(t, []int{40}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, 40, logs[0].Quota)
			require.Contains(t, logs[0].Other, `"usage_unconfirmed":true`)
			assert.NotContains(t, logs[0].Other, `"settled_from_reservation":true`)
			require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)

			require.NoError(t, model.DB.Exec("UPDATE users SET used_quota = 0, request_count = 0 WHERE id = ?", relayInfo.UserId).Error)
			require.NoError(t, model.DB.Exec("UPDATE channels SET used_quota = 0 WHERE id = ?", relayInfo.ChannelId).Error)
			require.NoError(t, model.LOG_DB.Exec("DELETE FROM logs").Error)
		})
	}
}

func TestAcceptedDisconnectDoesNotBillMaximumOutputBudget(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })

	for _, tc := range []struct {
		name  string
		path  string
		usage *dto.Usage
		want  int
	}{
		{
			name:  "estimated usage only charges observed cache input and placeholder output",
			path:  "/v1/responses",
			usage: &dto.Usage{PromptTokens: 19148, CompletionTokens: 1, TotalTokens: 19149, UsageSource: "estimated"},
			want:  46,
		},
		{
			name: "missing usage uses observed input instead of reserved output budget",
			path: "/v1/responses",
			want: 46,
		},
		{
			name: "authoritative usage still charges actual input output and cache",
			path: "/v1/responses",
			usage: &dto.Usage{
				PromptTokens: 19148, CompletionTokens: 20, TotalTokens: 19168, UsageSource: "upstream",
				PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 18000},
			},
			want: 117,
		},
		{
			name:  "Claude Messages without authoritative usage remains free",
			path:  "/v1/messages",
			usage: &dto.Usage{PromptTokens: 19148, CompletionTokens: 1, UsageSource: "estimated", UsageSemantic: "anthropic"},
			want:  0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			billing := &recordingTaskBillingSettler{preConsumed: 174721149}
			expr := `tier("base", (p + c * 4 + cr * 0.04) * 2)`
			info := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "中国模型特惠", OriginModelName: "deepseek-v4.1-flash",
				RequestURLPath: tc.path, StartTime: time.Now(), IsStream: true,
				StreamStatus: streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonClientGone, true),
				Billing:      billing, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData: types.PriceData{QuotaToPreConsume: 174721149, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.06}},
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{
					BillingMode: billingexpr.BillingModeTieredExpr, ExprString: expr, ExprHash: billingexpr.ExprHashString(expr),
					GroupRatio: 0.06, QuotaPerUnit: 500000, EstimatedQuotaAfterGroup: 174721149,
					EstimatedPromptTokens: 19148, EstimatedCompletionTokens: 728000000, EstimatedTier: "base",
				},
			}
			info.SetEstimatePromptTokens(19148)
			info.EnableStreamRecovery()
			info.MarkStreamAccepted()
			t.Cleanup(info.FinishStreamRecovery)
			if tc.usage != nil && tc.usage.UsageSource == "upstream" {
				info.MarkStreamTerminalUsage()
			}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)

			require.NoError(t, SettleAcceptedTextBilling(ctx, info, tc.usage))
			assert.Equal(t, []int{tc.want}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", info.UserId).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, tc.want, logs[0].Quota)
			assert.NotContains(t, logs[0].Other, `"settled_from_reservation":true`)
			var user model.User
			require.NoError(t, model.DB.First(&user, info.UserId).Error)
			assert.Equal(t, tc.want, user.UsedQuota)
		})
	}
}

func TestUnconfirmedPreAcceptDisconnectStillRefundsReservation(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)

	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath: "/v1/responses",
		StartTime:      time.Now(),
		IsStream:       true,
		StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonClientGone, true),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "estimated",
	})

	require.NoError(t, err)
	require.Equal(t, []int{0}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Zero(t, logs[0].Quota)
	require.Contains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)
	require.NotContains(t, logs[0].Other, `"settled_from_reservation":true`)
}

func TestUnconfirmedScannerErrorKeepsEstimatedCharge(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath: "/v1/responses",
		StartTime:      time.Now(),
		IsStream:       true,
		StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonScannerErr, true),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "estimated",
	})

	require.NoError(t, err)
	require.Equal(t, []int{80}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 80, logs[0].Quota)
	require.Contains(t, logs[0].Other, `"cache_tokens":400`)
	require.Contains(t, logs[0].Other, `"estimated_cache_assumed":true`)
	require.Contains(t, logs[0].Other, `"usage_unconfirmed":true`)
	require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)
}

func TestFailedTextStreamWithAuthoritativeUsageStillChargesActualTokens(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath:                "/v1/responses",
		StartTime:                     time.Now(),
		IsStream:                      true,
		StreamStatus:                  streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonClientGone, true),
		StreamTerminalMarkersRequired: true,
		StreamTerminalSuccess:         true,
		StreamTerminalUsageSeen:       true,
		Billing:                       billing,
		ChannelMeta:                   &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	relayInfo.MarkStreamAuthoritativeUsage()
	relayInfo.MarkStreamTerminalUsage()
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "upstream",
	})

	require.NoError(t, err)
	require.Equal(t, []int{440}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 440, logs[0].Quota)
	require.NotContains(t, logs[0].Other, `"usage_unconfirmed":true`)
	require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)
}

func TestFailedClaudeTextStreamsWithAuthoritativeUsageChargeActualTokens(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)

	for _, reason := range []relaycommon.StreamEndReason{
		relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonHandlerStop,
		relaycommon.StreamEndReasonScannerErr,
	} {
		t.Run(string(reason), func(t *testing.T) {
			billing := &recordingTaskBillingSettler{preConsumed: 1250}
			relayInfo := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "claude-test",
				RequestURLPath:                "/v1/messages",
				FinalRequestRelayFormat:       types.RelayFormatClaude,
				StartTime:                     time.Now(),
				IsStream:                      true,
				StreamStatus:                  streamStatusForAffinityUsageTest(reason, true),
				StreamTerminalMarkersRequired: true,
				StreamTerminalUsageSeen:       true,
				Billing:                       billing,
				ChannelMeta:                   &relaycommon.ChannelMeta{ChannelId: 201},
				PriceData: types.PriceData{
					ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
					GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
				},
			}
			relayInfo.EnableStreamRecovery()
			relayInfo.MarkStreamAccepted()
			relayInfo.MarkStreamAuthoritativeUsage()
			relayInfo.MarkStreamTerminalUsage()
			t.Cleanup(relayInfo.FinishStreamRecovery)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

			err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
				PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420,
				UsageSource: "upstream", UsageSemantic: "anthropic",
			})

			require.NoError(t, err)
			require.Equal(t, []int{440}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, 440, logs[0].Quota)
			require.Contains(t, logs[0].Other, `"usage_semantic":"anthropic"`)
			require.NotContains(t, logs[0].Other, `"usage_unconfirmed":true`)
			require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)

			require.NoError(t, model.DB.Exec("UPDATE users SET used_quota = 0, request_count = 0 WHERE id = ?", relayInfo.UserId).Error)
			require.NoError(t, model.DB.Exec("UPDATE channels SET used_quota = 0 WHERE id = ?", relayInfo.ChannelId).Error)
			require.NoError(t, model.LOG_DB.Exec("DELETE FROM logs").Error)
		})
	}
}

func TestUnconfirmedImageStreamKeepsExistingBilling(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "image-test",
		RequestURLPath: "/v1/responses",
		StartTime:      time.Now(),
		IsStream:       true,
		StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonHandlerStop, true),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Set("image_generation_call", true)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{UsageSource: "estimated"})

	require.NoError(t, err)
	require.Equal(t, []int{1250}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 1250, logs[0].Quota)
	require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)
}

func TestAuthoritativeImageStreamKeepsReservationFloor(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "image-test",
		RequestURLPath: "/v1/images/generations",
		StartTime:      time.Now(),
		IsStream:       true,
		StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonHandlerStop, true),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	relayInfo.MarkStreamAuthoritativeUsage()
	relayInfo.MarkStreamTerminalUsage()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, CompletionTokens: 20, TotalTokens: 420, UsageSource: "upstream",
	})

	require.NoError(t, err)
	require.Equal(t, []int{1250}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 1250, logs[0].Quota)
	require.NotContains(t, logs[0].Other, `"unconfirmed_stream_charge_refunded":true`)
}

func TestNonGPTEstimatedSettlementKeepsExistingReservationRule(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "image-test",
		RequestURLPath: "/v1/images/edits",
		StartTime:      time.Now(),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", nil)

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400,
		UsageSource:  "estimated",
	})

	require.NoError(t, err)
	require.Equal(t, []int{1250}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 1250, logs[0].Quota)
	require.Contains(t, logs[0].Other, `"settled_from_reservation":true`)
	require.NotContains(t, logs[0].Other, `"settled_from_estimate":true`)
}

func TestGeminiNativeEstimatedSettlementUsesCachePlaceholder(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gemini-test",
		RequestURLPath: "/v1beta/models/gemini-test:streamGenerateContent",
		RelayFormat:    types.RelayFormatGemini,
		StartTime:      time.Now(), IsStream: true,
		Billing:     billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, relayInfo.RequestURLPath, nil)

	require.NoError(t, SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{
		PromptTokens: 400, UsageSource: "estimated",
	}))
	require.Equal(t, []int{42}, billing.settled)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 42, logs[0].Quota)
	require.Contains(t, logs[0].Other, `"estimated_cache_assumed":true`)
	require.NotContains(t, logs[0].Other, `"settled_from_reservation":true`)
}

func TestGeminiNativeUnconfirmedSubmissionReleasesExpressionReservation(t *testing.T) {
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 111058}
	expr := `tier("standard", p * 4 + c * 20 + cr * 0.2)`
	info := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, OriginModelName: "gemini-test", StartTime: time.Now(),
		RequestURLPath: "/v1beta/models/gemini-test:streamGenerateContent", RelayFormat: types.RelayFormatGemini,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201}, Billing: billing,
		PriceData: types.PriceData{QuotaToPreConsume: 111058, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.15}},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: billingexpr.BillingModeTieredExpr, ExprString: expr, ExprHash: billingexpr.ExprHashString(expr),
			GroupRatio: 0.15, QuotaPerUnit: 500000, EstimatedQuotaAfterGroup: 111058,
		},
	}
	info.SetEstimatePromptTokens(70194)
	attempt := info.BeginUpstreamRequestAttempt()
	attempt.MarkRequestWritten()
	attempt.MarkAmbiguousIfPotentiallySent()
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, info.RequestURLPath, nil)
	require.NoError(t, SettleAmbiguousTextBilling(ctx, info))
	require.Equal(t, []int{0}, billing.settled)
}

func TestNativeGeminiTextPolicyExcludesMediaAndPreservesProviderUsage(t *testing.T) {
	info := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatGemini,
		RequestURLPath:  "/v1beta/models/gemini-test:streamGenerateContent",
		OriginModelName: "gemini-test",
	}
	require.True(t, isGPTTextSettlementRequest(nil, info))
	// Gemini totals can differ from prompt + output when provider tool tokens
	// are involved; preserve the provider report instead of applying GPT rules.
	require.True(t, isAuthoritativeTextUsage(nil, info, &dto.Usage{
		PromptTokens: 20, CompletionTokens: 100, TotalTokens: 110,
	}))
	info.Request = &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{ResponseModalities: []string{"TEXT", "IMAGE"}}}
	require.False(t, isGPTTextSettlementRequest(nil, info))
	info.Request = nil
	info.OriginModelName = "gemini-image-preview"
	require.False(t, isGPTTextSettlementRequest(nil, info))
}

func TestGeminiFixedStreamBillingRequiresOutputWhenUsageIsMissing(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		end                            relaycommon.StreamEndReason
		sent, rejected, exact, metered bool
		want                           int
	}{
		{"client closed after answer", relaycommon.StreamEndReasonClientGone, true, false, false, false, 18750},
		{"client closed before answer", relaycommon.StreamEndReasonClientGone, false, false, false, false, 0},
		{"complete without usage", relaycommon.StreamEndReasonEOF, true, false, false, false, 18750},
		{"blocked after partial output", relaycommon.StreamEndReasonClientGone, true, true, false, false, 0},
		{"upstream read failed", relaycommon.StreamEndReasonScannerErr, true, false, false, false, 0},
		{"empty result", relaycommon.StreamEndReasonDone, false, false, false, false, 0},
		{"confirmed usage", relaycommon.StreamEndReasonClientGone, true, false, true, false, 18750},
		{"metered client disconnect", relaycommon.StreamEndReasonClientGone, true, false, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 101, 0)
			seedChannel(t, 201)
			billing := &recordingTaskBillingSettler{preConsumed: 18750}
			info := &relaycommon.RelayInfo{
				UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gemini-4-neon-c",
				RequestURLPath: "/v1beta/models/gemini-4-neon-c:streamGenerateContent",
				IsStream:       true, RelayFormat: types.RelayFormatGemini, StartTime: time.Now(), Billing: billing,
				GeminiStreamOutputSent: tc.sent, GeminiStreamRejected: tc.rejected,
				StreamStatus: relaycommon.NewStreamStatus(),
				ChannelMeta:  &relaycommon.ChannelMeta{ChannelId: 201, ChannelType: constant.ChannelTypeGemini},
				PriceData:    types.PriceData{UsePrice: !tc.metered, ModelPrice: 0.075, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.5}},
			}
			info.StreamStatus.SetEndReason(tc.end, nil)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, info.RequestURLPath, nil)
			usage := &dto.Usage{PromptTokens: 91688, CompletionTokens: 56, TotalTokens: 91744, UsageSource: "estimated"}
			if tc.exact {
				usage.UsageSource = "upstream"
			}
			require.NoError(t, postTextConsumeQuota(ctx, info, usage, nil))
			assert.Equal(t, []int{tc.want}, billing.settled)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ?", info.UserId).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, tc.want, logs[0].Quota)
			if tc.want > 0 && !tc.exact {
				assert.Contains(t, logs[0].Other, `"settled_per_call":true`)
				assert.NotContains(t, logs[0].Content, "refunded")
			}
		})
	}
}

func TestGPTTextEstimatedSettlementRecountsPromptWhenInitialEstimateIsMissing(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	InitTokenEncoders()
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath: "/v1/responses",
		RelayFormat:    types.RelayFormatOpenAIResponses,
		Request: &dto.OpenAIResponsesRequest{
			Model: "gpt-test",
			Input: []byte(`"fallback prompt counting"`),
		},
		StartTime:   time.Now(),
		Billing:     billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			ModelRatio: 1, CompletionRatio: 2, QuotaToPreConsume: 1250,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Set(string(constant.ContextKeyOriginalModel), "gpt-test")

	err := SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{UsageSource: "estimated"})

	require.NoError(t, err)
	require.Len(t, billing.settled, 1)
	require.Positive(t, billing.settled[0])
	require.Less(t, billing.settled[0], 1250)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Positive(t, logs[0].PromptTokens)
	require.Equal(t, billing.settled[0], logs[0].Quota)
}

func TestGPTTextAcceptedSettlementDoesNotChargeWhenEstimateIsUnavailable(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)
	billing := &recordingTaskBillingSettler{preConsumed: 1250}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "default", OriginModelName: "gpt-test",
		RequestURLPath: "/v1/responses", StartTime: time.Now(), Billing: billing,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData:   types.PriceData{ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 1250, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	require.NoError(t, SettleAcceptedTextBilling(ctx, relayInfo, &dto.Usage{UsageSource: "estimated"}))
	require.Equal(t, []int{0}, billing.settled)
}

func TestPerCallExpressionSettlesFrozenPriceWithoutTokenUsage(t *testing.T) {
	originalEnabled := constant.StreamUsageDrainEnabled
	constant.StreamUsageDrainEnabled = true
	t.Cleanup(func() { constant.StreamUsageDrainEnabled = originalEnabled })
	truncate(t)
	seedUser(t, 101, 0)
	seedChannel(t, 201)

	expr := `len <= 128000 ? tier("short", 0.05) : tier("long", 0.1)`
	billing := &recordingTaskBillingSettler{preConsumed: 7_500}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 101, TokenId: 301, UsingGroup: "国模按次", OriginModelName: "MiniMax-M2.7-call",
		RequestURLPath: "/v1/chat/completions",
		StartTime:      time.Now(),
		IsStream:       true,
		StreamStatus:   streamStatusForAffinityUsageTest(relaycommon.StreamEndReasonClientGone, true),
		Billing:        billing,
		ChannelMeta:    &relaycommon.ChannelMeta{ChannelId: 201},
		PriceData: types.PriceData{
			QuotaToPreConsume: 7_500,
			GroupRatioInfo:    types.GroupRatioInfo{GroupRatio: 0.3},
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               billingexpr.BillingModePerCallExpr,
			ExprString:                expr,
			ExprHash:                  billingexpr.ExprHashString(expr),
			GroupRatio:                0.3,
			EstimatedQuotaBeforeGroup: 25_000,
			EstimatedQuotaAfterGroup:  7_500,
			EstimatedTier:             "short",
			QuotaPerUnit:              500_000,
		},
	}
	relayInfo.EnableStreamRecovery()
	relayInfo.MarkStreamAccepted()
	t.Cleanup(relayInfo.FinishStreamRecovery)
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	err := postTextConsumeQuota(ctx, relayInfo, &dto.Usage{}, nil)

	require.NoError(t, err)
	require.Equal(t, []int{7_500}, billing.settled)
	var user model.User
	require.NoError(t, model.DB.First(&user, relayInfo.UserId).Error)
	require.Equal(t, 7_500, user.UsedQuota)
	var channel model.Channel
	require.NoError(t, model.DB.First(&channel, relayInfo.ChannelId).Error)
	require.Equal(t, int64(7_500), channel.UsedQuota)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", relayInfo.UserId).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, 7_500, logs[0].Quota)
	require.Contains(t, logs[0].Other, `"billing_mode":"per_call_expr"`)
	require.Contains(t, logs[0].Other, `"estimated_tier":"short"`)
	require.Contains(t, logs[0].Other, `"usage_unconfirmed":true`)
	require.Contains(t, logs[0].Other, `"settled_from_reservation":true`)
}

func TestGPTTextEstimatedSettlementDoesNotExceedFrozenReservation(t *testing.T) {
	billing := &recordingTaskBillingSettler{preConsumed: 500}
	relayInfo := &relaycommon.RelayInfo{
		UserId:                        1,
		TokenId:                       1,
		OriginModelName:               "gpt-test",
		Billing:                       billing,
		FinalPreConsumedQuota:         500,
		PreservePreConsumedQuota:      true,
		StreamTerminalMarkersRequired: true,
		PriceData: types.PriceData{
			ModelRatio:        1,
			CompletionRatio:   1,
			QuotaToPreConsume: 500,
			GroupRatioInfo:    types.GroupRatioInfo{GroupRatio: 1},
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:              "tiered_expr",
			ExprString:               `tier("local_estimate", p * 1000 + c * 1000)`,
			ExprHash:                 billingexpr.ExprHashString(`tier("local_estimate", p * 1000 + c * 1000)`),
			GroupRatio:               1,
			EstimatedQuotaAfterGroup: 500,
			QuotaPerUnit:             500_000,
		},
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1},
	}
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	PostTextConsumeQuota(ctx, relayInfo, &dto.Usage{
		PromptTokens: 10_000, CompletionTokens: 10_000, TotalTokens: 20_000, UsageSource: "estimated",
	}, nil)

	require.Equal(t, []int{500}, billing.settled)
}

func TestGPTTextSettlementDropsInvalidUpstreamTokenFields(t *testing.T) {
	billing := &recordingTaskBillingSettler{preConsumed: 500}
	relayInfo := &relaycommon.RelayInfo{
		UserId: 1, TokenId: 1, OriginModelName: "gpt-test", RequestURLPath: "/v1/chat/completions",
		Billing: billing, PreservePreConsumedQuota: true,
		PriceData:   types.PriceData{ModelRatio: 1, CompletionRatio: 1, QuotaToPreConsume: 500, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1},
	}
	relayInfo.SetEstimatePromptTokens(400)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	PostTextConsumeQuota(ctx, relayInfo, &dto.Usage{
		PromptTokens: 10_000_001, CompletionTokens: 1, TotalTokens: 10_000_002,
	}, nil)

	require.Equal(t, []int{1}, billing.settled)
}

func TestIncompleteResponsesUsageAlwaysUsesPreConsumedQuotaFloor(t *testing.T) {
	for _, reason := range []relaycommon.StreamEndReason{
		relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonHandlerStop,
		relaycommon.StreamEndReasonEOF,
		relaycommon.StreamEndReasonTimeout,
		relaycommon.StreamEndReasonScannerErr,
		relaycommon.StreamEndReasonPingFail,
	} {
		t.Run(string(reason), func(t *testing.T) {
			relayInfo := &relaycommon.RelayInfo{
				IsStream:                      true,
				StreamStatus:                  streamStatusForAffinityUsageTest(reason, true),
				StreamTerminalMarkersRequired: true,
				PreservePreConsumedQuota:      true,
				FinalPreConsumedQuota:         1250,
			}

			quota, preserved := applyPreConsumedQuotaFloor(relayInfo, 400)

			require.Equal(t, 1250, quota)
			require.True(t, preserved)
			require.False(t, shouldObserveConfirmedChannelAffinityUsage(nil, relayInfo, &dto.Usage{
				PromptTokens: 400,
				PromptTokensDetails: dto.InputTokenDetails{
					CachedTokens: 0,
				},
			}))
		})
	}
}
