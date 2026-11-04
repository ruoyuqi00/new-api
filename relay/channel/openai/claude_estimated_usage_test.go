package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestClaudeResponsesPreservesTerminalAndConfirmedOutput(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, test := range []struct {
		name, event, usage string
		output             int
	}{
		{name: "completed without usage", event: "response.completed"},
		{name: "failed without usage", event: "response.failed"},
		{name: "incomplete without usage", event: "response.incomplete"},
		{name: "confirmed zero output", event: "response.completed", usage: `,"usage":{"input_tokens":100,"output_tokens":0,"total_tokens":100}`},
		{name: "confirmed one output", event: "response.completed", usage: `,"usage":{"input_tokens":100,"output_tokens":1,"total_tokens":101}`, output: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName = "claude-opus-4-6"
			info.IsStream = true
			info.RelayMode = relayconstant.RelayModeResponses
			info.SetEstimatePromptTokens(400)
			body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n" +
				fmt.Sprintf("data: {\"type\":%q,\"response\":{\"id\":\"resp_claude\"%s}}\n\n", test.event, test.usage)
			usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, relayErr)
			require.Contains(t, recorder.Body.String(), "event: "+test.event)
			require.Equal(t, test.output, usage.CompletionTokens)
			if test.usage == "" {
				require.False(t, info.StreamEstimatedTerminalSent)
				require.Zero(t, usage.PromptTokens)
			} else {
				require.True(t, info.StreamTerminalUsageSeen)
				require.Equal(t, "upstream", usage.UsageSource)
			}
		})
	}
}

func TestClaudeCompatibleNonstreamDoesNotInventUsage(t *testing.T) {
	c, recorder := clientResponseTestContext()
	info := mappedClientResponseInfo()
	info.OriginModelName = "claude-opus-4-6"
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.SetEstimatePromptTokens(400)
	response := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
		`{"id":"chat_claude","choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}]}`))}
	usage, relayErr := OpenaiHandler(c, info, response)
	require.Nil(t, relayErr)
	require.Zero(t, usage.PromptTokens)
	require.Zero(t, usage.CompletionTokens)
	require.Zero(t, usage.PromptTokensDetails.CachedTokens)
	require.Equal(t, "estimated", usage.UsageSource)
	require.NotContains(t, recorder.Body.String(), `"completion_tokens":1`)
}

func TestClaudeCompatibleStreamPreservesNaturalCompletionWithoutUsage(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	c, recorder := clientResponseTestContext()
	info := mappedClientResponseInfo()
	info.OriginModelName = "claude-opus-4-6"
	info.IsStream = true
	info.RelayFormat = types.RelayFormatOpenAI
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.SetEstimatePromptTokens(400)
	response := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
		"data: {\"id\":\"chat_claude\",\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n" +
			"data: {\"id\":\"chat_claude\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: [DONE]\n\n"))}
	usage, relayErr := OaiStreamHandler(c, info, response)
	require.Nil(t, relayErr)
	require.Zero(t, usage.CompletionTokens)
	require.Equal(t, 1, strings.Count(recorder.Body.String(), "[DONE]"))
	require.Contains(t, recorder.Body.String(), `"finish_reason":"stop"`)
	require.NotContains(t, recorder.Body.String(), `"finish_reason":"length"`)
	require.NotContains(t, recorder.Body.String(), `"completion_tokens":1`)
}
