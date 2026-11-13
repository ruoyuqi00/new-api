package claude

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeServerToolUsageCountsJSONAndSSEWithoutMultiplyingCalls(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	const toolUsage = `{"web_search_requests":2,"web_fetch_requests":3,"code_execution_requests":1,"tool_search_requests":4}`
	for _, stream := range []bool{false, true} {
		for _, channelID := range []int{2695, 2694} {
			t.Run(fmt.Sprintf("stream=%t/channel=%d", stream, channelID), func(t *testing.T) {
				writer := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(writer)
				c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
				info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude, IsStream: stream,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true, ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
				usageJSON := `{"input_tokens":10,"output_tokens":5,"server_tool_use":` + toolUsage + `}`
				body := `{"type":"message","id":"msg_test","model":"claude-test","role":"assistant","content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":` + usageJSON + `}`
				if stream {
					body = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-test\",\"usage\":" + usageJSON + "}}\n\n" +
						"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":" + usageJSON + "}\n\n" +
						"data: {\"type\":\"message_stop\"}\n\n"
				}
				resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
				var relayErr *types.NewAPIError
				if stream {
					_, relayErr = ClaudeStreamHandler(c, resp, info)
				} else {
					_, relayErr = ClaudeHandler(c, resp, info)
				}
				require.Nil(t, relayErr)
				require.NotNil(t, info.ResponsesUsageInfo)
				for name, want := range map[string]int{"web_search": 2, "web_fetch": 3, "code_execution": 1, "tool_search": 4} {
					require.NotNil(t, info.BuiltInTools[name], name)
					assert.Equal(t, want, info.BuiltInTools[name].CallCount, name)
				}
				assert.Zero(t, c.GetInt("claude_web_search_requests"), "legacy context must not double bill the unified counters")
				if !stream {
					assert.JSONEq(t, toolUsage, gjson.Get(writer.Body.String(), "usage.server_tool_use").Raw)
				}
			})
		}
	}
}

func TestClaudeCumulativeToolUsageZeroOverridesStartAndOmittedCountersStay(t *testing.T) {
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test"}}
	responseInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	start := `{"type":"message_start","message":{"id":"msg_test","model":"claude-test","usage":{"input_tokens":5,"output_tokens":0,"server_tool_use":{"web_search_requests":2,"web_fetch_requests":3}}}}`
	delta := `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2,"server_tool_use":{"web_search_requests":0}}}`
	require.Nil(t, HandleStreamResponseData(c, info, responseInfo, start))
	require.Nil(t, HandleStreamResponseData(c, info, responseInfo, delta))
	require.NotNil(t, info.BuiltInTools["web_search"])
	assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
	assert.Equal(t, 3, info.BuiltInTools["web_fetch"].CallCount)
	assert.NotContains(t, info.BuiltInTools, "code_execution")
}

func TestPricedClaudeClientToolBillsOnlyAfterCompleteInputAndBlockStop(t *testing.T) {
	previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"lookup":2}`))
	for _, test := range []struct {
		name, partial, stopReason string
		stop                      bool
		want                      bool
	}{
		{"completed", `{"q":"x"}`, "tool_use", true, true},
		{"truncated before block stop", `{"q":"x"}`, "tool_use", false, false},
		{"invalid partial input", `{`, "tool_use", true, false},
		{"completed block then token limit", `{"q":"x"}`, "max_tokens", true, false},
		{"completed block then refusal", `{"q":"x"}`, "refusal", true, false},
		{"no final stop reason", `{"q":"x"}`, "", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test"}}
			responseInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
			require.Nil(t, HandleStreamResponseData(c, info, responseInfo, `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call_1","name":"lookup","input":{}}}`))
			if info.ResponsesUsageInfo != nil {
				assert.Nil(t, info.BuiltInTools["lookup"], "a started call is not yet executable")
			}
			partialJSON, err := common.Marshal(test.partial)
			require.NoError(t, err)
			require.Nil(t, HandleStreamResponseData(c, info, responseInfo, `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":`+string(partialJSON)+`}}`))
			if test.stop {
				require.Nil(t, HandleStreamResponseData(c, info, responseInfo, `{"type":"content_block_stop","index":0}`))
			}
			if test.stopReason != "" {
				require.Nil(t, HandleStreamResponseData(c, info, responseInfo, fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":2}}`, test.stopReason)))
			}
			require.Nil(t, HandleStreamResponseData(c, info, responseInfo, `{"type":"message_stop"}`))
			if test.want {
				require.NotNil(t, info.ResponsesUsageInfo)
				require.NotNil(t, info.BuiltInTools["lookup"])
				assert.Equal(t, 1, info.BuiltInTools["lookup"].CallCount)
			} else if info.ResponsesUsageInfo != nil {
				assert.Nil(t, info.BuiltInTools["lookup"])
			}
		})
	}
}

