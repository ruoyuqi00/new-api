package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/tidwall/gjson"
)

func validateGeminiInteraction(body []byte) (string, string, *types.TokenCountMeta, error) {
	request := gjson.ParseBytes(body)
	if !gjson.ValidBytes(body) || !request.IsObject() ||
		relaycommon.ValidateResponsesFieldNames(request, "model", "input", "previous_interaction_id", "stream", "background", "store", "tools", "generation_config", "system_instruction", "service_tier", "agent", "agent_config", "response_modalities", "response_format") != nil {
		return "", "", nil, errors.New("expected an unambiguous JSON object")
	}
	modelName := request.Get("model")
	if modelName.Type != gjson.String || strings.TrimSpace(modelName.Str) == "" {
		return "", "", nil, errors.New("model is required")
	}
	parent := request.Get("previous_interaction_id")
	if parent.Exists() && parent.Type != gjson.String && parent.Type != gjson.Null {
		return "", "", nil, errors.New("previous_interaction_id must be a string")
	}
	if background := request.Get("background"); background.Exists() && background.Type != gjson.False && background.Type != gjson.Null {
		return "", "", nil, errors.New("background interactions are not enabled")
	}
	if stream := request.Get("stream"); stream.Exists() && stream.Type != gjson.True && stream.Type != gjson.False && stream.Type != gjson.Null {
		return "", "", nil, errors.New("stream must be a boolean")
	}
	if store := request.Get("store"); store.Exists() && store.Type != gjson.False && store.Type != gjson.True && store.Type != gjson.Null {
		return "", "", nil, errors.New("store must be a boolean")
	}
	for _, field := range []string{"agent", "agent_config", "service_tier", "response_modalities"} {
		if value := request.Get(field); value.Exists() && value.Type != gjson.Null {
			return "", "", nil, errors.New(field + " is not enabled for this interaction")
		}
	}
	for _, format := range request.Get("response_format").Array() {
		if format.Get("type").Str != "text" {
			return "", "", nil, errors.New("this interaction accepts only text output")
		}
	}
	input := request.Get("input")
	var containsUnsupportedInput bool
	if input.IsObject() || input.IsArray() {
		// Other content types need modality-specific usage and resource
		// authorization. Text and client tool steps retain their original JSON.
		var checkInput func(gjson.Result)
		checkInput = func(value gjson.Result) {
			if containsUnsupportedInput {
				return
			}
			switch value.Get("type").Str {
			case "image", "audio", "video", "document", "file", "file_search":
				containsUnsupportedInput = true
				return
			}
			value.ForEach(func(key, item gjson.Result) bool {
				switch key.Str {
				case "arguments", "result", "output", "text":
					return true
				}
				if item.IsArray() || item.IsObject() {
					checkInput(item)
				}
				return !containsUnsupportedInput
			})
		}
		checkInput(input)
	}
	if input.Type != gjson.String && !input.IsArray() && !input.IsObject() {
		return "", "", nil, errors.New("input is required")
	}
	if containsUnsupportedInput {
		return "", "", nil, errors.New("this interaction accepts text and client function calls")
	}
	tools := request.Get("tools")
	if tools.Exists() && tools.Type != gjson.Null && !tools.IsArray() {
		return "", "", nil, errors.New("tools must be an array")
	}
	for _, tool := range tools.Array() {
		if tool.Get("type").Str != "function" {
			return "", "", nil, errors.New("hosted tools are not enabled for Gemini Interactions")
		}
	}
	parts := []string{input.Raw}
	for _, field := range []string{"system_instruction", "tools"} {
		if value := request.Get(field); value.Exists() {
			parts = append(parts, value.Raw)
		}
	}
	meta := &types.TokenCountMeta{TokenType: types.TokenTypeTokenizer, CombineText: strings.Join(parts, "\n")}
	if output := request.Get("generation_config.max_output_tokens"); output.Exists() {
		n, err := strconv.Atoi(output.Raw)
		if err != nil || n < 0 || n > 1_000_000 {
			return "", "", nil, errors.New("invalid max_output_tokens")
		}
		meta.MaxTokens = n
	}
	return modelName.Str, parent.Str, meta, nil
}

func geminiInteractionUsage(body []byte) (*dto.Usage, error) {
	report := gjson.GetBytes(body, "usage")
	if !gjson.ValidBytes(body) || !report.IsObject() || !report.Get("total_input_tokens").Exists() || !report.Get("total_output_tokens").Exists() {
		return nil, errors.New("missing Gemini interaction usage")
	}
	counts := make(map[string]int)
	for _, key := range []string{"total_input_tokens", "total_output_tokens", "total_cached_tokens", "total_tool_use_tokens", "total_thought_tokens"} {
		value := report.Get(key)
		if !value.Exists() {
			continue
		}
		count, err := strconv.Atoi(value.Raw)
		if err != nil || count < 0 || count > 1_000_000_000 {
			return nil, errors.New("invalid Gemini interaction usage")
		}
		counts[key] = count
	}
	input := counts["total_input_tokens"]
	output := counts["total_output_tokens"] + counts["total_thought_tokens"]
	cached := counts["total_cached_tokens"]
	if cached > input {
		return nil, errors.New("invalid Gemini interaction cache usage")
	}
	usage := &dto.Usage{PromptTokens: input, CompletionTokens: output, TotalTokens: input + output}
	usage.PromptTokensDetails.CachedTokens = cached
	usage.CompletionTokenDetails.ReasoningTokens = counts["total_thought_tokens"]
	return usage, nil
}
