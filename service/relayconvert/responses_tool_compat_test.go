package relayconvert

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesToChatPreservesCustomAndNamespacedCalls(t *testing.T) {
	var response dto.OpenAIResponsesResponse
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-test","output":[{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"*** Begin Patch\n+raw text\n*** End Patch"},{"type":"function_call","id":"fc_1","call_id":"call_lookup","name":"lookup","namespace":"search","arguments":"{\"q\":\"x\"}"},{"type":"custom_tool_call","id":"ct_empty","call_id":"call_empty","name":"empty","input":""}],"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}`, &response))

	chat, usage, err := ResponsesResponseToChatCompletionsResponse(&response, "chat_1")
	require.NoError(t, err)
	assert.Equal(t, 5, usage.TotalTokens)
	assert.Equal(t, "tool_calls", chat.Choices[0].FinishReason)
	encoded, err := common.Marshal(chat.Choices[0].Message.ParseToolCalls())
	require.NoError(t, err)
	assert.JSONEq(t, `[{"id":"call_patch","type":"custom","namespace":"editor","custom":{"name":"apply_patch","input":"*** Begin Patch\n+raw text\n*** End Patch"}},{"id":"call_lookup","type":"function","namespace":"search","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}},{"id":"call_empty","type":"custom","custom":{"name":"empty","input":""}}]`, string(encoded))
}

func TestResponsesCustomStreamPreservesInputAndDelayedMetadata(t *testing.T) {
	tests := []struct {
		name   string
		events []string
	}{
		{
			name: "input deltas and item done",
			events: []string{
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":""}}`,
				`{"type":"response.custom_tool_call_input.delta","output_index":0,"delta":"*** Begin "}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"*** Begin Patch\nraw text"}}`,
			},
		},
		{
			name: "full input on done before metadata",
			events: []string{
				`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ct_1","delta":"*** Begin "}`,
				`{"type":"response.custom_tool_call_input.done","output_index":0,"item_id":"ct_1","input":"*** Begin Patch\nraw text"}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"*** Begin Patch\nraw text"}}`,
			},
		},
		{
			name: "delayed name and terminal input",
			events: []string{
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","namespace":"editor"}}`,
				`{"type":"response.custom_tool_call_input.delta","output_index":0,"delta":"*** Begin "}`,
				`{"type":"response.completed","response":{"status":"completed","output":[{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"*** Begin Patch\nraw text"}]}}`,
			},
		},
		{
			name: "pending input before initial empty item",
			events: []string{
				`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ct_1","delta":"*** Begin Patch\nraw text"}`,
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":""}}`,
			},
		},
		{
			name: "terminal full input only",
			events: []string{
				`{"type":"response.done","response":{"status":"completed","output":[{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"*** Begin Patch\nraw text"}]}}`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := NewResponsesToChatStreamState("gpt-test", false)
			var input, name strings.Builder
			var callID strings.Builder
			var namespace string
			for _, raw := range tt.events {
				var event dto.ResponsesStreamResponse
				require.NoError(t, common.UnmarshalJsonStr(raw, &event))
				chunks, err := ResponsesStreamEventToChatChunks(&event, state)
				require.NoError(t, err)
				for _, chunk := range chunks {
					for _, call := range chunk.Choices[0].Delta.ToolCalls {
						encoded, err := common.Marshal(call)
						require.NoError(t, err)
						var wire struct {
							ID        string         `json:"id"`
							Type      string         `json:"type"`
							Namespace string         `json:"namespace"`
							Function  map[string]any `json:"function"`
							Custom    struct {
								Name  string `json:"name"`
								Input string `json:"input"`
							} `json:"custom"`
						}
						require.NoError(t, common.Unmarshal(encoded, &wire))
						assert.Equal(t, "custom", wire.Type)
						assert.Nil(t, wire.Function, "custom output must not include function")
						input.WriteString(wire.Custom.Input)
						name.WriteString(wire.Custom.Name)
						callID.WriteString(wire.ID)
						if wire.Namespace != "" {
							namespace = wire.Namespace
						}
					}
				}
			}
			assert.Equal(t, "*** Begin Patch\nraw text", input.String())
			assert.Equal(t, "apply_patch", name.String())
			assert.Equal(t, "call_patch", callID.String())
			assert.Equal(t, "editor", namespace)
		})
	}
}

func TestResponsesBufferedCustomDoneRecoversInput(t *testing.T) {
	tests := []struct {
		name      string
		events    []string
		wantInput string
	}{
		{name: "full done input before metadata", events: []string{
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ct_1","delta":"raw "}`,
			`{"type":"response.custom_tool_call_input.done","output_index":0,"item_id":"ct_1","input":"raw patch"}`,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor"}}`,
		}, wantInput: "raw patch"},
		{name: "pending input before initial empty item", events: []string{
			`{"type":"response.custom_tool_call_input.delta","item_id":"ct_1","delta":"raw patch"}`,
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":""}}`,
		}, wantInput: "raw patch"},
		{name: "explicit empty input done before metadata", events: []string{
			`{"type":"response.custom_tool_call_input.done","output_index":0,"item_id":"ct_1","input":""}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor"}}`,
		}, wantInput: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accumulator := NewResponsesBufferedAccumulator()
			for _, raw := range tt.events {
				var event dto.ResponsesStreamResponse
				require.NoError(t, common.UnmarshalJsonStr(raw, &event))
				accumulator.ProcessEvent(&event)
			}
			response := &dto.OpenAIResponsesResponse{}
			accumulator.SupplementResponseOutput(response)
			chat, _, err := ResponsesResponseToChatCompletionsResponse(response, "chat_1")
			require.NoError(t, err)
			encoded, err := common.Marshal(chat.Choices[0].Message.ParseToolCalls())
			require.NoError(t, err)
			var calls []struct {
				Type      string `json:"type"`
				Namespace string `json:"namespace"`
				Custom    struct {
					Name  string  `json:"name"`
					Input *string `json:"input"`
				} `json:"custom"`
			}
			require.NoError(t, common.Unmarshal(encoded, &calls))
			require.Len(t, calls, 1)
			assert.Equal(t, "custom", calls[0].Type)
			assert.Equal(t, "editor", calls[0].Namespace)
			assert.Equal(t, "apply_patch", calls[0].Custom.Name)
			require.NotNil(t, calls[0].Custom.Input)
			assert.Equal(t, tt.wantInput, *calls[0].Custom.Input)
		})
	}
}

func TestResponsesFunctionStreamPreservesNamespace(t *testing.T) {
	state := NewResponsesToChatStreamState("gpt-test", false)
	var event dto.ResponsesStreamResponse
	require.NoError(t, common.UnmarshalJsonStr(`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call_lookup","name":"lookup","namespace":"search"}}`, &event))
	chunks, err := ResponsesStreamEventToChatChunks(&event, state)
	require.NoError(t, err)
	require.Len(t, chunks, 2)
	encoded, err := common.Marshal(chunks[1].Choices[0].Delta.ToolCalls[0])
	require.NoError(t, err)
	assert.JSONEq(t, `{"index":0,"id":"call_lookup","type":"function","namespace":"search","function":{"name":"lookup","arguments":""}}`, string(encoded))
}
