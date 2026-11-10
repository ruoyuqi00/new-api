package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPTResponsesRetriesIncompleteWithoutUsefulOutput(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	service.InitTokenEncoders()
	for _, test := range []struct {
		name, prefix, terminal, tools string
	}{
		{name: "unknown_reason", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"unknown"}}}`},
		{name: "explicit_unknown_failure", terminal: `{"type":"response.failed","response":{"error":{"code":"unknown_error"}}}`},
		{name: "rate_limit_code", terminal: `{"type":"response.failed","response":{"error":{"code":"rate_limit_exceeded"}}}`},
		{name: "overload_type", terminal: `{"type":"error","error":{"type":"overloaded_error"}}`},
		{name: "timeout_code", terminal: `{"type":"response.failed","response":{"error":{"code":"upstream_timeout"}}}`},
		{name: "api_error", terminal: `{"type":"response.failed","response":{"error":{"code":"api_error"}}}`},
		{name: "empty_reasoning_output", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"unknown"},"output":[{"type":"reasoning","id":"rs_private","summary":[],"encrypted_content":"private-state"}]}}`},
		{name: "empty_output_done_events", prefix: "data: {\"type\":\"response.output_item.done\",\"item\":{\"id\":\"rs_private\",\"type\":\"reasoning\",\"summary\":[]}}\n\n" +
			"data: {\"type\":\"response.output_text.done\",\"text\":\"\"}\n\n"},
		{name: "custom_tool_declaration", tools: `[{"type":"custom","name":"apply_patch"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`), Tools: []byte(test.tools)}
			body := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_private\"}}\n\n" + test.prefix
			if test.terminal != "" {
				body += "data: " + test.terminal + "\n\n"
			}
			usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(body))})
			require.NotNil(t, relayErr, "an empty failed attempt must reach the retry controller")
			assert.Equal(t, "upstream_stream_retry", string(relayErr.GetErrorCode()))
			assert.Nil(t, usage)
			assert.Empty(t, recorder.Body.String(), "withheld response IDs must not escape to the client")
		})
	}
}

func TestGPTResponsesPermanentFailureKeepsErrorWithoutReplay(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, test := range []struct {
		name, terminal, code string
	}{
		{name: "context_length", terminal: `{"type":"response.failed","response":{"error":{"code":"context_length_exceeded","message":"Bearer private-key https://private.example"}}}`, code: "context_length_exceeded"},
		{name: "invalid_request_type_without_code", terminal: `{"type":"error","error":{"type":"invalid_request_error","message":"private-message"}}`, code: "invalid_request_error"},
		{name: "unknown_code_with_permanent_type", terminal: `{"type":"response.failed","response":{"error":{"code":"unknown_error","type":"invalid_request_error"}}}`, code: "invalid_request_error"},
		{name: "expired_response_chain", terminal: `{"type":"response.failed","response":{"error":{"code":"previous_response_not_found"}}}`, code: "previous_response_not_found"},
		{name: "unrecognized_code", terminal: `{"type":"response.failed","response":{"error":{"code":"private-provider-code"}}}`, code: "upstream_response_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.SetEstimatePromptTokens(20)
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
			_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader("data: " + test.terminal + "\n\n"))})
			require.Nil(t, relayErr, "a permanent error must not reach the replay controller")
			assert.Contains(t, recorder.Body.String(), `"code":"`+test.code+`"`)
			assert.NotContains(t, recorder.Body.String(), "event: response.incomplete")
			assert.NotContains(t, recorder.Body.String(), "private-")
			assert.NotContains(t, recorder.Body.String(), "private.example")
		})
	}
}

