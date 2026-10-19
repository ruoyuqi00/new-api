package gemini

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// EmitEstimatedNativeTextUsage exposes the same conservative estimate used by
// settlement, while explicitly leaving the upstream completion unconfirmed.
func EmitEstimatedNativeTextUsage(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) (*dto.Usage, error) {
	if !service.IsNativeGeminiTextSettlementRequest(c, info) || !info.IsStream || info.StreamTerminalUsageSeen {
		return usage, nil
	}
	if usage != nil && usage.UsageSource != "estimated" && service.ValidUsage(usage) {
		return usage, nil
	}
	if usage == nil || usage.PromptTokens <= 0 {
		usage = service.ResponseText2Usage(c, "", info.UpstreamModelName, info.GetEstimatePromptTokens())
	}
	usage = service.NormalizeEstimatedGPTTextUsage(usage)
	if c == nil || c.Request == nil || c.Request.Context().Err() != nil || info.StreamEstimatedTerminalSent {
		return usage, nil
	}
	body, err := common.Marshal(gin.H{
		"candidates": []gin.H{{"index": 0, "content": gin.H{"role": "model", "parts": []any{}},
			"finishReason": "OTHER", "finishMessage": "Gateway estimated usage; upstream completion unconfirmed"}},
		"usageMetadata": gin.H{"promptTokenCount": usage.PromptTokens, "cachedContentTokenCount": usage.PromptTokens,
			"candidatesTokenCount": usage.CompletionTokens, "totalTokenCount": usage.TotalTokens},
		"usageSource": "estimated", "usageUnconfirmed": true,
	})
	if err != nil {
		return usage, err
	}
	helper.PrepareEventStreamHeaders(c, nil)
	if err := helper.StringData(c, string(body)); err != nil {
		return usage, err
	}
	info.StreamEstimatedTerminalSent = true
	return usage, nil
}
