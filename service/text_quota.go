package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type ToolSurchargeItem struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Price float64 `json:"price"`
}

type textQuotaSummary struct {
	PromptTokens               int
	CompletionTokens           int
	TotalTokens                int
	CacheTokens                int
	CacheCreationTokens        int
	CacheCreationTokens5m      int
	CacheCreationTokens1h      int
	ImageTokens                int
	AudioTokens                int
	ModelName                  string
	TokenName                  string
	UseTimeSeconds             int64
	CompletionRatio            float64
	CacheRatio                 float64
	ImageRatio                 float64
	ModelRatio                 float64
	GroupRatio                 float64
	ModelPrice                 float64
	CacheCreationRatio         float64
	CacheCreationRatio5m       float64
	CacheCreationRatio1h       float64
	Quota                      int
	IsClaudeUsageSemantic      bool
	UsageSemantic              string
	WebSearchPrice             float64
	WebSearchCallCount         int
	ClaudeWebSearchPrice       float64
	ClaudeWebSearchCallCount   int
	FileSearchPrice            float64
	FileSearchCallCount        int
	AudioInputPrice            float64
	ImageGenerationCallPrice   float64
	ImageGenerationOnlyBilling bool
	GeminiFixedOutput          bool
	ToolCallSurchargeQuota     decimal.Decimal
	ExecutedToolSurchargeQuota decimal.Decimal
	ToolSurchargeItems         []ToolSurchargeItem
}

func (summary textQuotaSummary) hasBillableUsage() bool {
	return summary.GeminiFixedOutput || summary.TotalTokens > 0 || !summary.ExecutedToolSurchargeQuota.IsZero() ||
		(summary.IsClaudeUsageSemantic && (summary.CacheTokens > 0 || cacheWriteTokensTotal(summary) > 0))
}

func cacheWriteTokensTotal(summary textQuotaSummary) int {
	if summary.CacheCreationTokens5m > 0 || summary.CacheCreationTokens1h > 0 {
		splitCacheWriteTokens := summary.CacheCreationTokens5m + summary.CacheCreationTokens1h
		if summary.CacheCreationTokens > splitCacheWriteTokens {
			return summary.CacheCreationTokens
		}
		return splitCacheWriteTokens
	}
	return summary.CacheCreationTokens
}

func isLegacyClaudeDerivedOpenAIUsage(relayInfo *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if relayInfo == nil || usage == nil {
		return false
	}
	if relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return false
	}
	if usage.UsageSource != "" || usage.UsageSemantic != "" {
		return false
	}
	return usage.ClaudeCacheCreation5mTokens > 0 || usage.ClaudeCacheCreation1hTokens > 0
}

func calculateTextToolCallSurcharge(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, summary *textQuotaSummary) decimal.Decimal {
	dGroupRatio := decimal.NewFromFloat(summary.GroupRatio)
	dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)

	var surcharge decimal.Decimal

	counts := make(map[string]int)
	if relayInfo.ResponsesUsageInfo != nil {
		for name, tool := range relayInfo.ResponsesUsageInfo.BuiltInTools {
			if tool != nil {
				counts[name] = tool.CallCount
			}
		}
	} else if strings.HasSuffix(summary.ModelName, "search-preview") {
		counts[dto.BuildInToolWebSearchPreview] = 1
	}
	// Retain the legacy caller contract, but an explicit upstream zero wins.
	if _, exists := counts[dto.BuildInToolWebSearch]; !exists {
		if count := ctx.GetInt("claude_web_search_requests"); count > 0 {
			counts[dto.BuildInToolWebSearch] = count
		}
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	var webSearchPriceTotal float64
	for _, name := range names {
		count := counts[name]
		if count <= 0 || name == "image_generation" {
			continue
		}
		if count > relaycommon.MaxBillableToolCallCount {
			count = relaycommon.MaxBillableToolCallCount
		}
		price := operation_setting.GetToolPriceForModel(name, summary.ModelName)
		if price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			continue
		}
		summary.ToolSurchargeItems = append(summary.ToolSurchargeItems, ToolSurchargeItem{Name: name, Count: count, Price: price})
		surcharge = surcharge.Add(decimal.NewFromFloat(price).
			Mul(decimal.NewFromInt(int64(count))).Div(decimal.NewFromInt(1000)).Mul(dGroupRatio).Mul(dQuotaPerUnit))
		switch name {
		case dto.BuildInToolWebSearch, dto.BuildInToolWebSearchPreview:
			summary.WebSearchCallCount += count
			webSearchPriceTotal += price * float64(count)
		case dto.BuildInToolFileSearch:
			summary.FileSearchCallCount = count
			summary.FileSearchPrice = price
		}
	}
	if summary.WebSearchCallCount > 0 {
		summary.WebSearchPrice = webSearchPriceTotal / float64(summary.WebSearchCallCount)
	}
	summary.ExecutedToolSurchargeQuota = surcharge

	if ctx.GetBool("image_generation_call") {
		if isImageGenerationOnlyBillingModel(summary.ModelName) {
			summary.ImageGenerationCallPrice = relayInfo.PriceData.ImageResolutionUnitPrice
			if summary.ImageGenerationCallPrice <= 0 {
				quote, configured, err := operation_setting.ResolveImageResolutionPrice(summary.ModelName, ctx.GetString("image_generation_call_size"))
				if configured && err == nil {
					summary.ImageGenerationCallPrice = quote.UnitPrice
				}
			}
		} else {
			summary.ImageGenerationCallPrice = operation_setting.GetGPTImage1PriceOnceCall(ctx.GetString("image_generation_call_quality"), ctx.GetString("image_generation_call_size"))
		}
		surcharge = surcharge.Add(decimal.NewFromFloat(summary.ImageGenerationCallPrice).
			Mul(dGroupRatio).
			Mul(dQuotaPerUnit))
	}

	return surcharge
}

func composeTieredTextQuota(relayInfo *relaycommon.RelayInfo, summary textQuotaSummary, tieredQuota int, tieredResult *billingexpr.TieredResult) int {
	if summary.ToolCallSurchargeQuota.IsZero() {
		return tieredQuota
	}

	if tieredResult != nil {
		if snap := relayInfo.TieredBillingSnapshot; snap != nil {
			return quotaFromDecimalSaturating(decimal.NewFromFloat(tieredResult.ActualQuotaBeforeGroup).
				Mul(decimal.NewFromFloat(snap.GroupRatio)).
				Add(summary.ToolCallSurchargeQuota))
		}
	}

	return quotaFromDecimalSaturating(decimal.NewFromInt(int64(tieredQuota)).Add(summary.ToolCallSurchargeQuota))
}

