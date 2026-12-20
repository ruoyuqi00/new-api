package relayconvert

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/samber/lo"
)

func normalizeChatImageURLToString(v any) any {
	switch vv := v.(type) {
	case string:
		return vv
	case map[string]any:
		if url := common.Interface2String(vv["url"]); url != "" {
			return url
		}
		return v
	case dto.MessageImageUrl:
		if vv.Url != "" {
			return vv.Url
		}
		return v
	case *dto.MessageImageUrl:
		if vv != nil && vv.Url != "" {
			return vv.Url
		}
		return v
	default:
		return v
	}
}

func convertChatResponseFormatToResponsesText(reqFormat *dto.ResponseFormat) json.RawMessage {
	if reqFormat == nil || strings.TrimSpace(reqFormat.Type) == "" {
		return nil
	}

	typeRaw, _ := common.Marshal(reqFormat.Type)
	format := map[string]json.RawMessage{
		"type": typeRaw,
	}

	if reqFormat.Type == "json_schema" && len(reqFormat.JsonSchema) > 0 {
		var chatSchema map[string]json.RawMessage
		if err := common.Unmarshal(reqFormat.JsonSchema, &chatSchema); err == nil {
			for key, value := range chatSchema {
				if key == "type" {
					continue
				}
				format[key] = value
			}

			var nested map[string]json.RawMessage
			if common.GetJsonType(format["json_schema"]) == "object" && common.Unmarshal(format["json_schema"], &nested) == nil {
				for key, value := range nested {
					if _, exists := format[key]; !exists {
						format[key] = value
					}
				}
				delete(format, "json_schema")
			}
		} else {
			format["json_schema"] = reqFormat.JsonSchema
		}
	}

	textRaw, _ := common.Marshal(map[string]any{
		"format": format,
	})
	return textRaw
}

