package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Losing usage at the adapter/probe/persistence boundaries, treating absent
// detail fields as measured zero, or exposing diagnostics publicly breaks this.
func TestQualityMonitorUsagePersistsWithSourceAndRemainsAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		name, model, body, source string
		channelType               int
		input, output, total      int
		reasoning, cached         any
		estimated                 bool
		missingOutput             bool
	}{
		{name: "responses stream", model: "gpt-6-astra", channelType: constant.ChannelTypeOpenAI, input: 10, output: 20, total: 30, reasoning: float64(12), cached: float64(3), source: "upstream", body: "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_usage\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"observed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"<svg></svg>\"}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":20,\"total_tokens\":30,\"input_tokens_details\":{\"cached_tokens\":3},\"output_tokens_details\":{\"reasoning_tokens\":12}}}}\n\n"},
		{name: "responses missing details", model: "gpt-6-astra", channelType: constant.ChannelTypeOpenAI, input: 10, output: 20, total: 30, source: "upstream", body: `{"id":"resp_usage","object":"response","status":"completed","model":"observed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg></svg>"}]}],"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}`},
		{name: "responses no upstream usage", model: "gpt-6-astra", channelType: constant.ChannelTypeOpenAI, source: "estimated", estimated: true, body: `{"id":"resp_usage","object":"response","status":"completed","model":"observed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<svg></svg>"}]}]}`},
		{name: "claude zero cache is measured", model: "claude-opus-5-5", channelType: constant.ChannelTypeAnthropic, input: 10, output: 20, total: 30, cached: float64(0), reasoning: float64(7), source: "anthropic", body: `{"id":"msg_usage","type":"message","role":"assistant","model":"observed","content":[{"type":"text","text":"<svg></svg>"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":0,"output_tokens_details":{"thinking_tokens":7}}}`},
		{name: "claude missing details", model: "claude-opus-5-5", channelType: constant.ChannelTypeAnthropic, input: 10, output: 20, total: 30, source: "anthropic", body: `{"id":"msg_usage","type":"message","role":"assistant","model":"observed","content":[{"type":"text","text":"<svg></svg>"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":20}}`},
		{name: "claude stream missing details", model: "claude-opus-5-5", channelType: constant.ChannelTypeAnthropic, input: 10, output: 20, total: 30, source: "anthropic", body: `data: {"type":"message_start","message":{"id":"msg_usage","type":"message","role":"assistant","model":"observed","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"<svg></svg>"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":20}}

data: {"type":"message_stop"}

`},
		{name: "claude stream missing final output", model: "claude-opus-5-5", channelType: constant.ChannelTypeAnthropic, input: 10, missingOutput: true, source: "anthropic", body: `data: {"type":"message_start","message":{"id":"msg_usage","type":"message","role":"assistant","model":"observed","content":[],"usage":{"input_tokens":10,"output_tokens":1,"total_tokens":11,"output_tokens_details":{"thinking_tokens":1}}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"<svg></svg>"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

data: {"type":"message_stop"}

`},
		{name: "claude stream explicit final total without output", model: "claude-opus-5-5", channelType: constant.ChannelTypeAnthropic, input: 10, total: 33, missingOutput: true, source: "anthropic", body: `data: {"type":"message_start","message":{"id":"msg_usage","type":"message","role":"assistant","model":"observed","content":[],"usage":{"input_tokens":10,"output_tokens":1,"total_tokens":11}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"<svg></svg>"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"total_tokens":33}}

data: {"type":"message_stop"}

`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := qualityMonitorControllerFixture(t)
			service.InitHttpClient()
			withTieredBillingConfig(t, map[string]string{tc.model: "tiered_expr"}, map[string]string{tc.model: "p * 2 + c * 8"})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.name == "responses stream" || tc.name == "claude stream missing details" || tc.missingOutput {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				fmt.Fprint(w, tc.body)
			}))
			defer upstream.Close()
			channel := model.Channel{Name: "usage", Type: tc.channelType, Status: common.ChannelStatusEnabled, Key: "local-only", BaseURL: common.GetPointer(upstream.URL), Models: tc.model, Group: "alpha"}
			require.NoError(t, db.Create(&channel).Error)
			require.NoError(t, db.Create(&model.Ability{Group: "alpha", Model: tc.model, ChannelId: channel.Id, Enabled: true, Weight: 100}).Error)
			plan := model.QualityMonitorPlan{Name: "Usage", Published: true, Groups: []string{"alpha"}, Models: []string{tc.model}, IntervalMinutes: 1, ReasoningEffort: "high", MaxOutputTokens: 64800, TimeoutSeconds: 30, Questions: []model.QualityMonitorQuestion{{ID: "q1", Prompt: "Draw svg", MatchType: "manual"}}}
			require.NoError(t, db.Create(&plan).Error)
			task, err := service.StartQualityMonitorRun(plan.ID)
			require.NoError(t, err)
			claimed, acquired, err := model.ClaimSystemTask(task.ID, model.SystemTaskTypeQualityMonitor, "usage-runner", common.GetTimestamp()+60)
			require.NoError(t, err)
			require.True(t, acquired)
			require.NoError(t, service.RunQualityMonitorTask(context.Background(), claimed, "usage-runner", probeQualityMonitorChannel))
			ctx, recorder := qualityMonitorContext("GET", "/results", "", 801, common.RoleAdminUser)
			GetQualityMonitorResults(ctx)
			var response struct {
				Data struct{ Items []map[string]any }
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.Len(t, response.Data.Items, 1)
			item := response.Data.Items[0]
			assert.Equal(t, "ungraded", item["status"], item)
			if tc.estimated {
				assert.Nil(t, item["input_tokens"])
				assert.Nil(t, item["output_tokens"], "adapter estimates must not become actual upstream output usage")
				assert.Nil(t, item["total_tokens"])
			} else {
				assert.EqualValues(t, tc.input, item["input_tokens"])
				if tc.missingOutput {
					assert.Nil(t, item["output_tokens"], "message_start output usage is provisional")
				} else {
					assert.EqualValues(t, tc.output, item["output_tokens"])
				}
				if tc.missingOutput && tc.total == 0 {
					assert.Nil(t, item["total_tokens"], "no final output or explicit total was reported")
				} else {
					assert.EqualValues(t, tc.total, item["total_tokens"])
				}
			}
			assert.Equal(t, tc.reasoning, item["reasoning_tokens"])
			assert.Equal(t, tc.cached, item["cached_tokens"])
			assert.Equal(t, tc.source, item["usage_source"])
			ctx, recorder = qualityMonitorContext("GET", "/results", "", 802, common.RoleCommonUser)
			GetQualityMonitorResults(ctx)
			response.Data.Items = nil
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.Len(t, response.Data.Items, 1)
			for _, key := range []string{"channel_id", "input_tokens", "output_tokens", "total_tokens", "reasoning_tokens", "cached_tokens", "usage_source", "prompt_routing_matched", "prompt_routing_applied", "prompt_routing_reason", "prompt_routing_rule_id", "prompt_routing_rule_name", "prompt_routing_rule_pattern", "prompt_routing_rule_match_type", "prompt_routing_target_channel_id", "prompt_routing_limit_bypassed"} {
				assert.NotContains(t, response.Data.Items[0], key)
			}
		})
	}
}

