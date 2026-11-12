package claude

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/tidwall/gjson"
)

type claudeBilledToolCall struct {
	callType   string
	name       string
	id         string
	inputValid bool
	input      strings.Builder
	completed  bool
}

// Successful hosted results prove work even if a later model turn fails.
// Server-tool starts alone do not prove a billable execution.
func completedClaudeHostedTool(block gjson.Result) (string, string) {
	id := block.Get("tool_use_id").String()
	if id == "" {
		return "", ""
	}
	content := block.Get("content")
	resultType := content.Get("type").String()
	switch block.Get("type").String() {
	case "web_search_tool_result":
		if content.IsArray() {
			return "web_search_call", id
		}
	case "web_fetch_tool_result":
		if resultType == "web_fetch_result" {
			return "web_fetch_call", id
		}
	case "tool_search_tool_result":
		if resultType == "tool_search_tool_search_result" {
			return "tool_search_call", id
		}
		if content.IsArray() {
			for _, reference := range content.Array() {
				if reference.Get("type").String() != "tool_reference" {
					return "", ""
				}
			}
			return "tool_search_call", id
		}
	case "code_execution_tool_result":
		if resultType == "code_execution_result" {
			return "code_execution_call", id
		}
	case "bash_code_execution_tool_result":
		if resultType == "bash_code_execution_result" {
			return "code_execution_call", id
		}
	case "text_editor_code_execution_tool_result":
		switch resultType {
		case "text_editor_code_execution_view_result", "text_editor_code_execution_create_result", "text_editor_code_execution_str_replace_result":
			return "code_execution_call", id
		}
	}
	return "", ""
}

func recordClaudeResponseToolUsage(info *relaycommon.RelayInfo, raw []byte, stopReason string) {
	for _, block := range gjson.GetBytes(raw, "content").Array() {
		if callType, id := completedClaudeHostedTool(block); callType != "" {
			info.RecordToolCall(callType, "", id)
		}
		if stopReason == "tool_use" && block.Get("type").String() == "tool_use" && block.Get("input").IsObject() {
			info.RecordToolCall("tool_use", block.Get("name").String(), block.Get("id").String())
		}
	}
}

// Client tools are executable only after both a complete content block and the
// final tool_use stop reason. Per-attempt response state discards partial calls.
func observeClaudeStreamToolUsage(info *relaycommon.RelayInfo, responseInfo *ClaudeResponseInfo, raw []byte) {
	frame := gjson.ParseBytes(raw)
	index := int(frame.Get("index").Int())
	switch frame.Get("type").String() {
	case "content_block_start":
		block := frame.Get("content_block")
		callType, id := completedClaudeHostedTool(block)
		var pending *claudeBilledToolCall
		if callType != "" {
			pending = &claudeBilledToolCall{callType: callType, id: id}
		} else if block.Get("type").String() == "tool_use" {
			pending = &claudeBilledToolCall{callType: "tool_use", name: block.Get("name").String(), id: block.Get("id").String(), inputValid: block.Get("input").IsObject()}
		}
		if pending != nil {
			if responseInfo.billableToolCalls == nil {
				responseInfo.billableToolCalls = make(map[int]*claudeBilledToolCall)
			}
			responseInfo.billableToolCalls[index] = pending
		}
	case "content_block_delta":
		if pending := responseInfo.billableToolCalls[index]; pending != nil && pending.callType == "tool_use" && frame.Get("delta.type").String() == "input_json_delta" {
			pending.input.WriteString(frame.Get("delta.partial_json").String())
		}
	case "content_block_stop":
		pending := responseInfo.billableToolCalls[index]
		if pending == nil {
			return
		}
		if pending.callType != "tool_use" {
			info.RecordToolCall(pending.callType, "", pending.id)
			delete(responseInfo.billableToolCalls, index)
			return
		}
		if pending.input.Len() > 0 {
			var input map[string]any
			pending.inputValid = common.UnmarshalJsonStr(pending.input.String(), &input) == nil && input != nil
		}
		if pending.id == "" || !pending.inputValid {
			delete(responseInfo.billableToolCalls, index)
			return
		}
		pending.completed = true
	case "message_delta":
		stopReason := frame.Get("delta.stop_reason").String()
		if stopReason == "" {
			return
		}
		for index, pending := range responseInfo.billableToolCalls {
			if pending.callType == "tool_use" && pending.completed && stopReason == "tool_use" {
				info.RecordToolCall("tool_use", pending.name, pending.id)
			}
			delete(responseInfo.billableToolCalls, index)
		}
	case "message_stop":
		responseInfo.billableToolCalls = nil
	}
}

// The final cumulative usage replaces earlier reports, including explicit zero.
// Inspect the raw fields so an omitted counter does not become a reported zero.
func recordClaudeServerToolUsage(info *relaycommon.RelayInfo, raw []byte) {
	if info == nil {
		return
	}
	usage := gjson.GetBytes(raw, "usage.server_tool_use")
	if !usage.IsObject() {
		usage = gjson.GetBytes(raw, "message.usage.server_tool_use")
	}
	if !usage.IsObject() {
		return
	}
	searchKey := info.WebSearchBillingKey
	if searchKey == "" {
		searchKey = dto.BuildInToolWebSearch
	}
	fetchKey := info.WebFetchBillingKey
	if fetchKey == "" {
		fetchKey = "web_fetch"
	}
	for field, name := range map[string]string{
		"web_search_requests":     searchKey,
		"web_fetch_requests":      fetchKey,
		"code_execution_requests": "code_execution",
		"tool_search_requests":    "tool_search",
	} {
		if count, ok := relaycommon.ParseBillableToolCount(usage.Get(field)); ok {
			info.SetBillableToolCount(name, count)
		}
	}
}
