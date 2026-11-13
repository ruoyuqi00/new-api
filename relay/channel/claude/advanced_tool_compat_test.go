package claude

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeToChatRejectsUnsupportedToolSemantics(t *testing.T) {
	for _, test := range []struct {
		name, fields, feature string
	}{
		{"tool_search", `"tools":[{"type":"tool_search_tool_regex_20251119","name":"tool_search_tool_regex"}]`, "tool_search"},
		{"deferred_function", `"tools":[{"name":"lookup","input_schema":{"type":"object"},"defer_loading":true}]`, "defer_loading"},
		{"programmatic_callers", `"tools":[{"name":"lookup","input_schema":{"type":"object"},"allowed_callers":["code_execution_20250825"]}]`, "allowed_callers"},
		{"mcp_servers", `"mcp_servers":[{"type":"url","name":"docs","url":"https://example.invalid/mcp"}]`, "mcp_servers"},
		{"mcp_toolset", `"tools":[{"type":"mcp_toolset","mcp_server_name":"docs"}]`, "mcp_toolset"},
		{"web_search", `"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":2}]`, "web_search"},
		{"server_history", `"messages":[{"role":"assistant","content":[{"type":"server_tool_use","id":"srv_1","name":"web_search","input":{"query":"test"}}]}]`, "server_tool_use"},
		{"nested_reference", `"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"search_1","content":[{"type":"tool_reference","tool_name":"lookup"}]}]}]`, "tool_reference"},
		{"unknown_history", `"messages":[{"role":"assistant","content":[{"type":"future_tool_result","content":"opaque"}]}]`, "future_tool_result"},
		{"execution_history", `"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{},"caller":{"type":"code_execution_20250825","tool_id":"srv_1"}}]}]`, "caller"},
		{"unsupported_choice", `"tool_choice":{"type":"future_tool_choice"}`, "tool_choice"},
		{"signed_tool_result", `"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":[{"type":"redacted_thinking","data":"signed-state"}]}]}]`, "redacted_thinking"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var request dto.ClaudeRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","max_tokens":128,`+test.fields+`}`, &request))
			converted, err := service.ClaudeToOpenAIRequest(request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.Error(t, err)
			assert.Nil(t, converted)
			assert.Contains(t, err.Error(), test.feature)
			assert.Contains(t, err.Error(), "/v1/messages")
		})
	}
}

func TestToolCompatibilityKeepsExistingNonToolMediaBehavior(t *testing.T) {
	var claude dto.ClaudeRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"reason","signature":"signed-state"},{"type":"redacted_thinking","data":"opaque-state"},{"type":"document","source":{"type":"text","data":"legacy-document"}}]}]}`, &claude))
	_, err := service.ClaudeToOpenAIRequest(claude, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
	require.NoError(t, err)
	var chat dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","messages":[{"role":"assistant","content":[{"type":"refusal","refusal":"legacy refusal"}]}]}`, &chat))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	_, err = RequestOpenAI2ClaudeMessage(c, chat)
	require.NoError(t, err)
}

