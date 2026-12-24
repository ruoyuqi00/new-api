package common

import (
	"math"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/tidwall/gjson"
)

// MaxBillableToolCallCount bounds the multiplier supplied by an upstream.
const MaxBillableToolCallCount = 10_000

func (info *RelayInfo) RecordResponsesBuiltInToolCall(callType, callID string) bool {
	return info.RecordToolCall(callType, "", callID)
}

func (info *RelayInfo) RecordResponsesToolOutput(output *dto.ResponsesOutput) bool {
	if output == nil {
		return false
	}
	if output.Type == dto.BuildInCallCodeInterpreterCall {
		if output.ContainerID == "" || info == nil || info.ChannelMeta == nil ||
			!info.ChannelOtherSettings.SupportsResponsesHostedTool(info.OriginModelName, dto.BuildInToolCodeInterpreter) {
			return false
		}
		return info.RecordToolCall(output.Type, "", output.ContainerID)
	}
	switch output.Status {
	case "in_progress", "searching", "incomplete", "failed", "cancelled", "canceled":
		return false
	}
	callID := output.ID
	if callID == "" {
		callID = output.CallId
	}
	return info.RecordToolCall(output.Type, output.Name, callID)
}

// ObserveResponsesStreamToolUsage is shared by native and converted streams.
// A terminal usage report supersedes output-item observations for the request.
func (info *RelayInfo) ObserveResponsesStreamToolUsage(event *dto.ResponsesStreamResponse, raw []byte) {
	if info == nil || event == nil {
		return
	}
	if event.Type == dto.ResponsesOutputTypeItemDone {
		info.RecordResponsesToolOutput(event.Item)
	}
	switch event.Type {
	case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error":
		if event.Response != nil {
			for _, output := range event.Response.Output {
				info.RecordResponsesToolOutput(&output)
			}
		}
		info.ApplyVendorToolUsage(raw)
	}
}

// RecordToolCall records actual upstream tool outputs, not client declarations.
// Hosted-tool price keys are reserved: a user function cannot impersonate them.
func (info *RelayInfo) RecordToolCall(callType, functionName, callID string) bool {
	if info == nil {
		return false
	}
	name := ""
	switch callType {
	case dto.BuildInCallWebSearchCall:
		name = info.WebSearchBillingKey
		if name == "" {
			name = dto.BuildInToolWebSearch
			if info.ResponsesUsageInfo != nil && info.BuiltInTools[name] == nil && info.BuiltInTools[dto.BuildInToolWebSearchPreview] != nil {
				name = dto.BuildInToolWebSearchPreview
			}
		}
	case dto.BuildInCallFileSearchCall:
		name = dto.BuildInToolFileSearch
	case "tool_search_call":
		name = "tool_search"
	case "web_fetch_call":
		name = info.WebFetchBillingKey
		if name == "" {
			name = "web_fetch"
		}
	case "code_execution_call":
		name = "code_execution"
	case dto.BuildInCallCodeInterpreterCall:
		name = dto.BuildInToolCodeInterpreter
	case "function_call", "custom_tool_call", "tool_use":
		if functionName == "" || operation_setting.IsBuiltInToolPriceKey(functionName) {
			return false
		}
		if operation_setting.GetToolPriceForModel(functionName, info.OriginModelName) <= 0 {
			return false
		}
		name = functionName
	default:
		return false
	}
	tool := info.billableTool(name)
	if tool.UsageReported || tool.CallCount >= MaxBillableToolCallCount {
		return false
	}
	if callID != "" {
		if tool.ExecutedCallIDs == nil {
			tool.ExecutedCallIDs = make(map[string]struct{})
		}
		if _, exists := tool.ExecutedCallIDs[callID]; exists {
			return false
		}
		tool.ExecutedCallIDs[callID] = struct{}{}
	}
	tool.CallCount++
	return true
}

// SetBillableToolCount replaces observed items with cumulative upstream usage.
// Explicit zero is authoritative; negative counts do not erase valid usage.
func (info *RelayInfo) SetBillableToolCount(name string, count int) {
	if info == nil || name == "" || count < 0 {
		return
	}
	if count > MaxBillableToolCallCount {
		count = MaxBillableToolCallCount
	}
	tool := info.billableTool(name)
	tool.CallCount = count
	tool.UsageReported = true
}

func (info *RelayInfo) ApplyVendorToolUsage(raw []byte) {
	if info == nil || info.VendorToolUsage == nil || len(raw) == 0 {
		return
	}
	for name, count := range info.VendorToolUsage(raw) {
		info.SetBillableToolCount(name, count)
	}
}

func (info *RelayInfo) billableTool(name string) *BuildInToolInfo {
	if info.ResponsesUsageInfo == nil {
		info.ResponsesUsageInfo = &ResponsesUsageInfo{}
	}
	if info.BuiltInTools == nil {
		info.BuiltInTools = make(map[string]*BuildInToolInfo)
	}
	if tool := info.BuiltInTools[name]; tool != nil {
		return tool
	}
	tool := &BuildInToolInfo{ToolName: name}
	info.BuiltInTools[name] = tool
	return tool
}

// ParseBillableToolCount accepts only nonnegative integral JSON numbers.
// Invalid or absent values must not suppress otherwise observed tool calls.
func ParseBillableToolCount(value gjson.Result) (int, bool) {
	if value.Type != gjson.Number || value.Num < 0 || math.IsNaN(value.Num) || math.IsInf(value.Num, 0) || math.Trunc(value.Num) != value.Num {
		return 0, false
	}
	if value.Num >= MaxBillableToolCallCount {
		return MaxBillableToolCallCount, true
	}
	return int(value.Num), true
}
