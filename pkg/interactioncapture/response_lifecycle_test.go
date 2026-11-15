package interactioncapture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractResponsesStreamAcceptsLifecycleWithoutDuplicatingText(t *testing.T) {
	body := strings.Join([]string{
		`event: codex.response.metadata`,
		`data: {"type":"codex.rate_limits","plan_type":"pro","rate_limits":{"allowed":true},"credits":null,"metadata":{"name":"PRIVATE"}}`,
		``,
		`event: response.created`,
		`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_PRIVATE","status":"in_progress","output":[],"metadata":{"text":"PRIVATE"}}}`,
		``,
		`event: response.in_progress`,
		`data: {"type":"response.in_progress","sequence_number":1,"response":{"id":"resp_PRIVATE","status":"in_progress","output":[]}}`,
		``,
		`event: response.output_item.added`,
		`data: {"type":"response.output_item.added","sequence_number":2,"output_index":0,"item":{"id":"msg_PRIVATE","type":"message","role":"assistant","status":"in_progress","content":[]}}`,
		``,
		`event: response.content_part.added`,
		`data: {"type":"response.content_part.added","sequence_number":3,"item_id":"msg_PRIVATE","output_index":0,"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}}`,
		``,
		`event: response.output_text.delta`,
		`data: {"type":"response.output_text.delta","sequence_number":4,"item_id":"msg_PRIVATE","output_index":0,"content_index":0,"delta":" hello 192.0.2.1"}`,
		``,
		`event: response.output_text.delta`,
		`data: {"type":"response.output_text.delta","sequence_number":5,"item_id":"msg_PRIVATE","output_index":0,"content_index":0,"delta":"\nworld "}`,
		``,
		`event: response.output_text.done`,
		`data: {"type":"response.output_text.done","sequence_number":6,"item_id":"msg_PRIVATE","output_index":0,"content_index":0,"text":" hello 192.0.2.1\nworld "}`,
		``,
		`event: response.content_part.done`,
		`data: {"type":"response.content_part.done","sequence_number":7,"item_id":"msg_PRIVATE","output_index":0,"content_index":0,"part":{"type":"output_text","text":" hello 192.0.2.1\nworld ","annotations":[]}}`,
		``,
		`event: response.output_item.done`,
		`data: {"type":"response.output_item.done","sequence_number":8,"output_index":0,"item":{"id":"msg_PRIVATE","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":" hello 192.0.2.1\nworld ","annotations":[]}]}}`,
		``,
		`event: response.completed`,
		`data: {"type":"response.completed","sequence_number":9,"response":{"id":"resp_PRIVATE","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":" hello 192.0.2.1\nworld "}]}],"usage":{"input_tokens":7,"output_tokens":3}}}`,
		``,
		``,
	}, "\n")
	text, usage, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	require.NoError(t, err)
	assert.Equal(t, " hello 192.0.2.1\nworld ", text)
	assert.Equal(t, Usage{PromptTokens: 7, CompletionTokens: 3}, usage)
}

func TestExtractClaudeStreamAcceptsPingAndPreservesMessageUsage(t *testing.T) {
	body := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_PRIVATE","type":"message","role":"assistant","content":[],"model":"claude-test","usage":{"input_tokens":5,"output_tokens":1}}}`,
		``,
		`event: ping`,
		`data: {"type":"ping"}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"你好 2001:db8::1\n "}}`,
		``,
		`event: ping`,
		`data: {"type":"ping"}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
		``,
	}, "\n")
	text, usage, err := ExtractResponseText("/v1/messages", "text/event-stream", []byte(body))
	require.NoError(t, err)
	assert.Equal(t, "你好 2001:db8::1\n ", text)
	assert.Equal(t, Usage{PromptTokens: 5, CompletionTokens: 3}, usage)
}

func TestExtractResponsesStreamIgnoresOnlyKnownMetadataTypes(t *testing.T) {
	for _, kind := range []string{"response.queued", "response.metadata", "response.reasoning_summary_part.added", "response.reasoning_summary_part.done", "response.reasoning_summary_text.done", "response.reasoning_text.done", "response.refusal.done", "response.function_call_arguments.done", "codex.rate_limits", "ping"} {
		t.Run(kind, func(t *testing.T) {
			body := "data: {\"type\":\"" + kind + "\",\"text\":\"PRIVATE\",\"content\":\"PRIVATE\",\"metadata\":{\"text\":\"PRIVATE\"}}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"body\"}\n\n"
			text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
			require.NoError(t, err)
			assert.Equal(t, "body", text)
		})
	}
	for _, kind := range []string{"response.unknown_metadata", "codex.unknown_metadata"} {
		t.Run(kind, func(t *testing.T) {
			body := "data: {\"type\":\"" + kind + "\",\"text\":\"PRIVATE\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"body\"}\n\n"
			text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
			assert.ErrorIs(t, err, ErrUnsupported)
			assert.Empty(t, text)
		})
	}
}

func TestExtractResponsesReasoningTextDeltaPreservesBody(t *testing.T) {
	body := "data: {\"type\":\"response.reasoning_text.delta\",\"item_id\":\"rs_PRIVATE\",\"delta\":\" reason 192.0.2.1\\n \"}\n\ndata: {\"type\":\"response.reasoning_text.done\",\"item_id\":\"rs_PRIVATE\",\"text\":\" reason 192.0.2.1\\n \"}\n\n"
	text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	require.NoError(t, err)
	assert.Equal(t, " reason 192.0.2.1\n ", text)
}

func TestExtractResponsesDoneAliasPreservesTerminalUsageAndSnapshot(t *testing.T) {
	terminal := "data: {\"type\":\"response.done\",\"response\":{\"id\":\"resp_PRIVATE\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\" hello 192.0.2.1\\n \"}]}],\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}}\n\n"
	for _, test := range []struct{ name, prefix string }{
		{name: "terminal snapshot"},
		{name: "deltas are not duplicated", prefix: "data: {\"type\":\"response.output_text.delta\",\"delta\":\" hello 192.0.2.1\\n \"}\n\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			text, usage, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(test.prefix+terminal))
			require.NoError(t, err)
			assert.Equal(t, " hello 192.0.2.1\n ", text)
			assert.Equal(t, Usage{PromptTokens: 7, CompletionTokens: 3}, usage)
		})
	}
}