func quotaFromDecimalSaturating(d decimal.Decimal) int {
	rounded := d.Round(0)
	if rounded.GreaterThanOrEqual(decimal.NewFromInt(math.MaxInt32)) {
		return math.MaxInt32
	}
	if rounded.LessThanOrEqual(decimal.NewFromInt(math.MinInt32)) {
		return math.MinInt32
	}
	return int(rounded.IntPart())
}

func isImageGenerationOnlyBillingModel(modelName string) bool {
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	if idx := strings.LastIndex(modelName, "/"); idx >= 0 {
		modelName = modelName[idx+1:]
	}
	return modelName == "gpt-image-2" || strings.HasPrefix(modelName, "gpt-image-2-")
}

func calculateTextQuotaSummary(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage) textQuotaSummary {
	summary := textQuotaSummary{
		ModelName:            relayInfo.OriginModelName,
		TokenName:            ctx.GetString("token_name"),
		UseTimeSeconds:       time.Now().Unix() - relayInfo.GetLatencyStartTime().Unix(),
		CompletionRatio:      relayInfo.PriceData.CompletionRatio,
		CacheRatio:           relayInfo.PriceData.CacheRatio,
		ImageRatio:           relayInfo.PriceData.ImageRatio,
		ModelRatio:           relayInfo.PriceData.ModelRatio,
		GroupRatio:           relayInfo.PriceData.GroupRatioInfo.GroupRatio,
		ModelPrice:           relayInfo.PriceData.ModelPrice,
		CacheCreationRatio:   relayInfo.PriceData.CacheCreationRatio,
		CacheCreationRatio5m: relayInfo.PriceData.CacheCreation5mRatio,
		CacheCreationRatio1h: relayInfo.PriceData.CacheCreation1hRatio,
		UsageSemantic:        usageSemanticFromUsage(relayInfo, usage),
	}
	summary.IsClaudeUsageSemantic = summary.UsageSemantic == "anthropic"
	summary.GeminiFixedOutput = relayInfo.PriceData.UsePrice && relayInfo.GeminiStreamOutputSent &&
		IsNativeGeminiTextSettlementRequest(ctx, relayInfo)

	if usage == nil {
		usage = &dto.Usage{
			PromptTokens:     relayInfo.GetEstimatePromptTokens(),
			CompletionTokens: 0,
			TotalTokens:      relayInfo.GetEstimatePromptTokens(),
		}
	}

	summary.PromptTokens = usage.PromptTokens
	summary.CompletionTokens = usage.CompletionTokens
	summary.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	summary.CacheTokens = usage.PromptTokensDetails.CachedTokens
	summary.CacheCreationTokens = usage.PromptTokensDetails.CacheCreationTokensTotal()
	summary.CacheCreationTokens5m = usage.ClaudeCacheCreation5mTokens
	summary.CacheCreationTokens1h = usage.ClaudeCacheCreation1hTokens
	summary.ImageTokens = usage.PromptTokensDetails.ImageTokens
	summary.AudioTokens = usage.PromptTokensDetails.AudioTokens
	legacyClaudeDerived := isLegacyClaudeDerivedOpenAIUsage(relayInfo, usage)
	isOpenRouterClaudeBilling := relayInfo.ChannelMeta != nil &&
		relayInfo.ChannelType == constant.ChannelTypeOpenRouter &&
		summary.IsClaudeUsageSemantic

	if isOpenRouterClaudeBilling {
		summary.PromptTokens -= summary.CacheTokens
		isUsingCustomSettings := relayInfo.PriceData.UsePrice || hasCustomModelRatio(summary.ModelName, relayInfo.PriceData.ModelRatio)
		if summary.CacheCreationTokens == 0 && relayInfo.PriceData.CacheCreationRatio != 1 && usage.Cost != 0 && !isUsingCustomSettings {
			maybeCacheCreationTokens := CalcOpenRouterCacheCreateTokens(*usage, relayInfo.PriceData)
			if maybeCacheCreationTokens >= 0 && summary.PromptTokens >= maybeCacheCreationTokens {
				summary.CacheCreationTokens = maybeCacheCreationTokens
			}
		}
		summary.PromptTokens -= summary.CacheCreationTokens
	}

	dPromptTokens := decimal.NewFromInt(int64(summary.PromptTokens))
	dCacheTokens := decimal.NewFromInt(int64(summary.CacheTokens))
	dImageTokens := decimal.NewFromInt(int64(summary.ImageTokens))
	dAudioTokens := decimal.NewFromInt(int64(summary.AudioTokens))
	dCompletionTokens := decimal.NewFromInt(int64(summary.CompletionTokens))
	dCachedCreationTokens := decimal.NewFromInt(int64(summary.CacheCreationTokens))
	dCompletionRatio := decimal.NewFromFloat(summary.CompletionRatio)
	dCacheRatio := decimal.NewFromFloat(summary.CacheRatio)
	dImageRatio := decimal.NewFromFloat(summary.ImageRatio)
	dModelRatio := decimal.NewFromFloat(summary.ModelRatio)
	dGroupRatio := decimal.NewFromFloat(summary.GroupRatio)
	dModelPrice := decimal.NewFromFloat(summary.ModelPrice)
	dCacheCreationRatio := decimal.NewFromFloat(summary.CacheCreationRatio)
	dCacheCreationRatio5m := decimal.NewFromFloat(summary.CacheCreationRatio5m)
	dCacheCreationRatio1h := decimal.NewFromFloat(summary.CacheCreationRatio1h)
	dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)

	ratio := dModelRatio.Mul(dGroupRatio)
	summary.ToolCallSurchargeQuota = calculateTextToolCallSurcharge(ctx, relayInfo, &summary)
	if ctx.GetBool("image_generation_call") && isImageGenerationOnlyBillingModel(summary.ModelName) {
		summary.ImageGenerationOnlyBilling = true
		summary.ModelPrice = 0
		summary.ModelRatio = 0
		summary.CompletionRatio = 0
		summary.Quota = int(summary.ToolCallSurchargeQuota.Round(0).IntPart())
		return summary
	}

	var audioInputQuota decimal.Decimal
	if !relayInfo.PriceData.UsePrice {
		baseTokens := dPromptTokens

		var cachedTokensWithRatio decimal.Decimal
		if !dCacheTokens.IsZero() {
			if !summary.IsClaudeUsageSemantic && !legacyClaudeDerived {
				baseTokens = baseTokens.Sub(dCacheTokens)
			}
			cachedTokensWithRatio = dCacheTokens.Mul(dCacheRatio)
		}

		var cachedCreationTokensWithRatio decimal.Decimal
		hasSplitCacheCreationTokens := summary.CacheCreationTokens5m > 0 || summary.CacheCreationTokens1h > 0
		if !dCachedCreationTokens.IsZero() || hasSplitCacheCreationTokens {
			if !summary.IsClaudeUsageSemantic && !legacyClaudeDerived {
				baseTokens = baseTokens.Sub(dCachedCreationTokens)
				cachedCreationTokensWithRatio = dCachedCreationTokens.Mul(dCacheCreationRatio)
			} else {
				remaining := summary.CacheCreationTokens - summary.CacheCreationTokens5m - summary.CacheCreationTokens1h
				if remaining < 0 {
					remaining = 0
				}
				cachedCreationTokensWithRatio = decimal.NewFromInt(int64(remaining)).Mul(dCacheCreationRatio)
				cachedCreationTokensWithRatio = cachedCreationTokensWithRatio.Add(decimal.NewFromInt(int64(summary.CacheCreationTokens5m)).Mul(dCacheCreationRatio5m))
				cachedCreationTokensWithRatio = cachedCreationTokensWithRatio.Add(decimal.NewFromInt(int64(summary.CacheCreationTokens1h)).Mul(dCacheCreationRatio1h))
			}
		}

		var imageTokensWithRatio decimal.Decimal
		if !dImageTokens.IsZero() {
			baseTokens = baseTokens.Sub(dImageTokens)
			imageTokensWithRatio = dImageTokens.Mul(dImageRatio)
		}

		if !dAudioTokens.IsZero() {
			summary.AudioInputPrice = operation_setting.GetGeminiInputAudioPricePerMillionTokens(summary.ModelName)
			if summary.AudioInputPrice > 0 {
				baseTokens = baseTokens.Sub(dAudioTokens)
				audioInputQuota = decimal.NewFromFloat(summary.AudioInputPrice).
					Div(decimal.NewFromInt(1000000)).Mul(dAudioTokens).Mul(dGroupRatio).Mul(dQuotaPerUnit)
			}
		}

		if baseTokens.IsNegative() {
			baseTokens = decimal.Zero
		}

		promptQuota := baseTokens.Add(cachedTokensWithRatio).Add(imageTokensWithRatio).Add(cachedCreationTokensWithRatio)
		completionQuota := dCompletionTokens.Mul(dCompletionRatio)
		quotaCalculateDecimal := promptQuota.Add(completionQuota).Mul(ratio)
		quotaCalculateDecimal = quotaCalculateDecimal.Add(audioInputQuota)
		quotaCalculateDecimal = quotaCalculateDecimal.Add(summary.ToolCallSurchargeQuota.Sub(summary.ExecutedToolSurchargeQuota))

		if len(relayInfo.PriceData.OtherRatios) > 0 {
			for _, otherRatio := range relayInfo.PriceData.OtherRatios {
				quotaCalculateDecimal = quotaCalculateDecimal.Mul(decimal.NewFromFloat(otherRatio))
			}
		}
		quotaCalculateDecimal = quotaCalculateDecimal.Add(summary.ExecutedToolSurchargeQuota)

		if !ratio.IsZero() && quotaCalculateDecimal.LessThanOrEqual(decimal.Zero) {
			quotaCalculateDecimal = decimal.NewFromInt(1)
		}
		summary.Quota = quotaFromDecimalSaturating(quotaCalculateDecimal)
	} else {
		quotaCalculateDecimal := dModelPrice.Mul(dQuotaPerUnit).Mul(dGroupRatio)
		quotaCalculateDecimal = quotaCalculateDecimal.Add(audioInputQuota)
		quotaCalculateDecimal = quotaCalculateDecimal.Add(summary.ToolCallSurchargeQuota.Sub(summary.ExecutedToolSurchargeQuota))
		if len(relayInfo.PriceData.OtherRatios) > 0 {
			for _, otherRatio := range relayInfo.PriceData.OtherRatios {
				quotaCalculateDecimal = quotaCalculateDecimal.Mul(decimal.NewFromFloat(otherRatio))
			}
		}
		quotaCalculateDecimal = quotaCalculateDecimal.Add(summary.ExecutedToolSurchargeQuota)
		summary.Quota = quotaFromDecimalSaturating(quotaCalculateDecimal)
	}

	if !summary.hasBillableUsage() {
		summary.Quota = 0
	} else if !ratio.IsZero() && summary.Quota == 0 {
		summary.Quota = 1
	}

	return summary
}

