package interactioncapture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractResponsesCustomToolInputCompletesWithoutDuplication(t *testing.T) {
	for _, test := range []struct {
		name   string
		frames []string
		want   string
	}{
		{name: "complete deltas", frames: []string{
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_PRIVATE","delta":"raw "}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_PRIVATE","delta":"patch\n "}`,
			`{"type":"response.custom_tool_call_input.done","output_index":1,"item_id":"ct_PRIVATE","input":"raw patch\n "}`,
			`{"type":"response.output_item.done","output_index":1,"item":{"type":"custom_tool_call","id":"ct_PRIVATE","call_id":"call_PRIVATE","name":"apply_patch","namespace":"PRIVATE","input":"raw patch\n ","metadata":{"text":"PRIVATE"}}}`,
		}, want: "raw patch\n "},
		{name: "done completes partial delta", frames: []string{
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_PRIVATE","delta":"raw "}`,
			`{"type":"response.custom_tool_call_input.done","output_index":1,"item_id":"ct_PRIVATE","input":"raw patch"}`,
		}, want: "raw patch"},
		{name: "item id resolves prior output index", frames: []string{
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_PRIVATE","delta":"raw "}`,
			`{"type":"response.custom_tool_call_input.done","item_id":"ct_PRIVATE","input":"raw patch"}`,
		}, want: "raw patch"},
		{name: "interleaved tools retain separate prefixes", frames: []string{
			`{"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"ct_PRIVATE_A","delta":"A"}`,
			`{"type":"response.custom_tool_call_input.delta","output_index":1,"item_id":"ct_PRIVATE_B","delta":"B"}`,
			`{"type":"response.custom_tool_call_input.done","output_index":0,"item_id":"ct_PRIVATE_A","input":"AX"}`,
			`{"type":"response.custom_tool_call_input.done","output_index":1,"item_id":"ct_PRIVATE_B","input":"BY"}`,
		}, want: "ABXY"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := "data: " + strings.Join(test.frames, "\n\ndata: ") + "\n\n"
			text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
			require.NoError(t, err)
			assert.Equal(t, test.want, text)
		})
	}
}

func TestExtractResponsesCustomToolTerminalSnapshotRetainsInputOnly(t *testing.T) {
	body := "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"custom_tool_call\",\"id\":\"ct_PRIVATE\",\"call_id\":\"call_PRIVATE\",\"name\":\"apply_patch\",\"namespace\":\"PRIVATE\",\"input\":\" raw patch 192.0.2.1\\n \",\"metadata\":{\"text\":\"PRIVATE\"}}],\"usage\":{\"input_tokens\":2,\"output_tokens\":3}}}\n\n"
	text, usage, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	require.NoError(t, err)
	assert.Equal(t, " raw patch 192.0.2.1\n \napply_patch", text)
	assert.Equal(t, Usage{PromptTokens: 2, CompletionTokens: 3}, usage)
}

func TestExtractResponsesErrorTerminalKeepsBodyAndIgnoresErrorEnvelope(t *testing.T) {
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial body\"}\n\ndata: {\"type\":\"response.error\",\"error\":{\"message\":\"PRIVATE credential sk-example\"},\"text\":\"PRIVATE\",\"response\":{\"error\":{\"message\":\"PRIVATE\"},\"usage\":{\"input_tokens\":2,\"output_tokens\":3}}}\n\n"
	text, usage, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	require.NoError(t, err)
	assert.Equal(t, "partial body", text)
	assert.Equal(t, Usage{PromptTokens: 2, CompletionTokens: 3}, usage)
}

func TestExtractResponsesCustomToolRejectsInconsistentDoneInput(t *testing.T) {
	body := "data: {\"type\":\"response.custom_tool_call_input.delta\",\"output_index\":1,\"delta\":\"raw \"}\n\ndata: {\"type\":\"response.custom_tool_call_input.done\",\"output_index\":1,\"input\":\"different input\"}\n\n"
	text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	assert.ErrorIs(t, err, ErrUnsupported)
	assert.Empty(t, text)
}
