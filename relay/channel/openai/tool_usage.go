package openai

import (
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/tidwall/gjson"
)

// Azure bills hosted search by Bing transactions rather than output item count.
func azureResponsesToolUsage(raw []byte) map[string]int {
	value := gjson.GetBytes(raw, "tool_usage.web_search.num_requests")
	if !value.Exists() {
		value = gjson.GetBytes(raw, "response.tool_usage.web_search.num_requests")
	}
	count, ok := relaycommon.ParseBillableToolCount(value)
	if !ok {
		return nil
	}
	return map[string]int{
		"bing_web_search":               count,
		dto.BuildInToolWebSearch:        0,
		dto.BuildInToolWebSearchPreview: 0,
	}
}
