package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOaiResponsesNativeToolsSurviveInvalidUsageSanitization(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })

	const output = `[{"type":"tool_search_call","id":"ts_1","status":"completed","arguments":{"query":"edit files"},"execution":"server"},{"type":"mcp_list_tools","id":"mcp_1","server_label":"editor","tools":[{"name":"apply_patch","input_schema":{"type":"object","properties":{"patch":{"type":"string"}}}}]},{"type":"custom_tool_call","id":"ct_1","call_id":"call_patch","name":"apply_patch","namespace":"editor","input":"raw patch","status":"completed"}]`
	for _, test := range []struct {
		name          string
		startup       string
		terminalUsage string
	}{
		{name: "pending completed terminal", terminalUsage: `{"input_tokens":0,"output_tokens":0,"total_tokens":0}`},
		{name: "startup response", startup: fmt.Sprintf("data: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp_1\",\"status\":\"in_progress\",\"output\":%s,\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n", output), terminalUsage: `{"input_tokens":20,"output_tokens":2,"total_tokens":22}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, recorder := clientResponseTestContext()
			c.Request.URL.Path = "/v1/responses"
			info := mappedResponsesClientResponseInfo()
			info.OriginModelName, info.IsStream, info.RelayMode = "gpt-test", true, relayconstant.RelayModeResponses
			info.DisablePing = true
			info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"edit the file"`)}
			info.SetEstimatePromptTokens(20)
			body := test.startup + fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-test\",\"status\":\"completed\",\"output\":%s,\"usage\":%s}}\n\ndata: [DONE]\n\n", output, test.terminalUsage)

			usage, relayErr := OaiResponsesStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, relayErr)
			require.NotNil(t, usage)
			assert.True(t, info.StreamTerminalSuccess)
			var events []gjson.Result
			for _, line := range strings.Split(recorder.Body.String(), "\n") {
				if strings.HasPrefix(line, "data: {") {
					events = append(events, gjson.Parse(strings.TrimPrefix(line, "data: ")))
				}
			}
			require.NotEmpty(t, events)
			terminal := events[len(events)-1]
			assert.Equal(t, "response.completed", terminal.Get("type").String())
			assert.JSONEq(t, output, terminal.Get("response.output").Raw)
			assert.Equal(t, int64(20), terminal.Get("response.usage.input_tokens").Int())
			if test.startup != "" {
				require.Len(t, events, 2)
				assert.Equal(t, "response.in_progress", events[0].Get("type").String())
				assert.JSONEq(t, output, events[0].Get("response.output").Raw)
				assert.False(t, events[0].Get("response.usage").Exists())
				assert.Equal(t, "upstream", usage.UsageSource)
			} else {
				assert.Equal(t, "estimated", usage.UsageSource)
				assert.Equal(t, "estimated", terminal.Get("response.usage_source").String())
				assert.Positive(t, terminal.Get("response.usage.output_tokens").Int())
			}
		})
	}
}
