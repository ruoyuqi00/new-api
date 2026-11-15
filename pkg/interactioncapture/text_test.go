package interactioncapture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractRequestTextPreservesTextAndDropsEnvelope(t *testing.T) {
	body := []byte(`{"model":"real-model","user":"private","messages":[{"role":"user","content":[{"type":"text","text":"hello 192.0.2.1"},{"type":"image_url","image_url":{"url":"data:image/png;base64,SECRET"}}]},{"role":"assistant","tool_calls":[{"id":"private-id","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"hello\"}"}}]}]}`)
	text, err := ExtractRequestText("/v1/chat/completions", body)
	require.NoError(t, err)
	require.Contains(t, text, "hello 192.0.2.1")
	require.Contains(t, text, "lookup")
	require.NotContains(t, text, "private")
	require.NotContains(t, text, "SECRET")
}

func TestExtractResponseTextPreservesBodyIPAndUsage(t *testing.T) {
	body := []byte(`{"id":"private","choices":[{"message":{"content":"answer 2001:db8::1","tool_calls":[{"id":"private-call","function":{"name":"read","arguments":"{\"path\":\"a\"}"}}]}}],"usage":{"prompt_tokens":12,"completion_tokens":7},"metadata":{"ip":"198.51.100.2"}}`)
	text, usage, err := ExtractResponseText("/v1/chat/completions", "application/json", body)
	require.NoError(t, err)
	require.Equal(t, "answer 2001:db8::1\nread\n{\"path\":\"a\"}", text)
	require.Equal(t, Usage{PromptTokens: 12, CompletionTokens: 7}, usage)
	require.NotContains(t, text, "private")
}

func TestExtractResponseTextAssemblesSSEWithoutTerminalDuplicate(t *testing.T) {
	body := "data: {\"choices\":[{\"delta\":{\"content\":\"hello 192.0.2.1\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\ndata: [DONE]\n\n"
	text, _, err := ExtractResponseText("/v1/chat/completions", "text/event-stream", []byte(body))
	require.NoError(t, err)
	require.Equal(t, "hello 192.0.2.1 world", text)
}

func TestExtractResponsesStreamDoesNotDuplicateTerminalSnapshot(t *testing.T) {
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"hello\"}]}]}}\n\n"
	text, _, err := ExtractResponseText("/v1/responses", "text/event-stream", []byte(body))
	require.NoError(t, err)
	require.Equal(t, "hello", text)
}

func TestExtractClaudeAndResponsesLifecycleEvents(t *testing.T) {
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"private\"}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"text\",\"text\":\"Hi\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\ndata: {\"type\":\"response.output_text.done\",\"text\":\"Hi\"}\n\n"
	text, _, err := ExtractResponseText("/v1/messages", "text/event-stream", []byte(body))
	require.NoError(t, err)
	require.Equal(t, "Hi", text)
}

func TestExtractRejectsUnsupportedPayload(t *testing.T) {
	_, err := ExtractRequestText("/api/login", []byte(`{"password":"SECRET"}`))
	require.ErrorIs(t, err, ErrUnsupported)
	_, _, err = ExtractResponseText("/v1/chat/completions", "application/octet-stream", []byte("binary"))
	require.ErrorIs(t, err, ErrUnsupported)
	_, _, err = ExtractResponseText("/v1/chat/completions", "application/json", []byte(strings.Repeat("x", 10)))
	require.Error(t, err)
}

func TestExtractGeminiToolTextDropsIDsAndMedia(t *testing.T) {
	body := []byte(`{"contents":[{"parts":[{"functionCall":{"name":"lookup","args":{"query":"hello"}}},{"functionResponse":{"name":"lookup","response":{"answer":"world"},"id":"PRIVATE"}},{"inlineData":{"data":"PRIVATE","mimeType":"image/png"}}]}]}`)
	text, err := ExtractRequestText("/v1beta/models/gemini:generateContent", body)
	require.NoError(t, err)
	require.Contains(t, text, `{"query":"hello"}`)
	require.Contains(t, text, `{"answer":"world"}`)
	require.NotContains(t, text, "PRIVATE")
}