func TestClaudeToChatPreservesOrdinaryToolSelection(t *testing.T) {
	for _, test := range []struct {
		choice, want, parallel string
	}{
		{`{"type":"auto"}`, `"auto"`, ""},
		{`{"type":"any","disable_parallel_tool_use":true}`, `"required"`, "false"},
		{`{"type":"none"}`, `"none"`, ""},
		{`{"type":"tool","name":"lookup","disable_parallel_tool_use":false}`, `{"type":"function","function":{"name":"lookup"}}`, "true"},
	} {
		t.Run(test.choice, func(t *testing.T) {
			var request dto.ClaudeRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","tool_choice":`+test.choice+`}`, &request))
			chat, err := service.ClaudeToOpenAIRequest(request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.NoError(t, err)
			encoded, err := common.Marshal(chat)
			require.NoError(t, err)
			assert.JSONEq(t, test.want, gjson.GetBytes(encoded, "tool_choice").Raw)
			assert.Equal(t, test.parallel, gjson.GetBytes(encoded, "parallel_tool_calls").Raw)
		})
	}
}

func TestChatToClaudeRejectsUnsupportedToolSemantics(t *testing.T) {
	for _, test := range []struct {
		name, fields, feature string
	}{
		{"custom_declaration", `"tools":[{"type":"custom","custom":{"name":"shell","format":{"type":"text"}}}]`, "custom"},
		{"namespace_declaration", `"tools":[{"type":"namespace","namespace":{"name":"db","tools":[]}}]`, "namespace"},
		{"deferred_function", `"tools":[{"type":"function","function":{"name":"lookup","parameters":{}},"defer_loading":true}]`, "defer_loading"},
		{"function_namespace", `"tools":[{"type":"function","function":{"name":"lookup","parameters":{},"namespace":"db"}}]`, "namespace"},
		{"custom_history", `"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"custom","custom":{"name":"shell","input":"pwd"}}]}]`, "custom"},
		{"namespace_history", `"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"},"namespace":"db"}]}]`, "namespace"},
		{"custom_choice", `"tool_choice":{"type":"custom","custom":{"name":"shell"}}`, "tool_choice"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var request dto.GeneralOpenAIRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test",`+test.fields+`}`, &request))
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			converted, err := RequestOpenAI2ClaudeMessage(c, request)
			require.Error(t, err)
			assert.Nil(t, converted)
			assert.Contains(t, err.Error(), test.feature)
			assert.Contains(t, err.Error(), "/v1/responses")
		})
	}
}

func TestClaudeChatOrdinaryFunctionCacheAndToolResult(t *testing.T) {
	var request dto.ClaudeRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","max_tokens":128,"tools":[{"type":"custom","name":"lookup","input_schema":{},"strict":false,"defer_loading":false,"eager_input_streaming":false,"allowed_callers":["direct"],"cache_control":{"type":"ephemeral"}}],"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"found"}]}]}`, &request))
	chat, err := service.ClaudeToOpenAIRequest(request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
	require.NoError(t, err)
	encoded, err := common.Marshal(chat)
	require.NoError(t, err)
	assert.Equal(t, "function", gjson.GetBytes(encoded, "tools.0.type").String())
	assert.Equal(t, "{}", gjson.GetBytes(encoded, "tools.0.function.parameters").Raw)
	assert.Equal(t, "false", gjson.GetBytes(encoded, "tools.0.function.strict").Raw)
	assert.JSONEq(t, `{"type":"ephemeral"}`, gjson.GetBytes(encoded, "tools.0.cache_control").Raw)
	assert.Equal(t, "lookup", gjson.GetBytes(encoded, "messages.0.tool_calls.0.function.name").String())
	assert.Equal(t, "found", gjson.GetBytes(encoded, "messages.1.content").String())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	back, err := RequestOpenAI2ClaudeMessage(c, *chat)
	require.NoError(t, err)
	backEncoded, err := common.Marshal(back)
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"ephemeral"}`, gjson.GetBytes(backEncoded, "tools.0.cache_control").Raw)
	assert.Equal(t, "false", gjson.GetBytes(backEncoded, "tools.0.strict").Raw)
	assert.Equal(t, "found", gjson.GetBytes(backEncoded, "messages.2.content.0.content").String())
}

func TestChatToClaudeKeepsFunctionWithNoParametersAndDisabledFlags(t *testing.T) {
	var request dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","tools":[{"type":"function","defer_loading":false,"function":{"name":"ping","strict":false,"eager_input_streaming":false,"cache_control":{"type":"ephemeral"}}}]}`, &request))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	converted, err := RequestOpenAI2ClaudeMessage(c, request)
	require.NoError(t, err)
	encoded, err := common.Marshal(converted)
	require.NoError(t, err)
	assert.Equal(t, "ping", gjson.GetBytes(encoded, "tools.0.name").String())
	assert.JSONEq(t, `{"type":"object"}`, gjson.GetBytes(encoded, "tools.0.input_schema").Raw)
	assert.Equal(t, "false", gjson.GetBytes(encoded, "tools.0.strict").Raw)
	assert.JSONEq(t, `{"type":"ephemeral"}`, gjson.GetBytes(encoded, "tools.0.cache_control").Raw)
}

