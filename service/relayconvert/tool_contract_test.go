package relayconvert

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatCustomToolsKeepDeclarationHistoryAndOutput(t *testing.T) {
	for _, content := range []string{`null`, `"before tool"`, `[{"type":"text","text":"before tool"}]`} {
		t.Run(content, func(t *testing.T) {
			var request dto.GeneralOpenAIRequest
			require.NoError(t, common.UnmarshalJsonStr(fmt.Sprintf(`{"model":"gpt-test","tools":[{"type":"custom","custom":{"name":"apply_patch","description":"Edit files","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}}},{"type":"function","function":{"name":"read","parameters":{"type":"object"},"strict":false}}],"tool_choice":{"type":"custom","custom":{"name":"apply_patch"}},"messages":[{"role":"assistant","content":%s,"tool_calls":[{"id":"patch_1","type":"custom","custom":{"name":"apply_patch","input":"*** Begin Patch\n*** End Patch"}},{"id":"read_1","type":"function","function":{"name":"read","arguments":"{}"}}]},{"role":"tool","tool_call_id":"patch_1","content":"patched"},{"role":"tool","tool_call_id":"read_1","content":"read"}]}`, content), &request))
			converted, err := ChatCompletionsRequestToResponsesRequest(&request)
			require.NoError(t, err)
			data, err := common.Marshal(converted)
			require.NoError(t, err)
			assert.Equal(t, "apply_patch", gjson.GetBytes(data, "tools.0.name").String())
			assert.Equal(t, "grammar", gjson.GetBytes(data, "tools.0.format.type").String())
			assert.False(t, gjson.GetBytes(data, "tools.0.custom").Exists())
			assert.False(t, gjson.GetBytes(data, "tools.0.function").Exists())
			assert.Equal(t, "apply_patch", gjson.GetBytes(data, "tool_choice.name").String())
			assert.False(t, gjson.GetBytes(data, "tools.1.strict").Bool())
			items := gjson.GetBytes(data, "input").Array()
			require.Len(t, items, 5)
			assert.Equal(t, "custom_tool_call", items[1].Get("type").String())
			assert.Equal(t, "patch_1", items[1].Get("call_id").String())
			assert.Equal(t, "*** Begin Patch\n*** End Patch", items[1].Get("input").String())
			assert.Equal(t, "function_call", items[2].Get("type").String())
			assert.Equal(t, "custom_tool_call_output", items[3].Get("type").String())
			assert.Equal(t, "patched", items[3].Get("output").String())
			assert.Equal(t, "function_call_output", items[4].Get("type").String())
		})
	}
}

func TestResponsesToolExtensionsRoundTripWithoutNestingOrLoss(t *testing.T) {
	const tools = `[{"type":"tool_search","execution":"client","limit":0},{"type":"namespace","name":"files","description":"Files","tools":[{"type":"function","name":"read","parameters":{"type":"object"},"defer_loading":true}]},{"type":"mcp","server_label":"docs","server_url":"https://example.invalid/mcp","require_approval":"always","defer_loading":false},{"type":"function","name":"lookup","parameters":{"type":"object"},"strict":false,"defer_loading":false},{"type":"custom","name":"patch","format":{"type":"text"}}]`
	var request dto.OpenAIResponsesRequest
	const input = `[{"type":"function_call","name":"read","namespace":"files","call_id":"call_read","arguments":"{}"},{"type":"function_call_output","call_id":"call_read","output":"read"},{"type":"custom_tool_call","name":"patch","call_id":"call_patch","input":"patch"},{"type":"custom_tool_call_output","call_id":"call_patch","output":"done"}]`
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-test","tools":`+tools+`,"input":`+input+`,"tool_choice":{"type":"function","name":"read","namespace":"files"}}`, &request))
	chat, err := ResponsesRequestToChatCompletionsRequest(&request)
	require.NoError(t, err)
	encoded, err := common.Marshal(chat)
	require.NoError(t, err)
	assert.Equal(t, "patch", gjson.GetBytes(encoded, "tools.4.custom.name").String())
	assert.False(t, gjson.GetBytes(encoded, "tools.4.function").Exists())
	converted, err := ChatCompletionsRequestToResponsesRequest(chat)
	require.NoError(t, err)
	assert.JSONEq(t, tools, string(converted.Tools))
	assert.Equal(t, "files", gjson.GetBytes(converted.ToolChoice, "namespace").String())
	var items []map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(converted.Input, &items))
	var calls []json.RawMessage
	for _, item := range items {
		if len(item["type"]) > 0 {
			raw, err := common.Marshal(item)
			require.NoError(t, err)
			calls = append(calls, raw)
		}
	}
	actual, err := common.Marshal(calls)
	require.NoError(t, err)
	assert.JSONEq(t, input, string(actual))
}

