package openai

import (
	"fmt"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/tidwall/gjson"
)

type chatBilledToolCall struct {
	id       string
	name     string
	typeName string
}

// Chat tool names may span multiple deltas. Billing uses the reconstructed name
// only when that choice finishes, never a priced prefix seen mid-stream.
type chatToolUsageAccumulator struct {
	calls map[[2]int]*chatBilledToolCall
}

func (a *chatToolUsageAccumulator) Observe(raw []byte, info *relaycommon.RelayInfo) {
	for _, choice := range gjson.GetBytes(raw, "choices").Array() {
		choiceIndex := int(choice.Get("index").Int())
		message := choice.Get("message")
		complete := message.IsObject()
		if !complete {
			message = choice.Get("delta")
		}
		for position, call := range message.Get("tool_calls").Array() {
			callIndex := position
			if !complete && call.Get("index").Exists() {
				callIndex = int(call.Get("index").Int())
			}
			a.observeCall([2]int{choiceIndex, callIndex}, call, complete)
		}
		if legacy := message.Get("function_call"); legacy.IsObject() {
			call := a.toolCall([2]int{choiceIndex, -1})
			call.typeName = "function"
			if complete {
				call.name = legacy.Get("name").String()
			} else {
				call.name += legacy.Get("name").String()
			}
		}
		if finish := choice.Get("finish_reason").String(); finish != "" {
			// Truncated and filtered calls are not executable tool requests.
			a.commitChoice(info, choiceIndex, finish != "length" && finish != "content_filter")
		}
	}
}

func (a *chatToolUsageAccumulator) observeCall(key [2]int, delta gjson.Result, complete bool) {
	call := a.toolCall(key)
	id := delta.Get("id").String()
	typeName := delta.Get("type").String()
	if typeName != "" {
		call.typeName = typeName
	}
	if call.typeName == "" {
		call.typeName = "function"
	}
	name := delta.Get("function.name").String()
	if call.typeName == "custom" {
		name = delta.Get("custom.name").String()
	}
	if complete || (id != "" && call.id != "" && id != call.id) {
		call.name = name
	} else if id == "" || id != call.id || name != call.name {
		call.name += name
	}
	if id != "" {
		call.id = id
	}
}

func (a *chatToolUsageAccumulator) toolCall(key [2]int) *chatBilledToolCall {
	if a.calls == nil {
		a.calls = make(map[[2]int]*chatBilledToolCall)
	}
	if call := a.calls[key]; call != nil {
		return call
	}
	call := &chatBilledToolCall{}
	a.calls[key] = call
	return call
}

func (a *chatToolUsageAccumulator) commitChoice(info *relaycommon.RelayInfo, choiceIndex int, bill bool) {
	for key, call := range a.calls {
		if key[0] != choiceIndex {
			continue
		}
		if bill {
			id := call.id
			if id == "" {
				id = fmt.Sprintf("chat:%d:%d", key[0], key[1])
			}
			switch call.typeName {
			case "function":
				info.RecordToolCall("function_call", call.name, id)
			case "custom":
				info.RecordToolCall("custom_tool_call", call.name, id)
			}
		}
		delete(a.calls, key)
	}
}

func (a *chatToolUsageAccumulator) Commit(info *relaycommon.RelayInfo) {
	for key := range a.calls {
		a.commitChoice(info, key[0], true)
	}
}