func TestGPTResponsesTransientErrorAfterOutputCannotReplay(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, test := range []struct {
		name, prefix, previous, conversation, tools string
	}{
		{name: "published_text", prefix: "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial answer\"}\n\n"},
		{name: "published_tool", prefix: "data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\",\"name\":\"execute\",\"call_id\":\"call_1\",\"arguments\":\"{}\"}}\n\n"},
		{name: "previous_response", previous: "resp_existing"},
		{name: "provider_conversation", conversation: `"conv_existing"`},
		{name: "provider_tool", tools: `[{"type":"web_search"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`),
				PreviousResponseID: test.previous, Conversation: []byte(test.conversation), Tools: []byte(test.tools)}
			body := test.prefix + "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"rate_limit_exceeded\"}}}\n\n"
			_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, relayErr)
			assert.Contains(t, recorder.Body.String(), "event: response.failed")
			assert.NotContains(t, recorder.Body.String(), "event: response.incomplete")
			if test.prefix != "" {
				assert.Contains(t, recorder.Body.String(), strings.TrimPrefix(strings.TrimSpace(test.prefix), "data: "))
			}
		})
	}
}

// Invoke the real keepalive callback before any provider event, without relying
// on timer scheduling. The scanner owns this reader while the callback runs.
type responsesStartupHeartbeatBody struct {
	io.Reader
	context *gin.Context
	info    *relaycommon.RelayInfo
	started bool
}

func (body *responsesStartupHeartbeatBody) Read(data []byte) (int, error) {
	if !body.started {
		body.started = true
		if body.info.BeforeStreamPing == nil {
			return 0, fmt.Errorf("stream keepalive callback was not installed")
		}
		if err := body.info.BeforeStreamPing(); err != nil {
			return 0, err
		}
		if err := helper.PingData(body.context); err != nil {
			return 0, err
		}
	}
	return body.Reader.Read(data)
}

func (body *responsesStartupHeartbeatBody) Close() error { return nil }

func TestGPTResponsesHeartbeatDoesNotPublishFailedAttempt(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, turnState := range []string{"", "already-published-turn-state"} {
		t.Run(turnState, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
			body := &responsesStartupHeartbeatBody{context: c, info: info, Reader: strings.NewReader(
				"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_failed_private\"}}\n\n" +
					"data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"unknown\"}}}\n\n")}
			_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: body,
				Header: http.Header{"X-Codex-Turn-State": {turnState}}})
			assert.True(t, c.Writer.Written(), "the client must receive a heartbeat while waiting")
			assert.Contains(t, recorder.Body.String(), ": PING")
			if turnState != "" {
				assert.Nil(t, relayErr, "a published provider turn state must not be replayed")
				assert.Equal(t, turnState, recorder.Result().Header.Get("X-Codex-Turn-State"))
				return
			}
			require.NotNil(t, relayErr)
			assert.Equal(t, "upstream_stream_retry", string(relayErr.GetErrorCode()))
			assert.NotContains(t, recorder.Body.String(), "resp_failed_private")
			assert.NotContains(t, recorder.Body.String(), "response.incomplete")
		})
	}
}

func TestGPTResponsesIncompleteContentAndFilteringCannotBeReplayed(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, test := range []struct {
		name, reason, output string
	}{
		{name: "content_filter", reason: "content_filter", output: `[]`},
		{name: "message_text", reason: "unknown", output: `[{"type":"message","content":[{"type":"output_text","text":"partial answer"}]}]`},
		{name: "reasoning_summary", reason: "unknown", output: `[{"type":"reasoning","summary":[{"type":"summary_text","text":"partial reasoning"}]}]`},
		{name: "function_call", reason: "unknown", output: `[{"type":"function_call","call_id":"call_execute","name":"execute","arguments":"{}"}]`},
		{name: "custom_call", reason: "unknown", output: `[{"type":"custom_tool_call","call_id":"call_patch","name":"apply_patch","input":"patch"}]`},
		{name: "refusal", reason: "unknown", output: `[{"type":"message","content":[{"type":"refusal","refusal":"refused"}]}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.SetEstimatePromptTokens(20)
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"hello"`)}
			body := fmt.Sprintf("data: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":%q},\"output\":%s}}\n\n", test.reason, test.output)
			_, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(body))})
			assert.Nil(t, relayErr, "filtering and material output must not be submitted again")
			assert.Contains(t, recorder.Body.String(), "event: response.incomplete")
			if test.reason == "content_filter" {
				assert.Contains(t, recorder.Body.String(), `"reason":"content_filter"`)
			}
		})
	}
}
