package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/tidwall/gjson"
)

// Adapter totals retain their native accounting semantics. Raw field presence
// keeps unreported details unknown, even when the adapter's scalar is zero.
func normalizeQualityMonitorUsage(raw gjson.Result, usage *dto.Usage, claude bool) model.QualityMonitorUsage {
	result := model.QualityMonitorUsage{UsageSource: common.GetPointer("unavailable")}
	if usage == nil {
		return result
	}
	if usage.UsageSource == "estimated" {
		result.UsageSource = common.GetPointer("estimated")
		return result
	}
	if !raw.IsObject() {
		return result
	}
	if field := raw.Get("input_tokens"); field.Type == gjson.Number && field.Int() >= 0 {
		result.InputTokens = common.GetPointer(usage.PromptTokens)
	}
	if field := raw.Get("output_tokens"); field.Type == gjson.Number && field.Int() >= 0 {
		result.OutputTokens = common.GetPointer(usage.CompletionTokens)
	}
	if field := raw.Get("total_tokens"); field.Type == gjson.Number && field.Int() >= 0 {
		result.TotalTokens = common.GetPointer(int(field.Int()))
	} else if result.InputTokens != nil && result.OutputTokens != nil {
		result.TotalTokens = common.GetPointer(usage.TotalTokens)
	}
	if result.InputTokens != nil || result.OutputTokens != nil {
		source := usage.UsageSource
		if source == "" {
			source = "upstream"
		}
		result.UsageSource = &source
	}
	cachedPath, reasoningPath := "input_tokens_details.cached_tokens", "output_tokens_details.reasoning_tokens"
	if claude {
		cachedPath, reasoningPath = "cache_read_input_tokens", "output_tokens_details.thinking_tokens"
	}
	if field := raw.Get(cachedPath); field.Type == gjson.Number && field.Int() >= 0 {
		result.CachedTokens = common.GetPointer(usage.PromptTokensDetails.CachedTokens)
	}
	// Some Responses adapters omit reasoning detail from dto.Usage. Preserve
	// the provider's explicit count from the same normalized native response.
	if field := raw.Get(reasoningPath); field.Type == gjson.Number && field.Int() >= 0 {
		result.ReasoningTokens = common.GetPointer(int(field.Int()))
	}
	return result
}
