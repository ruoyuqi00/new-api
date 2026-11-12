package xai

import (
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/tidwall/gjson"
)

// xAI bills searches, fetched posts, and fetched profiles separately.
// num_sources_used is informational and must not become an additional charge.
func xaiResponsesToolUsage(raw []byte) map[string]int {
	details := gjson.GetBytes(raw, "usage.server_side_tool_usage_details")
	if !details.IsObject() {
		details = gjson.GetBytes(raw, "response.usage.server_side_tool_usage_details")
	}
	if !details.IsObject() {
		return nil
	}
	counts := make(map[string]int)
	if count, ok := relaycommon.ParseBillableToolCount(details.Get("web_search_calls")); ok {
		counts[dto.BuildInToolWebSearch] = count
		counts[dto.BuildInToolWebSearchPreview] = 0
	}
	for field, name := range map[string]string{"x_posts_fetched": "x_search_posts", "x_users_fetched": "x_search_profiles"} {
		if count, ok := relaycommon.ParseBillableToolCount(details.Get(field)); ok {
			counts[name] = count
		}
	}
	return counts
}
