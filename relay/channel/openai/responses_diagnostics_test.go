package openai

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesConsumptionDiagnosesIncompleteSeparatelyFromEOF(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, terminal, status, upstream, public, reason string
		fallback                                         bool
	}{
		{name: "upstream incomplete without reason", terminal: `{"type":"response.incomplete","response":{"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`, status: "incomplete", upstream: "response.incomplete", public: "response.incomplete", reason: "unknown"},
		{name: "upstream failure", terminal: `{"type":"response.failed","response":{"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`, status: "failed", upstream: "response.failed", public: "response.failed", reason: "unknown"},
		{name: "EOF without terminal", status: "incomplete", public: "response.incomplete", reason: "missing_terminal", fallback: true},
		{name: "completed without usage", terminal: `{"type":"response.completed","response":{"output":[]}}`, status: "completed", upstream: "response.completed", public: "response.completed", fallback: true},
		{name: "completed with usage", terminal: `{"type":"response.completed","response":{"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`, status: "completed", upstream: "response.completed", public: "response.completed"},
		{name: "private reason stays private", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"Bearer secret upstream.example"},"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`, status: "incomplete", upstream: "response.incomplete", public: "response.incomplete", reason: "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.IsStream = true
			info.OriginModelName = "gpt-test"
			info.RelayMode = relayconstant.RelayModeResponses
			info.SetEstimatePromptTokens(10)
			body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"
			if tc.terminal != "" {
				body += "data: " + tc.terminal + "\n\n"
			}
			usage, failure := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, failure)
			require.NotNil(t, usage)
			other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
			encoded, err := common.Marshal(other)
			require.NoError(t, err)
			assert.Equal(t, tc.status, gjson.GetBytes(encoded, "response_status").String())
			assert.Equal(t, tc.upstream, gjson.GetBytes(encoded, "admin_info.responses_stream.upstream_event").String())
			assert.Equal(t, tc.public, gjson.GetBytes(encoded, "admin_info.responses_stream.public_event").String())
			assert.Equal(t, tc.reason, gjson.GetBytes(encoded, "admin_info.responses_stream.reason").String())
			assert.Equal(t, tc.fallback, gjson.GetBytes(encoded, "admin_info.responses_stream.gateway_fallback").Bool())
			if tc.status != "completed" {
				assert.Equal(t, "error", gjson.GetBytes(encoded, "stream_status.status").String())
			}
			assert.Contains(t, recorder.Body.String(), `"type":"`+tc.public+`"`)
			assert.NotContains(t, string(encoded), "secret")
			assert.NotContains(t, string(encoded), "upstream.example")
		})
	}
}

func TestEstimatedResponsesTerminalWithoutScannerIsRecordedAsIncomplete(t *testing.T) {
	c, _ := clientResponseTestContext()
	c.Request.URL.Path = "/v1/responses"
	info := mappedResponsesClientResponseInfo()
	info.IsStream = true
	info.RelayMode = relayconstant.RelayModeResponses
	require.NoError(t, EmitEstimatedGPTStreamTerminal(c, info, &dto.Usage{PromptTokens: 10, UsageSource: "estimated"}, "resp_test", 0, "gpt-test", "", 0))
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	assert.Equal(t, "incomplete", other["response_status"])
}

func TestResponsesToChatKeepsUpstreamIncompleteInConsumption(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n" +
		"data: {\"type\":\"response.incomplete\",\"response\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"total_tokens\":12}}}\n\n"
	c, _, resp, info := newResponsesChatTestContext(t, body, true)
	info.RelayMode = relayconstant.RelayModeChatCompletions
	_, failure := OaiResponsesToChatStreamHandler(c, info, resp)
	require.Nil(t, failure)
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	assert.Equal(t, "incomplete", other["response_status"])
}

func TestResponsesImageEOFRecordsSynthesizedFailure(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	c, recorder := clientResponseTestContext()
	c.Request.URL.Path = "/v1/responses"
	info := mappedResponsesClientResponseInfo()
	info.IsStream = true
	info.RelayMode = relayconstant.RelayModeResponses
	body := "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"image_generation_call\",\"id\":\"img_test\",\"status\":\"completed\",\"result\":\"image\"}}\n\n"
	_, failure := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))})
	require.Nil(t, failure)
	assert.Contains(t, recorder.Body.String(), `"type":"response.failed"`)
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	assert.Equal(t, "failed", other["response_status"])
	assert.Equal(t, "response.failed", info.ResponsesDiagnostics.PublicEvent)
	assert.True(t, info.ResponsesDiagnostics.GatewayFallback)
}

func TestResponsesFailureDiagnosticsKeepOnlyRecognizedErrorCodes(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, test := range []struct {
		name, terminal, code, category string
	}{
		{name: "nested server error", terminal: `{"type":"response.failed","response":{"error":{"code":"server_error","message":"Bearer private-secret https://private.example"}}}`, code: "server_error", category: "upstream_error"},
		{name: "top level rate limit", terminal: `{"type":"error","code":"rate_limit_exceeded","message":"Bearer private-secret https://private.example"}`, code: "rate_limit_exceeded", category: "rate_limit"},
		{name: "nested overload type", terminal: `{"type":"error","error":{"type":"overloaded_error","message":"private-secret"}}`, category: "overloaded"},
		{name: "context limit", terminal: `{"type":"error","error":{"code":"context_length_exceeded","type":"invalid_request_error","message":"private-secret"}}`, code: "context_length_exceeded", category: "invalid_request"},
		{name: "unrecognized code is private", terminal: `{"type":"error","code":"private-secret","error":{"type":"private-secret"}}`, code: "other", category: "unknown"},
		{name: "output limit", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`, category: "output_limit"},
		{name: "content filter", terminal: `{"type":"response.incomplete","response":{"incomplete_details":{"reason":"content_filter"}}}`, category: "content_filter"},
		{name: "successful completion", terminal: `{"type":"response.completed","response":{"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.IsStream = true
			info.OriginModelName = "gpt-test"
			info.RelayMode = relayconstant.RelayModeResponses
			info.SetEstimatePromptTokens(10)
			body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n" + "data: " + test.terminal + "\n\n"
			usage, failure := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, failure)
			require.NotNil(t, usage)
			metadata, err := common.Marshal(service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1))
			require.NoError(t, err)
			assert.Equal(t, test.code, gjson.GetBytes(metadata, "admin_info.responses_stream.error_code").String())
			assert.Equal(t, test.category, gjson.GetBytes(metadata, "admin_info.responses_stream.failure_class").String())
			assert.NotContains(t, string(metadata), "private-secret")
			assert.NotContains(t, string(metadata), "private.example")
			assert.NotContains(t, recorder.Body.String(), "private-secret")
			assert.NotContains(t, recorder.Body.String(), "private.example")
		})
	}
}