func usageSemanticFromUsage(relayInfo *relaycommon.RelayInfo, usage *dto.Usage) string {
	if usage != nil && usage.UsageSemantic != "" {
		return usage.UsageSemantic
	}
	if relayInfo != nil && relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return "anthropic"
	}
	return "openai"
}

func applyPreConsumedQuotaFloor(relayInfo *relaycommon.RelayInfo, calculatedQuota int) (int, bool) {
	if relayInfo == nil || !relayInfo.PreservePreConsumedQuota {
		return calculatedQuota, false
	}
	frozenQuota := frozenTextReservationQuota(relayInfo)
	if calculatedQuota >= frozenQuota {
		return calculatedQuota, false
	}
	return frozenQuota, true
}

func frozenTextReservationQuota(relayInfo *relaycommon.RelayInfo) int {
	if relayInfo == nil {
		return 0
	}
	if snapshot := relayInfo.TieredBillingSnapshot; snapshot != nil && billingexpr.IsExpressionBillingMode(snapshot.BillingMode) {
		if snapshot.EstimatedQuotaAfterGroup > 0 {
			return snapshot.EstimatedQuotaAfterGroup
		}
	}
	if relayInfo.Billing != nil {
		if quota := relayInfo.Billing.GetPreConsumedQuota(); quota > 0 {
			return quota
		}
	}
	if relayInfo.FinalPreConsumedQuota > 0 {
		return relayInfo.FinalPreConsumedQuota
	}
	if relayInfo.PriceData.QuotaToPreConsume > 0 {
		return relayInfo.PriceData.QuotaToPreConsume
	}
	return 0
}

func SettleAmbiguousTextBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) error {
	if relayInfo == nil {
		return nil
	}
	textSubmission := isGPTTextSettlementRequest(ctx, relayInfo) || IsClaudeTextSettlementRequest(ctx, relayInfo)
	modelName := strings.ToLower(relayInfo.OriginModelName)
	if relayInfo.ChannelMeta != nil {
		modelName += " " + strings.ToLower(relayInfo.UpstreamModelName)
	}
	if strings.Contains(modelName, "image") || strings.Contains(modelName, "imagen") || strings.Contains(modelName, "audio") || strings.Contains(modelName, "tts") {
		textSubmission = false
	}
	if request, ok := relayInfo.Request.(*dto.OpenAIResponsesRequest); ok {
		for _, tool := range request.GetToolsMap() {
			if tool["type"] == "image_generation" {
				textSubmission = false
				break
			}
		}
	}
	if textSubmission {
		// A possibly written request without an accepted response is not
		// confirmed consumption, including when pricing is fixed per call.
		relayInfo.PreservePreConsumedQuota = false
		if err := SettleBilling(ctx, relayInfo, 0); err != nil {
			return fmt.Errorf("release unconfirmed submission reservation: %w", err)
		}
		logger.LogWarn(ctx, fmt.Sprintf("unconfirmed text submission: channel #%d group=%s model=%s reservation released; no consumption recorded", relayInfo.ChannelId, relayInfo.UsingGroup, relayInfo.OriginModelName))
		return nil
	}
	relayInfo.PreservePreConsumedQuota = true
	if IsClaudeTextSettlementRequest(ctx, relayInfo) {
		return postTextConsumeQuota(ctx, relayInfo, &dto.Usage{
			UsageSource:   "estimated",
			UsageSemantic: "anthropic",
		}, []string{"upstream submission status unknown"})
	}
	usage := ResponseText2Usage(ctx, "", relayInfo.UpstreamModelName, relayInfo.GetEstimatePromptTokens())
	return postTextConsumeQuota(ctx, relayInfo, usage, []string{"upstream submission status unknown; usage estimated locally"})
}

func SettleAcceptedTextBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage) error {
	if relayInfo == nil {
		return nil
	}
	relayInfo.PreservePreConsumedQuota = true
	return postTextConsumeQuota(ctx, relayInfo, usage, []string{"accepted upstream stream ended before a confirmed terminal result"})
}

func shouldRefundUnconfirmedFailedStream(relayInfo *relaycommon.RelayInfo, authoritativeUsage bool) bool {
	if relayInfo == nil || authoritativeUsage || !relayInfo.IsStream || relayInfo.StreamStatus == nil {
		return false
	}
	if relayInfo.GetStreamRecoverySnapshot().Accepted {
		return false
	}
	switch relayInfo.StreamStatus.EndReason {
	case relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonHandlerStop:
		return true
	default:
		return false
	}
}

func shouldKeepReservationForAcceptedDisconnect(relayInfo *relaycommon.RelayInfo, authoritativeUsage bool) bool {
	if relayInfo == nil || authoritativeUsage || !relayInfo.IsStream || relayInfo.StreamStatus == nil {
		return false
	}
	if !relayInfo.GetStreamRecoverySnapshot().Accepted {
		return false
	}
	switch relayInfo.StreamStatus.EndReason {
	case relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonHandlerStop:
		return true
	default:
		return false
	}
}

func isAuthoritativeTextUsage(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if usage == nil || usage.UsageSource == "estimated" {
		return false
	}
	claudeUsage := usageSemanticFromUsage(relayInfo, usage) == "anthropic"
	if claudeUsage {
		cacheTokenLimit := maxGPTTextUsageTokens
		ordinaryTokenLimit := maxGPTTextUsageTokens
		if relayInfo != nil && relayInfo.ChannelMeta != nil {
			ioFactor := decimal.NewFromFloat(relayInfo.ChannelSetting.GetClaudeInputOutputTokenMultiplier())
			if ioFactor.GreaterThan(decimal.NewFromInt(1)) {
				ordinaryTokenLimit = int(decimal.NewFromInt(maxGPTTextUsageTokens).Mul(ioFactor).Ceil().IntPart())
				if !ioFactor.Equal(ioFactor.Truncate(0)) {
					ordinaryTokenLimit = min(ordinaryTokenLimit+1, 100*maxGPTTextUsageTokens)
				}
			}
			multiplier := relayInfo.ChannelSetting.GetClaudeCacheTokenMultiplier()
			if multiplier > 1 {
				factor := decimal.NewFromFloat(multiplier)
				cacheTokenLimit = int(decimal.NewFromInt(maxGPTTextUsageTokens).Mul(factor).Ceil().IntPart())
				if !factor.Equal(factor.Truncate(0)) {
					// Cache reads and both TTL write buckets round separately,
					// adding at most two tokens to the rounded combined count.
					cacheTokenLimit = min(cacheTokenLimit+2, 100*maxGPTTextUsageTokens)
				}
			}
		}
		if !validClaudeTextUsageWithCacheLimit(usage, cacheTokenLimit, ordinaryTokenLimit) {
			return false
		}
	}
	if !claudeUsage && IsNativeGeminiTextSettlementRequest(ctx, relayInfo) && !ValidUsage(usage) {
		return false
	}
	if !claudeUsage && !IsNativeGeminiTextSettlementRequest(ctx, relayInfo) &&
		(isGPTTextSettlementRequest(ctx, relayInfo) || IsClaudeTextSettlementRequest(ctx, relayInfo)) && !ValidGPTTextUsage(usage, relayInfo) {
		return false
	}
	if IsClaudeTextSettlementRequest(ctx, relayInfo) &&
		usage.UsageSource == "" && usage.UsageSemantic == "" &&
		usage.PromptTokens == 0 && usage.CompletionTokens == 0 && usage.TotalTokens == 0 &&
		usage.InputTokens == 0 && usage.OutputTokens == 0 &&
		usage.PromptTokensDetails.CachedTokens == 0 &&
		usage.PromptTokensDetails.CacheCreationTokensTotal() == 0 {
		return false
	}
	if relayInfo == nil {
		return true
	}
	if relayInfo.StreamTerminalMarkersRequired && !relayInfo.StreamTerminalUsageSeen {
		return false
	}
	snapshot := relayInfo.GetStreamRecoverySnapshot()
	return !snapshot.Enabled || !snapshot.Accepted || snapshot.UsageState == relaycommon.StreamUsageStateExact
}