func TestNativeClaudeAdvancedToolsKeepDeclarationsHistoryAndBeta(t *testing.T) {
	const payload = `{"model":"claude-test","max_tokens":128,"mcp_servers":[{"type":"url","name":"docs","url":"https://example.invalid/mcp"}],"tools":[{"type":"tool_search_tool_regex_20251119","name":"tool_search_tool_regex"},{"name":"lookup","input_schema":{},"defer_loading":true,"allowed_callers":["direct","code_execution_20250825"]},{"type":"mcp_toolset","mcp_server_name":"docs"}],"messages":[{"role":"assistant","content":[{"type":"server_tool_use","id":"srv_1","name":"tool_search_tool_regex","input":{"pattern":"lookup"}},{"type":"tool_search_tool_result","tool_use_id":"srv_1","content":[{"type":"tool_reference","tool_name":"lookup"}]}]},{"role":"user","content":"Use lookup"}]}`
	var request dto.ClaudeRequest
	require.NoError(t, common.UnmarshalJsonStr(payload, &request))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	c.Request.Header.Set("anthropic-beta", "advanced-tool-use-2025-11-20,mcp-client-2025-11-20")
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2695}}
	adaptor := &Adaptor{}
	converted, err := adaptor.ConvertClaudeRequest(c, info, &request)
	require.NoError(t, err)
	encoded, err := common.Marshal(converted)
	require.NoError(t, err)
	for _, field := range []string{"tools", "mcp_servers", "messages"} {
		assert.JSONEq(t, gjson.Get(payload, field).Raw, gjson.GetBytes(encoded, field).Raw, field)
	}
	header := make(http.Header)
	require.NoError(t, adaptor.SetupRequestHeader(c, &header, info))
	assert.Equal(t, "advanced-tool-use-2025-11-20,mcp-client-2025-11-20", header.Get("anthropic-beta"))
}

func TestNativeClaudeAdvancedToolResponsesKeepRawContent(t *testing.T) {
	const content = `[{"type":"server_tool_use","id":"srv_1","name":"tool_search_tool_regex","input":{"pattern":"lookup"}},{"type":"tool_search_tool_result","tool_use_id":"srv_1","content":[{"type":"tool_reference","tool_name":"lookup"}]},{"type":"mcp_tool_use","id":"mcp_1","name":"lookup","server_name":"docs","input":{"query":"test"}}]`
	for _, channelID := range []int{2623, 2695} {
		t.Run(fmt.Sprint(channelID), func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
			responseInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
			body := `{"type":"message","id":"msg_1","model":"claude-test","role":"assistant","content":` + content + `,"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":20}}`
			require.Nil(t, HandleClaudeResponseData(c, info, responseInfo, &http.Response{StatusCode: http.StatusOK}, []byte(body)))
			assert.Equal(t, content, gjson.Get(writer.Body.String(), "content").Raw)
			inputTokens, outputTokens := 10, 20
			assert.Equal(t, inputTokens, responseInfo.Usage.PromptTokens)
			assert.Equal(t, outputTokens, responseInfo.Usage.CompletionTokens)

			for _, fixture := range []struct{ data, field string }{
				{`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srv_1","name":"tool_search_tool_regex","input":{}}}`, "content_block"},
				{`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"pattern\":\"lookup\"}"}}`, "delta"},
				{`{"type":"content_block_start","index":1,"content_block":{"type":"tool_search_tool_result","tool_use_id":"srv_1","content":[{"type":"tool_reference","tool_name":"lookup"}]}}`, "content_block"},
				{`{"type":"content_block_start","index":2,"content_block":{"type":"mcp_tool_use","id":"mcp_1","server_name":"docs","name":"lookup","input":{}}}`, "content_block"},
			} {
				writer.Body.Reset()
				info.IsStream = true
				require.Nil(t, HandleStreamResponseData(c, info, responseInfo, fixture.data))
				lines := strings.Split(writer.Body.String(), "\n")
				require.GreaterOrEqual(t, len(lines), 2)
				actual := strings.TrimPrefix(lines[1], "data: ")
				assert.Equal(t, gjson.Get(fixture.data, fixture.field).Raw, gjson.Get(actual, fixture.field).Raw)
			}
		})
	}
}
