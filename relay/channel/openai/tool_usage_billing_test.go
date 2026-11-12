package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAzureResponsesUsesReportedSearchTransactionsJSONAndSSE(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, count := range []int{0, 3} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("count=%d/stream=%t", count, stream), func(t *testing.T) {
				c, _ := clientResponseTestContext()
				c.Request.URL.Path = "/v1/responses"
				info := mappedResponsesClientResponseInfo()
				info.ChannelType = constant.ChannelTypeAzure
				info.RelayMode = relayconstant.RelayModeResponses
				info.IsStream = stream
				(&Adaptor{}).Init(info)
				output := `{"id":"ws_1","type":"web_search_call","status":"completed"}`
				response := fmt.Sprintf(`{"id":"resp_1","model":"upstream-model","status":"completed","output":[%s],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3},"tool_usage":{"web_search":{"num_requests":%d}}}`, output, count)
				body := response
				if stream {
					body = "data: {\"type\":\"response.output_item.done\",\"item\":" + output + "}\n\n" +
						"data: {\"type\":\"response.completed\",\"response\":" + response + "}\n\ndata: [DONE]\n\n"
				}
				resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
				var relayErr *types.NewAPIError
				if stream {
					_, relayErr = OaiResponsesStreamHandler(c, info, resp)
				} else {
					_, relayErr = OaiResponsesHandler(c, info, resp)
				}
				require.Nil(t, relayErr)
				require.NotNil(t, info.ResponsesUsageInfo)
				require.NotNil(t, info.BuiltInTools["bing_web_search"])
				assert.Equal(t, count, info.BuiltInTools["bing_web_search"].CallCount)
				assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
			})
		}
	}
}

func TestVendorInvalidSearchCounterDoesNotEraseObservedCall(t *testing.T) {
	for _, value := range []string{`null`, `"0"`, `-1`, `0.5`, `{}`, `true`} {
		t.Run(value, func(t *testing.T) {
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAzure}}
			(&Adaptor{}).Init(info)
			require.True(t, info.RecordResponsesBuiltInToolCall("web_search_call", "ws_1"))
			info.ApplyVendorToolUsage([]byte(`{"tool_usage":{"web_search":{"num_requests":` + value + `}}}`))
			assert.Equal(t, 1, info.BuiltInTools["web_search"].CallCount)
			assert.Nil(t, info.BuiltInTools["bing_web_search"])
		})
	}
}

func TestConvertedResponsesKeepToolAccountingAcrossJSONAndSSE(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, mode := range []string{"json", "stream", "buffered"} {
		t.Run(mode, func(t *testing.T) {
			output := `{"id":"ws_1","type":"web_search_call","status":"completed"}`
			response := `{"id":"resp_1","model":"gpt-test","status":"completed","output":[` + output + `,{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3},"tool_usage":{"web_search":{"num_requests":3}}}`
			body := response
			if mode != "json" {
				body = "data: {\"type\":\"response.output_item.done\",\"item\":" + output + "}\n\n" +
					"data: {\"type\":\"response.completed\",\"response\":" + response + "}\n\ndata: [DONE]\n\n"
			}
			c, _, resp, info := newResponsesChatTestContext(t, body, mode == "stream")
			info.ChannelType = constant.ChannelTypeAzure
			info.RelayMode = relayconstant.RelayModeChatCompletions
			(&Adaptor{}).Init(info)
			var relayErr *types.NewAPIError
			switch mode {
			case "json":
				_, relayErr = OaiResponsesToChatHandler(c, info, resp)
			case "stream":
				_, relayErr = OaiResponsesToChatStreamHandler(c, info, resp)
			case "buffered":
				_, relayErr = OaiResponsesToChatBufferedStreamHandler(c, info, resp)
			}
			require.Nil(t, relayErr)
			require.NotNil(t, info.ResponsesUsageInfo)
			require.NotNil(t, info.BuiltInTools["bing_web_search"])
			assert.Equal(t, 3, info.BuiltInTools["bing_web_search"].CallCount)
			assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
		})
	}
}