func TestClaudeCompletedHostedResultsFallbackAndReportedZeroJSONAndSSE(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, stream := range []bool{false, true} {
		for _, reportedZero := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/zero=%t", stream, reportedZero), func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
				info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude, IsStream: stream, DisablePing: true,
					ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test", ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true, ClaudeCacheTokenMultiplier: common.GetPointer(1.2)}}}
				search := `{"type":"web_search_tool_result","tool_use_id":"srv_search","content":[]}`
				fetch := `{"type":"web_fetch_tool_result","tool_use_id":"srv_fetch","content":{"type":"web_fetch_result","url":"https://example.invalid"}}`
				failure := `{"type":"web_search_tool_result","tool_use_id":"srv_error","content":{"type":"web_search_tool_result_error","error_code":"unavailable"}}`
				searchTools := `{"type":"tool_search_tool_result","tool_use_id":"srv_tools","content":{"type":"tool_search_tool_search_result","tool_references":[]}}`
				searchToolArray := `{"type":"tool_search_tool_result","tool_use_id":"srv_tools_array","content":[{"type":"tool_reference","tool_name":"lookup"}]}`
				searchToolEmpty := `{"type":"tool_search_tool_result","tool_use_id":"srv_tools_empty","content":[]}`
				searchToolError := `{"type":"tool_search_tool_result","tool_use_id":"srv_tools_error","content":{"type":"tool_search_tool_result_error","error_code":"unavailable"}}`
				code := `{"type":"code_execution_tool_result","tool_use_id":"srv_code","content":{"type":"code_execution_result","stdout":"done","stderr":"","return_code":0,"content":[]}}`
				bash := `{"type":"bash_code_execution_tool_result","tool_use_id":"srv_bash","content":{"type":"bash_code_execution_result","stdout":"done","stderr":"","return_code":0,"content":[]}}`
				editor := `{"type":"text_editor_code_execution_tool_result","tool_use_id":"srv_editor","content":{"type":"text_editor_code_execution_create_result","is_file_update":false}}`
				codeError := `{"type":"bash_code_execution_tool_result","tool_use_id":"srv_code_error","content":{"type":"bash_code_execution_tool_result_error","error_code":"unavailable"}}`
				blocks := []string{search, fetch, search, failure, searchTools, searchToolArray, searchToolEmpty, searchToolError, code, bash, editor, codeError}
				usageJSON := `{"input_tokens":2,"output_tokens":1}`
				if reportedZero {
					usageJSON = `{"input_tokens":2,"output_tokens":1,"server_tool_use":{"web_search_requests":0,"web_fetch_requests":0,"tool_search_requests":0,"code_execution_requests":0}}`
				}
				body := `{"type":"message","id":"msg_test","model":"claude-test","role":"assistant","content":[` + strings.Join(blocks, ",") + `],"stop_reason":"max_tokens","usage":` + usageJSON + `}`
				if stream {
					var streamBody strings.Builder
					streamBody.WriteString("data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_test\",\"model\":\"claude-test\",\"usage\":{\"input_tokens\":2,\"output_tokens\":0}}}\n\n")
					for index, block := range blocks {
						fmt.Fprintf(&streamBody, "data: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":%s}\n\ndata: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", index, block, index)
					}
					streamBody.WriteString("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":" + usageJSON + "}\n\ndata: {\"type\":\"message_stop\"}\n\n")
					body = streamBody.String()
				}
				response := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
				var relayErr *types.NewAPIError
				if stream {
					_, relayErr = ClaudeStreamHandler(c, response, info)
				} else {
					_, relayErr = ClaudeHandler(c, response, info)
				}
				require.Nil(t, relayErr)
				require.NotNil(t, info.ResponsesUsageInfo)
				for name, want := range map[string]int{"web_search": 1, "web_fetch": 1, "tool_search": 3, "code_execution": 3} {
					if reportedZero {
						want = 0
					}
					require.NotNil(t, info.BuiltInTools[name])
					assert.Equal(t, want, info.BuiltInTools[name].CallCount, name)
				}
			})
		}
	}
}

func TestClaudeClientToolsRespectFinalStopReasonJSON(t *testing.T) {
	previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"lookup":2}`))
	for _, reason := range []string{"tool_use", "max_tokens", "refusal"} {
		t.Run(reason, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "claude-test", RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-test"}}
			body := fmt.Sprintf(`{"type":"message","id":"msg_test","model":"claude-test","role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{}}],"stop_reason":%q,"usage":{"input_tokens":2,"output_tokens":1}}`, reason)
			_, relayErr := ClaudeHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, info)
			require.Nil(t, relayErr)
			if reason == "tool_use" {
				require.NotNil(t, info.ResponsesUsageInfo)
				require.NotNil(t, info.BuiltInTools["lookup"])
				assert.Equal(t, 1, info.BuiltInTools["lookup"].CallCount)
			} else if info.ResponsesUsageInfo != nil {
				assert.Nil(t, info.BuiltInTools["lookup"])
			}
		})
	}
}