func TestQualityMonitorHistoricalUsageRemainsUnknown(t *testing.T) {
	db := qualityMonitorControllerFixture(t)
	require.NoError(t, db.Create(&model.QualityMonitorResult{EstimatedQuota: 193620}).Error)
	ctx, recorder := qualityMonitorContext("GET", "/results", "", 801, common.RoleAdminUser)
	GetQualityMonitorResults(ctx)
	var response struct {
		Data struct{ Items []map[string]any }
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Data.Items, 1)
	for _, key := range []string{"input_tokens", "output_tokens", "total_tokens", "reasoning_tokens", "cached_tokens", "usage_source", "prompt_routing_matched", "prompt_routing_applied", "prompt_routing_reason"} {
		assert.Contains(t, response.Data.Items[0], key)
		assert.Nil(t, response.Data.Items[0][key], "historical quota cannot reconstruct actual usage or routing")
	}
}

func TestQualityMonitorUsageDistinguishesEstimatesFromUnavailableUsage(t *testing.T) {
	estimated := normalizeQualityMonitorUsage(gjson.Parse(`{"input_tokens":0,"output_tokens":0,"output_tokens_details":{"reasoning_tokens":0}}`), &dto.Usage{PromptTokens: 11, CompletionTokens: 2, TotalTokens: 13, UsageSource: "estimated"}, false)
	assert.Nil(t, estimated.InputTokens)
	assert.Nil(t, estimated.OutputTokens, "local estimates must never populate authoritative output usage")
	assert.Nil(t, estimated.TotalTokens)
	assert.Equal(t, common.GetPointer("estimated"), estimated.UsageSource)
	assert.Nil(t, estimated.ReasoningTokens)
	assert.Nil(t, estimated.CachedTokens)
	for _, usage := range []*dto.Usage{nil, {}} {
		unavailable := normalizeQualityMonitorUsage(gjson.Result{}, usage, true)
		assert.Equal(t, model.QualityMonitorUsage{UsageSource: common.GetPointer("unavailable")}, unavailable)
	}
}