func ChatCompletionsRequestToResponsesRequest(req *dto.GeneralOpenAIRequest) (*dto.OpenAIResponsesRequest, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	if req.Model == "" {
		return nil, errors.New("model is required")
	}
	if lo.FromPtrOr(req.N, 1) > 1 {
		return nil, fmt.Errorf("n>1 is not supported in responses compatibility mode")
	}

	var instructionsParts []string
	inputItems := make([]map[string]any, 0, len(req.Messages))
	customCallIDs := make(map[string]bool)

	for _, msg := range req.Messages {
		role := strings.TrimSpace(msg.Role)
		if role == "" {
			continue
		}
		var toolItems []map[string]any
		if role == "assistant" {
			for _, call := range msg.ParseToolCalls() {
				item, err := chatToolCallToResponsesItem(call)
				if err != nil {
					return nil, err
				}
				if item != nil {
					toolItems = append(toolItems, item)
					customCallIDs[call.ID] = call.Type == dto.CustomType
				}
			}
		}

		if role == "tool" || role == "function" {
			callID := strings.TrimSpace(msg.ToolCallId)

			var output any
			if msg.Content == nil {
				output = ""
			} else if msg.IsStringContent() {
				output = msg.StringContent()
			} else {
				if b, err := common.Marshal(msg.Content); err == nil {
					output = string(b)
				} else {
					output = fmt.Sprintf("%v", msg.Content)
				}
			}

			if callID == "" {
				inputItems = append(inputItems, map[string]any{
					"role":    "user",
					"content": fmt.Sprintf("[tool_output_missing_call_id] %v", output),
				})
				continue
			}

			outputType := "function_call_output"
			if customCallIDs[callID] {
				outputType = "custom_tool_call_output"
			}
			inputItems = append(inputItems, map[string]any{
				"type":    outputType,
				"call_id": callID,
				"output":  output,
			})
			continue
		}

		// Prefer mapping system/developer messages into `instructions`.
		if role == "system" || role == "developer" {
			if msg.Content == nil {
				continue
			}
			if msg.IsStringContent() {
				if s := strings.TrimSpace(msg.StringContent()); s != "" {
					instructionsParts = append(instructionsParts, s)
				}
				continue
			}
			parts := msg.ParseContent()
			var sb strings.Builder
			for _, part := range parts {
				if part.Type == dto.ContentTypeText && strings.TrimSpace(part.Text) != "" {
					if sb.Len() > 0 {
						sb.WriteString("\n")
					}
					sb.WriteString(part.Text)
				}
			}
			if s := strings.TrimSpace(sb.String()); s != "" {
				instructionsParts = append(instructionsParts, s)
			}
			continue
		}

		item := map[string]any{
			"role": role,
		}

		if msg.Content == nil {
			item["content"] = ""
			inputItems = append(inputItems, item)

			inputItems = append(inputItems, toolItems...)
			continue
		}

		if msg.IsStringContent() {
			item["content"] = msg.StringContent()
			inputItems = append(inputItems, item)

			inputItems = append(inputItems, toolItems...)
			continue
		}

		parts := msg.ParseContent()
		contentParts := make([]map[string]any, 0, len(parts))
		for _, part := range parts {
			switch part.Type {
			case dto.ContentTypeText:
				textType := "input_text"
				if role == "assistant" {
					textType = "output_text"
				}
				contentParts = append(contentParts, map[string]any{
					"type": textType,
					"text": part.Text,
				})
			case dto.ContentTypeImageURL:
				contentParts = append(contentParts, map[string]any{
					"type":      "input_image",
					"image_url": normalizeChatImageURLToString(part.ImageUrl),
				})
			case dto.ContentTypeInputAudio:
				contentParts = append(contentParts, map[string]any{
					"type":        "input_audio",
					"input_audio": part.InputAudio,
				})
			case dto.ContentTypeFile:
				contentParts = append(contentParts, map[string]any{
					"type": "input_file",
					"file": part.File,
				})
			case dto.ContentTypeVideoUrl:
				contentParts = append(contentParts, map[string]any{
					"type":      "input_video",
					"video_url": part.VideoUrl,
				})
			default:
				contentParts = append(contentParts, map[string]any{
					"type": part.Type,
				})
			}
		}
		item["content"] = contentParts
		inputItems = append(inputItems, item)

		inputItems = append(inputItems, toolItems...)
	}

	inputRaw, err := common.Marshal(inputItems)
	if err != nil {
		return nil, err
	}

	var instructionsRaw json.RawMessage
	if len(instructionsParts) > 0 {
		instructions := strings.Join(instructionsParts, "\n\n")
		instructionsRaw, _ = common.Marshal(instructions)
	}

	var toolsRaw json.RawMessage
	if req.Tools != nil {
		tools := make([]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			var definition map[string]json.RawMessage
			switch tool.Type {
			case "function":
				data, err := common.Marshal(tool.Function)
				if err != nil {
					return nil, err
				}
				if err := common.Unmarshal(data, &definition); err != nil {
					return nil, err
				}
				for key, raw := range tool.ExtraFields {
					if _, exists := definition[key]; !exists {
						definition[key] = raw
					}
				}
			case dto.CustomType:
				data := tool.Custom
				if len(data) == 0 {
					var err error
					data, err = common.Marshal(tool.ExtraFields)
					if err != nil {
						return nil, err
					}
				}
				if common.GetJsonType(data) != "object" || common.Unmarshal(data, &definition) != nil || common.GetJsonType(definition["name"]) != "string" || strings.TrimSpace(common.JsonRawMessageToString(definition["name"])) == "" {
					return nil, fmt.Errorf("custom tool declaration requires a name and object definition")
				}
				for key, raw := range tool.ExtraFields {
					if _, exists := definition[key]; !exists {
						definition[key] = raw
					}
				}
			default:
				// Native Responses extensions keep their original top-level shape.
				definition = make(map[string]json.RawMessage, len(tool.ExtraFields)+1)
				if len(tool.Custom) > 0 && common.GetJsonType(tool.Custom) != "null" {
					if common.GetJsonType(tool.Custom) != "object" || common.Unmarshal(tool.Custom, &definition) != nil {
						return nil, fmt.Errorf("invalid tool definition: expected object")
					}
				}
				for key, raw := range tool.ExtraFields {
					definition[key] = raw
				}
			}
			definition["type"], _ = common.Marshal(tool.Type)
			tools = append(tools, definition)
		}
		toolsRaw, _ = common.Marshal(tools)
	}

	var toolChoiceRaw json.RawMessage
	if req.ToolChoice != nil {
		switch v := req.ToolChoice.(type) {
		case string:
			toolChoiceRaw, _ = common.Marshal(v)
		default:
			var m map[string]any
			if b, err := common.Marshal(v); err == nil {
				_ = common.Unmarshal(b, &m)
			}
			if m == nil {
				toolChoiceRaw, _ = common.Marshal(v)
			} else if t, _ := m["type"].(string); t == "function" || t == dto.CustomType {
				// Chat: {"type":"function","function":{"name":"..."}}
				// Responses: {"type":"function","name":"..."}
				if nested, ok := m[t].(map[string]any); ok {
					for key, value := range nested {
						m[key] = value
					}
					delete(m, t)
				}
				toolChoiceRaw, _ = common.Marshal(m)
			} else {
				toolChoiceRaw, _ = common.Marshal(v)
			}
		}
	}

	var parallelToolCallsRaw json.RawMessage
	if req.ParallelTooCalls != nil {
		parallelToolCallsRaw, _ = common.Marshal(*req.ParallelTooCalls)
	}

	textRaw := convertChatResponseFormatToResponsesText(req.ResponseFormat)

	maxOutputTokens := lo.FromPtrOr(req.MaxTokens, uint(0))
	maxCompletionTokens := lo.FromPtrOr(req.MaxCompletionTokens, uint(0))
	if maxCompletionTokens > maxOutputTokens {
		maxOutputTokens = maxCompletionTokens
	}
	// OpenAI Responses API rejects max_output_tokens < 16 when explicitly provided.
	//if maxOutputTokens > 0 && maxOutputTokens < 16 {
	//	maxOutputTokens = 16
	//}

	var topP *float64
	if req.TopP != nil {
		topP = common.GetPointer(lo.FromPtr(req.TopP))
	}

	out := &dto.OpenAIResponsesRequest{
		Model:                req.Model,
		Input:                inputRaw,
		Instructions:         instructionsRaw,
		Stream:               req.Stream,
		Temperature:          req.Temperature,
		Text:                 textRaw,
		ToolChoice:           toolChoiceRaw,
		Tools:                toolsRaw,
		TopP:                 topP,
		User:                 req.User,
		ParallelToolCalls:    parallelToolCallsRaw,
		Store:                req.Store,
		Metadata:             req.Metadata,
		PromptCacheRetention: req.PromptCacheRetention,
	}
	if strings.TrimSpace(req.PromptCacheKey) != "" {
		out.PromptCacheKey, err = common.Marshal(req.PromptCacheKey)
		if err != nil {
			return nil, err
		}
	}
	if req.MaxTokens != nil || req.MaxCompletionTokens != nil {
		out.MaxOutputTokens = lo.ToPtr(maxOutputTokens)
	}
	_, baseModel := reasoning.ParseOpenAIReasoningEffortFromModelSuffix(req.Model)
	if common.IsOpenAIGPT63AstraModel(baseModel) {
		if req.MaxCompletionTokens != nil {
			out.MaxOutputTokens = req.MaxCompletionTokens
		}
		out.Temperature = nil
		out.TopP = nil
		if tier := common.JsonRawMessageToString(req.ServiceTier); tier == "fast" || tier == "priority" {
			out.ServiceTier = tier
		}
	}

	if req.ReasoningEffort != "" {
		out.Reasoning = &dto.Reasoning{
			Effort:  req.ReasoningEffort,
			Summary: "detailed",
		}
	}

	return out, nil
}