func normalizeTextSettlementUsage(relayInfo *relaycommon.RelayInfo, usage *dto.Usage, authoritative bool, gptText bool) *dto.Usage {
	if usage == nil {
		usage = &dto.Usage{}
	} else {
		clone := *usage
		usage = &clone
	}
	if authoritative {
		if usage.UsageSource == "" {
			usage.UsageSource = "upstream"
		}
		return usage
	}
	if gptText && usage.UsageSource != "estimated" {
		promptTokens := 0
		if relayInfo != nil {
			promptTokens = relayInfo.GetEstimatePromptTokens()
		}
		usage = &dto.Usage{PromptTokens: promptTokens, TotalTokens: promptTokens, UsageSource: "estimated"}
	}
	if gptText {
		if usage.PromptTokens <= 0 && relayInfo != nil {
			usage.PromptTokens = relayInfo.GetEstimatePromptTokens()
		}
		return NormalizeEstimatedGPTTextUsage(usage)
	}
	if usage.PromptTokens <= 0 && relayInfo != nil {
		usage.PromptTokens = relayInfo.GetEstimatePromptTokens()
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	usage.UsageSource = "estimated"
	return usage
}

// NormalizeEstimatedGPTTextUsage keeps gateway-estimated billing and the
// downstream terminal usage on the same minimally billable token snapshot.
func NormalizeEstimatedGPTTextUsage(usage *dto.Usage) *dto.Usage {
	if usage == nil {
		usage = &dto.Usage{}
	} else {
		clone := *usage
		usage = &clone
	}
	if usage.PromptTokens < 0 {
		usage.PromptTokens = 0
	}
	if usage.PromptTokens > 0 && usage.CompletionTokens < 1 {
		usage.CompletionTokens = 1
	}
	usage.PromptCacheHitTokens = usage.PromptTokens
	usage.PromptTokensDetails = dto.InputTokenDetails{CachedTokens: usage.PromptTokens}
	usage.InputTokensDetails = &dto.InputTokenDetails{CachedTokens: usage.PromptTokens}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	usage.UsageSource = "estimated"
	return usage
}

// NormalizeEstimatedTextUsage keeps Claude's unconfirmed usage out of the
// GPT estimate policy, including public usage emitted by compatibility adapters.
func NormalizeEstimatedTextUsage(ctx *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) *dto.Usage {
	if IsClaudeTextSettlementRequest(ctx, info) || usage != nil && usage.UsageSemantic == "anthropic" {
		return &dto.Usage{UsageSource: "estimated", UsageSemantic: usageSemanticFromUsage(info, usage)}
	}
	return NormalizeEstimatedGPTTextUsage(usage)
}

func isGPTTextSettlementRequest(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) bool {
	if IsClaudeTextSettlementRequest(ctx, relayInfo) {
		return false
	}
	if ctx != nil && ctx.GetBool("image_generation_call") {
		return false
	}
	path := ""
	if relayInfo != nil {
		path = relayInfo.RequestURLPath
		modelName := relayInfo.OriginModelName
		if relayInfo.ChannelMeta != nil {
			modelName += " " + relayInfo.UpstreamModelName
		}
		if strings.Contains(strings.ToLower(modelName), "audio") {
			return false
		}
	}
	if path == "" && ctx != nil && ctx.Request != nil && ctx.Request.URL != nil {
		path = ctx.Request.URL.Path
	}
	if queryIndex := strings.IndexByte(path, '?'); queryIndex >= 0 {
		path = path[:queryIndex]
	}
	if IsNativeGeminiTextSettlementRequest(ctx, relayInfo) {
		return true
	}
	return path == "/v1/responses" || path == "/v1/responses/compact" ||
		path == "/v1/chat/completions" || path == "/v1/completions"
}

// IsNativeGeminiTextSettlementRequest identifies native text requests eligible
// for the conservative estimated-usage policy without changing media billing.
func IsNativeGeminiTextSettlementRequest(ctx *gin.Context, info *relaycommon.RelayInfo) bool {
	if info == nil || info.RelayFormat != types.RelayFormatGemini || ctx != nil && ctx.GetBool("image_generation_call") {
		return false
	}
	modelName := strings.ToLower(info.OriginModelName)
	if info.ChannelMeta != nil {
		modelName += " " + strings.ToLower(info.UpstreamModelName)
	}
	if strings.Contains(modelName, "image") || strings.Contains(modelName, "imagen") || strings.Contains(modelName, "audio") || strings.Contains(modelName, "tts") {
		return false
	}
	if req, ok := info.Request.(*dto.GeminiChatRequest); ok {
		for _, modality := range req.GenerationConfig.ResponseModalities {
			if !strings.EqualFold(modality, "TEXT") {
				return false
			}
		}
		if len(req.GenerationConfig.ImageConfig) > 0 || len(req.GenerationConfig.SpeechConfig) > 0 {
			return false
		}
	}
	path := info.RequestURLPath
	if path == "" && ctx != nil && ctx.Request != nil {
		path = ctx.Request.URL.Path
	}
	path, _, _ = strings.Cut(path, "?")
	return strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent")
}

// IsClaudeTextSettlementRequest applies Claude billing across native and
// compatible client APIs, including aliases routed to a Claude adapter.
func IsClaudeTextSettlementRequest(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) bool {
	if ctx != nil && ctx.GetBool("image_generation_call") {
		return false
	}
	path := ""
	if relayInfo != nil {
		if relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
			return true
		}
		if groupModelFamily(0, relayInfo.OriginModelName) == groupProtocolClaude ||
			relayInfo.ChannelMeta != nil && groupModelFamily(relayInfo.ChannelType, relayInfo.UpstreamModelName) == groupProtocolClaude {
			return true
		}
		path = relayInfo.RequestURLPath
	}
	if path == "" && ctx != nil && ctx.Request != nil && ctx.Request.URL != nil {
		path = ctx.Request.URL.Path
	}
	if queryIndex := strings.IndexByte(path, '?'); queryIndex >= 0 {
		path = path[:queryIndex]
	}
	return path == "/v1/messages"
}

func isFailedTextStreamRefundEligible(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) bool {
	if isGPTTextSettlementRequest(ctx, relayInfo) {
		return true
	}
	if ctx != nil && ctx.GetBool("image_generation_call") {
		return false
	}
	return IsClaudeTextSettlementRequest(ctx, relayInfo)
}

func shouldObserveConfirmedChannelAffinityUsage(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if !isAuthoritativeTextUsage(ctx, relayInfo, usage) {
		return false
	}
	if ctx != nil && ctx.Request != nil && ctx.Request.Context().Err() != nil {
		return false
	}
	if relayInfo == nil || !relayInfo.IsStream {
		return true
	}
	if relayInfo.StreamStatus == nil {
		return false
	}
	if relayInfo.StreamTerminalMarkersRequired &&
		(!relayInfo.StreamTerminalSuccess || !relayInfo.StreamTerminalUsageSeen) {
		return false
	}
	return relayInfo.StreamStatus.IsNormalEnd() && !relayInfo.StreamStatus.HasErrors()
}

func PostTextConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage, extraContent []string) {
	if err := postTextConsumeQuota(ctx, relayInfo, usage, extraContent); err != nil {
		logger.LogError(ctx, "error recording text consumption: "+err.Error())
	}
}

func postTextConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage, extraContent []string) error {
	originUsage := usage
	authoritativeUsage := isAuthoritativeTextUsage(ctx, relayInfo, originUsage)
	claudeTextUsage := IsClaudeTextSettlementRequest(ctx, relayInfo) || usageSemanticFromUsage(relayInfo, usage) == "anthropic"
	estimatedGPTTextUsage := !authoritativeUsage && !claudeTextUsage && isGPTTextSettlementRequest(ctx, relayInfo)
	unconfirmedClaudeMessagesUsage := !authoritativeUsage && claudeTextUsage
	perCallExpression := relayInfo.TieredBillingSnapshot != nil &&
		relayInfo.TieredBillingSnapshot.BillingMode == billingexpr.BillingModePerCallExpr
	geminiFixedStream := !authoritativeUsage && relayInfo.IsStream && (relayInfo.PriceData.UsePrice || perCallExpression) &&
		relayInfo.ChannelMeta != nil && relayInfo.ChannelType == constant.ChannelTypeGemini &&
		IsNativeGeminiTextSettlementRequest(ctx, relayInfo)
	if estimatedGPTTextUsage && relayInfo.GetEstimatePromptTokens() <= 0 &&
		(originUsage == nil || originUsage.PromptTokens <= 0) && relayInfo.Request != nil {
		if requestMeta := relayInfo.Request.GetTokenCountMeta(); requestMeta != nil {
			billingMeta := *requestMeta
			billingMeta.Files = nil
			promptTokens, err := EstimateRequestTokenForBilling(ctx, &billingMeta, relayInfo)
			if err != nil {
				logger.LogWarn(ctx, "unable to estimate prompt tokens for incomplete GPT text response")
			} else if promptTokens > 0 {
				relayInfo.SetEstimatePromptTokens(promptTokens)
			}
		}
	}
	if unconfirmedClaudeMessagesUsage {
		usage = &dto.Usage{UsageSource: "estimated", UsageSemantic: "anthropic"}
	} else {
		usage = normalizeTextSettlementUsage(relayInfo, usage, authoritativeUsage, estimatedGPTTextUsage)
	}
	if estimatedGPTTextUsage {
		usage.CompletionTokenDetails = dto.OutputTokenDetails{}
		usage.InputTokens = 0
		usage.OutputTokens = 0
		usage.ClaudeCacheCreation5mTokens = 0
		usage.ClaudeCacheCreation1hTokens = 0
		usage.Cost = nil
	}
	if !authoritativeUsage {
		recovery := relayInfo.GetStreamRecoverySnapshot()
		if !unconfirmedClaudeMessagesUsage && (relayInfo.HasAmbiguousUpstreamSubmission() || recovery.Accepted) {
			relayInfo.PreservePreConsumedQuota = true
		}
		if unconfirmedClaudeMessagesUsage {
			relayInfo.PreservePreConsumedQuota = false
			extraContent = append(extraContent, "unconfirmed Claude Messages usage; pre-consumed quota refunded")
		} else if geminiFixedStream {
			extraContent = append(extraContent, "Gemini terminal usage unavailable; token counts are estimates")
		} else {
			extraContent = append(extraContent, "authoritative terminal usage unavailable; tokens estimated locally; estimated input treated as cache read")
		}
	}
	if estimatedGPTTextUsage {
		ObserveChannelAffinityUsageCacheByRelayFormat(ctx, usage, relayInfo.GetFinalRequestRelayFormat())
	} else if shouldObserveConfirmedChannelAffinityUsage(ctx, relayInfo, originUsage) {
		ObserveChannelAffinityUsageCacheByRelayFormat(ctx, usage, relayInfo.GetFinalRequestRelayFormat())
	} else {
		ObserveChannelAffinityUsageCacheUnknownFromContext(ctx)
	}

	adminRejectReason := common.GetContextKeyString(ctx, constant.ContextKeyAdminRejectReason)
	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
	if unconfirmedClaudeMessagesUsage {
		// Missing Claude usage refunds the model charge. Completed tools have
		// their own upstream evidence and retain only their actual surcharge.
		summary.Quota = quotaFromDecimalSaturating(summary.ExecutedToolSurchargeQuota)
	}

	var tieredResult *billingexpr.TieredResult
	tieredBillingApplied := false
	if authoritativeUsage || estimatedGPTTextUsage {
		var tieredUsedVars map[string]bool
		if snap := relayInfo.TieredBillingSnapshot; snap != nil {
			tieredUsedVars = billingexpr.UsedVars(snap.ExprString)
		}
		if estimatedGPTTextUsage {
			forcedCacheVars := make(map[string]bool, len(tieredUsedVars)+1)
			for key, used := range tieredUsedVars {
				forcedCacheVars[key] = used
			}
			forcedCacheVars["cr"] = true
			tieredUsedVars = forcedCacheVars
		}
		params := BuildTieredTokenParams(usage, summary.IsClaudeUsageSemantic, tieredUsedVars)
		var tieredOk bool
		var tieredQuota int
		var tieredRes *billingexpr.TieredResult
		if authoritativeUsage {
			tieredOk, tieredQuota, tieredRes = TryTieredSettle(relayInfo, params)
		} else {
			var err error
			tieredOk, tieredQuota, tieredRes, err = TryTieredEstimatedSettle(relayInfo, params)
			if err != nil {
				logger.LogError(ctx, "unable to evaluate tiered pricing for estimated GPT text usage")
				tieredQuota = 0
				extraContent = append(extraContent, "tiered estimate unavailable; no estimated charge applied")
			}
		}
		if tieredOk {
			tieredBillingApplied = true
			tieredResult = tieredRes
			summary.Quota = composeTieredTextQuota(relayInfo, summary, tieredQuota, tieredRes)
			if estimatedGPTTextUsage && summary.TotalTokens == 0 && !perCallExpression {
				summary.Quota = quotaFromDecimalSaturating(summary.ToolCallSurchargeQuota)
			}
		}
	}

	settledFromReservation := false
	if perCallExpression && !authoritativeUsage && !unconfirmedClaudeMessagesUsage && summary.TotalTokens == 0 {
		summary.Quota = composeTieredTextQuota(relayInfo, summary, frozenTextReservationQuota(relayInfo), nil)
		tieredResult = nil
		settledFromReservation = true
	}
	if estimatedGPTTextUsage && relayInfo.PreservePreConsumedQuota {
		if frozenQuota := frozenTextReservationQuota(relayInfo); frozenQuota > 0 && summary.Quota > composeTieredTextQuota(relayInfo, summary, frozenQuota, nil) {
			summary.Quota = composeTieredTextQuota(relayInfo, summary, frozenQuota, nil)
			settledFromReservation = true
			logger.LogWarn(ctx, "unconfirmed GPT text usage exceeded reservation; capping settlement at pre-consumed quota")
		}
	}
	// A token reservation includes the requested maximum output budget, which
	// cannot become actual consumption when an accepted stream loses usage.
	// Fixed per-call billing still retains its agreed request price.
	keepReservationForAcceptedDisconnect := perCallExpression && !geminiFixedStream && !unconfirmedClaudeMessagesUsage &&
		isFailedTextStreamRefundEligible(ctx, relayInfo) &&
		shouldKeepReservationForAcceptedDisconnect(relayInfo, authoritativeUsage)
	if keepReservationForAcceptedDisconnect {
		if frozenQuota := frozenTextReservationQuota(relayInfo); frozenQuota > 0 {
			summary.Quota = composeTieredTextQuota(relayInfo, summary, frozenQuota, nil)
			settledFromReservation = true
			extraContent = append(extraContent, "accepted stream disconnected without authoritative usage; fixed per-call price retained")
		}
	}
	if !estimatedGPTTextUsage && !unconfirmedClaudeMessagesUsage && (!authoritativeUsage || !isFailedTextStreamRefundEligible(ctx, relayInfo)) {
		if quota, preserved := applyPreConsumedQuotaFloor(relayInfo, summary.Quota); preserved {
			summary.Quota = quota
			settledFromReservation = true
			logger.LogWarn(ctx, "accepted upstream stream ended incomplete; preserving pre-consumed quota")
		}
	}

	for _, item := range summary.ToolSurchargeItems {
		cost := decimal.NewFromFloat(item.Price).Mul(decimal.NewFromInt(int64(item.Count))).Div(decimal.NewFromInt(1000)).
			Mul(decimal.NewFromFloat(summary.GroupRatio)).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
		extraContent = append(extraContent, fmt.Sprintf("%s 计费数量 %d，工具花费 %s", item.Name, item.Count, cost.String()))
	}
	if summary.AudioInputPrice > 0 && summary.AudioTokens > 0 {
		extraContent = append(extraContent, fmt.Sprintf("Audio Input 花费 %s", decimal.NewFromFloat(summary.AudioInputPrice).Div(decimal.NewFromInt(1000000)).Mul(decimal.NewFromInt(int64(summary.AudioTokens))).Mul(decimal.NewFromFloat(summary.GroupRatio)).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).String()))
	}
	if summary.ImageGenerationCallPrice > 0 {
		extraContent = append(extraContent, fmt.Sprintf("Image Generation Call 花费 %s", decimal.NewFromFloat(summary.ImageGenerationCallPrice).Mul(decimal.NewFromFloat(summary.GroupRatio)).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).String()))
	}

	refundUnconfirmedFailedStream := !unconfirmedClaudeMessagesUsage && isFailedTextStreamRefundEligible(ctx, relayInfo) &&
		shouldRefundUnconfirmedFailedStream(relayInfo, authoritativeUsage)
	if geminiFixedStream {
		// Native Gemini can lose the usage frame when a client closes the
		// connection after receiving the answer. Keep the configured price
		// only for a successful write, never for a local token estimate.
		refundUnconfirmedFailedStream = !relayInfo.GeminiStreamOutputSent || relayInfo.GeminiStreamRejected
		if status := relayInfo.StreamStatus; status != nil {
			switch status.EndReason {
			case relaycommon.StreamEndReasonDone, relaycommon.StreamEndReasonEOF, relaycommon.StreamEndReasonClientGone:
			default:
				refundUnconfirmedFailedStream = true
			}
		}
		if !refundUnconfirmedFailedStream {
			extraContent = append(extraContent, "Gemini output sent; settled once at the configured per-call price")
		}
	}
	if refundUnconfirmedFailedStream {
		summary.Quota = quotaFromDecimalSaturating(summary.ExecutedToolSurchargeQuota)
		settledFromReservation = false
		extraContent = append(extraContent, "unconfirmed failed stream; pre-consumed quota refunded")
	}

	ambiguousSubmission := relayInfo.HasAmbiguousUpstreamSubmission()
	retainedSubmission := ambiguousSubmission || relayInfo.GetStreamRecoverySnapshot().Accepted
	if retainedSubmission {
		if err := SettleBilling(ctx, relayInfo, summary.Quota); err != nil {
			return fmt.Errorf("settle billing: %w", err)
		}
	}

	if !summary.hasBillableUsage() && !summary.ImageGenerationOnlyBilling && !perCallExpression && !retainedSubmission {
		extraContent = append(extraContent, "上游没有返回计费信息，无法扣费（可能是上游超时）")
		logger.LogError(ctx, fmt.Sprintf("total tokens is 0, cannot consume quota, userId %d, channelId %d, tokenId %d, model %s， pre-consumed quota %d", relayInfo.UserId, relayInfo.ChannelId, relayInfo.TokenId, summary.ModelName, relayInfo.FinalPreConsumedQuota))
	} else {
		model.UpdateUserUsedQuotaAndRequestCount(relayInfo.UserId, summary.Quota)
		model.UpdateChannelUsedQuota(relayInfo.ChannelId, summary.Quota)
	}

	if !retainedSubmission {
		if err := SettleBilling(ctx, relayInfo, summary.Quota); err != nil {
			logger.LogError(ctx, "error settling billing: "+err.Error())
		}
	}

	logModel := summary.ModelName
	if strings.HasPrefix(logModel, "gpt-4-gizmo") {
		logModel = "gpt-4-gizmo-*"
		extraContent = append(extraContent, fmt.Sprintf("模型 %s", summary.ModelName))
	}
	if strings.HasPrefix(logModel, "gpt-4o-gizmo") {
		logModel = "gpt-4o-gizmo-*"
		extraContent = append(extraContent, fmt.Sprintf("模型 %s", summary.ModelName))
	}

	logContent := strings.Join(extraContent, ", ")
	var other map[string]interface{}
	if summary.IsClaudeUsageSemantic {
		other = GenerateClaudeOtherInfo(ctx, relayInfo,
			summary.ModelRatio, summary.GroupRatio, summary.CompletionRatio,
			summary.CacheTokens, summary.CacheRatio,
			summary.CacheCreationTokens, summary.CacheCreationRatio,
			summary.CacheCreationTokens5m, summary.CacheCreationRatio5m,
			summary.CacheCreationTokens1h, summary.CacheCreationRatio1h,
			summary.ModelPrice, relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio)
		other["usage_semantic"] = "anthropic"
	} else {
		other = GenerateTextOtherInfo(ctx, relayInfo, summary.ModelRatio, summary.GroupRatio, summary.CompletionRatio, summary.CacheTokens, summary.CacheRatio, summary.ModelPrice, relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio)
	}
	if usage != nil && usage.CompletionTokenDetails.ReasoningTokens > 0 {
		other["thinking_tokens"] = usage.CompletionTokenDetails.ReasoningTokens
		textOutputTokens := usage.CompletionTokens - usage.CompletionTokenDetails.ReasoningTokens
		if textOutputTokens < 0 {
			textOutputTokens = 0
		}
		other["text_output_tokens"] = textOutputTokens
		other["thinking_tokens_included_in_output"] = true
	}
	if adminRejectReason != "" {
		other["reject_reason"] = adminRejectReason
	}
	if !authoritativeUsage {
		other["usage_unconfirmed"] = true
		other["usage_source"] = "estimated"
		if geminiFixedStream {
			other["gemini_output_sent"] = relayInfo.GeminiStreamOutputSent
			other["settled_per_call"] = !refundUnconfirmedFailedStream
		} else if estimatedGPTTextUsage {
			other["settled_from_estimate"] = true
			other["estimated_cache_assumed"] = true
		}
		if settledFromReservation {
			other["settled_from_reservation"] = true
		}
		if refundUnconfirmedFailedStream {
			other["unconfirmed_stream_charge_refunded"] = true
		}
		if unconfirmedClaudeMessagesUsage {
			other["unconfirmed_usage_charge_refunded"] = true
		}
		recovery := relayInfo.GetStreamRecoverySnapshot()
		if recovery.DrainResult != relaycommon.StreamDrainResultNone {
			other["stream_recovery_result"] = recovery.DrainResult
		}
		relayInfo.SetStreamBillingBasis(relaycommon.StreamBillingBasisEstimatedPreconsume)
	} else {
		other["usage_source"] = usage.UsageSource
	}
	if summary.ImageTokens != 0 {
		other["image"] = true
		other["image_ratio"] = summary.ImageRatio
		other["image_output"] = summary.ImageTokens
	}
	if summary.WebSearchCallCount > 0 {
		other["web_search"] = true
		other["web_search_call_count"] = summary.WebSearchCallCount
		other["web_search_price"] = summary.WebSearchPrice
	} else if summary.ClaudeWebSearchCallCount > 0 {
		other["web_search"] = true
		other["web_search_call_count"] = summary.ClaudeWebSearchCallCount
		other["web_search_price"] = summary.ClaudeWebSearchPrice
	}
	if summary.FileSearchCallCount > 0 {
		other["file_search"] = true
		other["file_search_call_count"] = summary.FileSearchCallCount
		other["file_search_price"] = summary.FileSearchPrice
	}
	if len(summary.ToolSurchargeItems) > 0 {
		other["tool_surcharges"] = summary.ToolSurchargeItems
	}
	if summary.AudioInputPrice > 0 && summary.AudioTokens > 0 {
		other["audio_input_seperate_price"] = true
		other["audio_input_token_count"] = summary.AudioTokens
		other["audio_input_price"] = summary.AudioInputPrice
	}
	if summary.ImageGenerationCallPrice > 0 {
		other["image_generation_call"] = true
		other["image_generation_call_price"] = summary.ImageGenerationCallPrice
	}
	if summary.ImageGenerationOnlyBilling {
		other["billing_mode"] = "image"
		other["image_generation_only"] = true
	}
	if summary.CacheCreationTokens > 0 {
		other["cache_creation_tokens"] = summary.CacheCreationTokens
		other["cache_creation_ratio"] = summary.CacheCreationRatio
	}
	if summary.CacheCreationTokens5m > 0 {
		other["cache_creation_tokens_5m"] = summary.CacheCreationTokens5m
		other["cache_creation_ratio_5m"] = summary.CacheCreationRatio5m
	}
	if summary.CacheCreationTokens1h > 0 {
		other["cache_creation_tokens_1h"] = summary.CacheCreationTokens1h
		other["cache_creation_ratio_1h"] = summary.CacheCreationRatio1h
	}
	cacheWriteTokens := cacheWriteTokensTotal(summary)
	if cacheWriteTokens > 0 {
		// cache_write_tokens: normalized cache creation total for UI display.
		// If split 5m/1h values are present, this is their sum; otherwise it falls back
		// to cache_creation_tokens.
		other["cache_write_tokens"] = cacheWriteTokens
	}
	if relayInfo.GetFinalRequestRelayFormat() != types.RelayFormatClaude && usage != nil && usage.UsageSource != "" && usage.InputTokens > 0 {
		// input_tokens_total: explicit normalized total input used by the usage log UI.
		// Only write this field when upstream/current conversion has already provided a
		// reliable total input value and tagged the usage source. Do not infer it from
		// prompt/cache fields here, otherwise old upstream payloads may be double-counted.
		other["input_tokens_total"] = usage.InputTokens
	}
	if tieredBillingApplied || !authoritativeUsage && relayInfo.TieredBillingSnapshot != nil {
		InjectTieredBillingInfo(other, relayInfo, tieredResult)
		if !authoritativeUsage {
			estimatedTier := relayInfo.TieredBillingSnapshot.EstimatedTier
			if tieredResult != nil && tieredResult.MatchedTier != "" {
				estimatedTier = tieredResult.MatchedTier
			}
			other["estimated_tier"] = estimatedTier
			other["settled_from_reservation"] = settledFromReservation
		}
	}

	if err := model.RecordConsumeLogWithError(ctx, relayInfo.UserId, model.RecordConsumeLogParams{
		ChannelId:           relayInfo.ChannelId,
		PromptTokens:        summary.PromptTokens,
		CompletionTokens:    summary.CompletionTokens,
		ModelName:           logModel,
		ActualResponseModel: relayInfo.ActualResponseModel,
		TokenName:           summary.TokenName,
		Quota:               summary.Quota,
		Content:             logContent,
		TokenId:             relayInfo.TokenId,
		UseTimeSeconds:      int(summary.UseTimeSeconds),
		IsStream:            relayInfo.IsStream,
		Group:               relayInfo.UsingGroup,
		Other:               other,
	}); err != nil {
		if !ambiguousSubmission {
			logger.LogError(ctx, "failed to record consume log: "+err.Error())
			return nil
		}
		return fmt.Errorf("record consume log: %w", err)
	}
	gopool.Go(func() {
		perfmetrics.RecordRelaySample(relayInfo, true, int64(summary.CompletionTokens))
	})
	return nil
}