func TestMalformedChatCustomToolIsRejectedBeforeLosingTheCall(t *testing.T) {
	for _, fixture := range []string{
		`{"tools":[{"type":"custom","custom":{"format":{"type":"text"}}}]}`,
		`{"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"custom","custom":{"name":"patch","input":{}}}]}]}`,
	} {
		var request dto.GeneralOpenAIRequest
		require.NoError(t, common.UnmarshalJsonStr(fixture, &request))
		request.Model = "gpt-test"
		_, err := ChatCompletionsRequestToResponsesRequest(&request)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "custom")
	}
}

func TestToolExtensionsKeepFalseNullAndCustomMetadata(t *testing.T) {
	var request dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-test","tools":[{"type":"tool_search","custom":null,"limit":0},{"type":"custom","defer_loading":false,"namespace":"files","custom":{"name":"patch","format":{"type":"text"}}}],"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"custom","namespace":"files","custom":{"name":"patch","input":"","vendor_flag":false}}]}]}`, &request))
	converted, err := ChatCompletionsRequestToResponsesRequest(&request)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"type":"tool_search","limit":0},{"type":"custom","name":"patch","format":{"type":"text"},"defer_loading":false,"namespace":"files"}]`, string(converted.Tools))
	assert.False(t, gjson.GetBytes(converted.Input, "1.vendor_flag").Bool())
	assert.True(t, gjson.GetBytes(converted.Input, "1.vendor_flag").Exists())
	assert.Equal(t, "files", gjson.GetBytes(converted.Input, "1.namespace").String())
	assert.Equal(t, "", gjson.GetBytes(converted.Input, "1.input").String())
	chat, err := ResponsesRequestToChatCompletionsRequest(converted)
	require.NoError(t, err)
	roundtrip, err := ChatCompletionsRequestToResponsesRequest(chat)
	require.NoError(t, err)
	assert.JSONEq(t, string(converted.Input), string(roundtrip.Input))
}

func TestStandaloneCustomOutputNeedsNativeResponses(t *testing.T) {
	_, err := ResponsesRequestToChatCompletionsRequest(&dto.OpenAIResponsesRequest{Model: "gpt-test", Input: json.RawMessage(`[{"type":"custom_tool_call_output","call_id":"past_call","output":"done"}]`)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "/v1/responses")
}

func TestResponsesToolMetadataKeepsLargeIntegerExactly(t *testing.T) {
	chat, err := ResponsesRequestToChatCompletionsRequest(&dto.OpenAIResponsesRequest{Model: "gpt-test", Input: json.RawMessage(`[{"type":"custom_tool_call","call_id":"call_1","name":"patch","input":"text","vendor_counter":9007199254740993}]`)})
	require.NoError(t, err)
	converted, err := ChatCompletionsRequestToResponsesRequest(chat)
	require.NoError(t, err)
	assert.Equal(t, "9007199254740993", gjson.GetBytes(converted.Input, "1.vendor_counter").Raw)
}