func chatToolCallToResponsesItem(call dto.ToolCallRequest) (map[string]any, error) {
	if strings.TrimSpace(call.ID) == "" {
		if call.Type == dto.CustomType {
			return nil, fmt.Errorf("custom tool call is missing id")
		}
		return nil, nil
	}
	item := map[string]any{"call_id": call.ID}
	for key, raw := range call.ExtraFields {
		item[key] = raw
	}
	switch call.Type {
	case "", "function":
		if strings.TrimSpace(call.Function.Name) == "" {
			return nil, nil
		}
		for key, raw := range call.Function.ExtraFields {
			if _, exists := item[key]; !exists {
				item[key] = raw
			}
		}
		item["type"], item["name"], item["arguments"] = "function_call", call.Function.Name, call.Function.Arguments
	case dto.CustomType:
		var custom map[string]json.RawMessage
		if common.GetJsonType(call.Custom) != "object" || common.Unmarshal(call.Custom, &custom) != nil {
			return nil, fmt.Errorf("custom tool call requires an object with name and string input")
		}
		name := strings.TrimSpace(common.JsonRawMessageToString(custom["name"]))
		if common.GetJsonType(custom["name"]) != "string" || name == "" || common.GetJsonType(custom["input"]) != "string" {
			return nil, fmt.Errorf("custom tool call requires name and string input")
		}
		for key, raw := range custom {
			switch key {
			case "type", "id", "call_id", "name", "input":
			default:
				item[key] = raw
			}
		}
		item["type"], item["name"], item["input"] = "custom_tool_call", name, common.JsonRawMessageToString(custom["input"])
	default:
		return nil, fmt.Errorf("tool call type %q has no Responses conversion; use /v1/responses with its native tool format", call.Type)
	}
	item["call_id"] = call.ID
	return item, nil
}
