package openai

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOaiResponsesToChatHandlerPreservesCustomAndNativeToolOutput(t *testing.T) {
	body := `{"model":"gpt-test","status":"completed","output":[{"type":"web_search_call","id":"ws_1","status":"completed"},{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"raw patch"},{"type":"function_call","id":"fc_1","call_id":"call_lookup","name":"lookup","namespace":"search","arguments":"{\"q\":\"x\"}"}],"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}`
	c, recorder, response, info := newResponsesChatTestContext(t, body, false)
	response.Header.Set("Content-Type", "application/json")
	usage, relayErr := OaiResponsesToChatHandler(c, info, response)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	assert.Equal(t, 5, usage.TotalTokens)
	var wire struct {
		Choices []struct {
			Message struct {
				ToolCalls []map[string]any `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &wire))
	require.Len(t, wire.Choices, 1)
	assert.Equal(t, "tool_calls", wire.Choices[0].FinishReason)
	encoded, err := common.Marshal(wire.Choices[0].Message.ToolCalls)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"id":"call_patch","type":"custom","namespace":"editor","custom":{"name":"apply_patch","input":"raw patch"}},{"id":"call_lookup","type":"function","namespace":"search","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]`, string(encoded))
}

func TestOaiResponsesToChatStreamHandlersPreserveCustomInput(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"model":"gpt-test","created_at":1710000000}}`,
		`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"web_search_call","id":"ws_1","status":"in_progress"}}`,
		`data: {"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_1","delta":"raw "}`,
		`data: {"type":"response.custom_tool_call_input.done","output_index":1,"item_id":"ct_1","input":"raw patch"}`,
		`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"raw patch"}}`,
		`data: {"type":"response.completed","response":{"model":"gpt-test","status":"completed","usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`,
		`data: [DONE]`,
		``,
	}, "\n")
	for _, stream := range []bool{true, false} {
		t.Run(map[bool]string{true: "SSE", false: "buffered"}[stream], func(t *testing.T) {
			c, recorder, response, info := newResponsesChatTestContext(t, body, stream)
			handler := OaiResponsesToChatBufferedStreamHandler
			if stream {
				handler = OaiResponsesToChatStreamHandler
			}
			usage, relayErr := handler(c, info, response)
			require.Nil(t, relayErr)
			require.NotNil(t, usage)
			assert.Equal(t, 2, usage.PromptTokens)
			assert.Equal(t, 3, usage.CompletionTokens)
			assert.Equal(t, 5, usage.TotalTokens)
			got := recorder.Body.String()
			assert.Contains(t, got, `"type":"custom"`)
			assert.Contains(t, got, `"namespace":"editor"`)
			assert.Contains(t, got, `"name":"apply_patch"`)
			assert.Contains(t, got, `"finish_reason":"tool_calls"`)
			assert.NotContains(t, got, `"function":`)
			assert.NotContains(t, got, `"arguments":`)
			if stream {
				assert.Contains(t, got, `data: [DONE]`)
				assert.Contains(t, got, `"input":"raw patch"`)
			} else {
				assert.Contains(t, got, `"custom":{"name":"apply_patch","input":"raw patch"}`)
			}
		})
	}
}
