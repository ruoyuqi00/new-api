package dto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/gjson"
)

func unsupportedClaudeChatTool(feature string) error {
	return fmt.Errorf("Claude %s cannot be faithfully converted to Chat Completions; use native /v1/messages with a Claude channel", feature)
}

// ValidateChatToolCompatibility keeps native Claude tool execution state out of
// conversions that can only represent client function calls.
func (r *ClaudeRequest) ValidateChatToolCompatibility() error {
	mcpServers := bytes.TrimSpace(r.McpServers)
	if len(mcpServers) > 0 && !bytes.Equal(mcpServers, []byte("null")) && !bytes.Equal(mcpServers, []byte("[]")) {
		return unsupportedClaudeChatTool("mcp_servers")
	}
	tools, err := common.Any2Type[[]map[string]json.RawMessage](r.Tools)
	if err != nil {
		return fmt.Errorf("invalid Claude tools: %w; use native /v1/messages", err)
	}
	for _, tool := range tools {
		toolType := gjson.ParseBytes(tool["type"]).String()
		if toolType != "" && toolType != "custom" {
			return unsupportedClaudeChatTool("tool type " + toolType)
		}
		for field, value := range tool {
			switch field {
			case "type", "name", "description", "input_schema", "strict", "cache_control":
			case "defer_loading", "eager_input_streaming":
				if flag := bytes.TrimSpace(value); !bytes.Equal(flag, []byte("false")) && !bytes.Equal(flag, []byte("null")) {
					return unsupportedClaudeChatTool(field)
				}
			case "allowed_callers":
				var callers []string
				if err := common.Unmarshal(value, &callers); err != nil {
					return unsupportedClaudeChatTool(field)
				}
				for _, caller := range callers {
					if caller != "direct" {
						return unsupportedClaudeChatTool(field)
					}
				}
			default:
				return unsupportedClaudeChatTool("tool field " + field)
			}
		}
	}
	for _, message := range r.Messages {
		if err := validateClaudeChatContent(message.Content, false); err != nil {
			return err
		}
	}
	if r.ToolChoice != nil {
		choice, err := common.Any2Type[map[string]json.RawMessage](r.ToolChoice)
		if err != nil {
			return unsupportedClaudeChatTool("tool_choice")
		}
		switch gjson.ParseBytes(choice["type"]).String() {
		case "auto", "any", "none":
		case "tool":
			if gjson.ParseBytes(choice["name"]).String() == "" {
				return unsupportedClaudeChatTool("tool_choice without a tool name")
			}
		default:
			return unsupportedClaudeChatTool("tool_choice")
		}
		for field := range choice {
			if field != "type" && field != "name" && field != "disable_parallel_tool_use" {
				return unsupportedClaudeChatTool("tool_choice field " + field)
			}
		}
	}
	return nil
}

func validateClaudeChatContent(content any, toolResult bool) error {
	if content == nil {
		return nil
	}
	if _, ok := content.(string); ok {
		return nil
	}
	blocks, err := common.Any2Type[[]map[string]json.RawMessage](content)
	if err != nil {
		return fmt.Errorf("invalid Claude content: %w; use native /v1/messages", err)
	}
	for _, block := range blocks {
		blockType := gjson.ParseBytes(block["type"]).String()
		if toolResult && (blockType == "thinking" || blockType == "redacted_thinking" || len(block["signature"]) > 0) {
			return unsupportedClaudeChatTool("signed tool_result content " + blockType)
		}
		switch blockType {
		case "text", "input_text", "image":
		case "tool_use":
			if toolResult {
				return unsupportedClaudeChatTool("tool_result content " + blockType)
			}
			if caller := block["caller"]; len(caller) > 0 && string(caller) != "null" {
				if gjson.GetBytes(caller, "type").String() != "direct" {
					return unsupportedClaudeChatTool("tool_use caller")
				}
			}
		case "tool_result":
			if toolResult {
				return unsupportedClaudeChatTool("nested tool_result")
			}
			if raw := block["content"]; len(raw) > 0 {
				var nested any
				if err := common.Unmarshal(raw, &nested); err != nil {
					return fmt.Errorf("invalid Claude tool_result content: %w", err)
				}
				if err := validateClaudeChatContent(nested, true); err != nil {
					return err
				}
			}
		default:
			if strings.Contains(blockType, "tool") || strings.HasPrefix(blockType, "mcp_") {
				return unsupportedClaudeChatTool("content type " + blockType)
			}
		}
	}
	return nil
}

func unsupportedChatClaudeTool(feature string) error {
	return fmt.Errorf("Chat Completions %s cannot be faithfully converted to Claude Messages; use native /v1/responses with a compatible OpenAI channel or native /v1/messages with Claude tools", feature)
}

// ValidateClaudeToolCompatibility applies only when translating a Chat request.
// Native Claude Messages requests retain their declarations and content verbatim.
func (r *GeneralOpenAIRequest) ValidateClaudeToolCompatibility() error {
	for _, tool := range r.Tools {
		if err := validateChatClaudeTool(tool); err != nil {
			return err
		}
	}
	for _, message := range r.Messages {
		if len(message.ToolCalls) > 0 {
			var calls []ToolCallRequest
			if err := common.Unmarshal(message.ToolCalls, &calls); err != nil {
				return fmt.Errorf("invalid Chat tool_calls: %w; use native /v1/responses", err)
			}
			for _, call := range calls {
				if err := validateChatClaudeTool(call); err != nil {
					return err
				}
			}
		}
	}
	if r.ToolChoice == nil {
		return nil
	}
	if choice, ok := r.ToolChoice.(string); ok {
		switch choice {
		case "auto", "required", "none":
			return nil
		default:
			return unsupportedChatClaudeTool("tool_choice " + choice)
		}
	}
	choice, err := common.Any2Type[map[string]json.RawMessage](r.ToolChoice)
	if err != nil {
		return unsupportedChatClaudeTool("tool_choice")
	}
	if kind := gjson.ParseBytes(choice["type"]).String(); kind != "function" && kind != "" {
		return unsupportedChatClaudeTool("tool_choice " + kind)
	}
	function, err := common.Any2Type[map[string]json.RawMessage](choice["function"])
	if err != nil || gjson.ParseBytes(function["name"]).String() == "" || len(function) != 1 || len(choice) > 2 {
		return unsupportedChatClaudeTool("tool_choice")
	}
	return nil
}

func validateChatClaudeTool(tool ToolCallRequest) error {
	if tool.Type != "function" {
		return unsupportedChatClaudeTool("tool type " + tool.Type)
	}
	if len(tool.Custom) > 0 && !bytes.Equal(bytes.TrimSpace(tool.Custom), []byte("null")) {
		return unsupportedChatClaudeTool("custom tool")
	}
	for _, fields := range []map[string]json.RawMessage{tool.ExtraFields, tool.Function.ExtraFields} {
		for field, value := range fields {
			switch field {
			case "cache_control":
				continue
			case "defer_loading", "eager_input_streaming":
				if flag := bytes.TrimSpace(value); bytes.Equal(flag, []byte("false")) || bytes.Equal(flag, []byte("null")) {
					continue
				}
			}
			return unsupportedChatClaudeTool("tool field " + field)
		}
	}
	return nil
}
