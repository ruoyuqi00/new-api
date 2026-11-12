package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeChatBillsOnlyConfiguredActualToolsJSON(t *testing.T) {
	previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"lookup":2,"edit":3}`))
	for _, test := range []struct {
		name, message, finish string
		want                  map[string]int
	}{
		{"function and duplicate id", `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}},{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}`, "tool_calls", map[string]int{"lookup": 1}},
		{"custom", `{"tool_calls":[{"id":"call_2","type":"custom","custom":{"name":"edit","input":"patch"}}]}`, "tool_calls", map[string]int{"edit": 1}},
		{"legacy function", `{"function_call":{"name":"lookup","arguments":"{}"}}`, "function_call", map[string]int{"lookup": 1}},
		{"free local and reserved names", `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"shell","arguments":"{}"}},{"id":"call_2","type":"function","function":{"name":"web_search","arguments":"{}"}},{"id":"call_3","type":"custom","custom":{"name":"tool_search","input":"x"}}]}`, "tool_calls", nil},
		{"incomplete function", `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{"}}]}`, "length", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := clientResponseTestContext()
			info := mappedClientResponseInfo()
			info.RelayMode, info.OriginModelName = relayconstant.RelayModeChatCompletions, "gpt-test"
			body := fmt.Sprintf(`{"id":"chat_1","model":"upstream-model","choices":[{"index":0,"message":%s,"finish_reason":%q}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`, test.message, test.finish)
			_, relayErr := OpenaiHandler(c, info, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, relayErr)
			if len(test.want) == 0 {
				if info.ResponsesUsageInfo != nil {
					assert.Empty(t, info.BuiltInTools)
				}
				return
			}
			require.NotNil(t, info.ResponsesUsageInfo)
			for name, count := range test.want {
				require.NotNil(t, info.BuiltInTools[name])
				assert.Equal(t, count, info.BuiltInTools[name].CallCount)
			}
		})
	}
}

func TestNativeChatStreamReconstructsPricedToolNamesBeforeCounting(t *testing.T) {
	previous, err := common.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"lookup":2,"edit":3,"look":5}`))
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, test := range []struct {
		name   string
		frames []string
		want   map[string]int
	}{
		{"fragmented names and duplicate call id", []string{
			`{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"look","arguments":"{"}}]}}`,
			`{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"up","arguments":"}"}},{"index":1,"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}}`,
			`{"index":0,"delta":{},"finish_reason":"tool_calls"}`,
		}, map[string]int{"lookup": 1}},
		{"custom fragmented name", []string{
			`{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_edit","type":"custom","custom":{"name":"ed","input":"a"}}]}}`,
			`{"index":0,"delta":{"tool_calls":[{"index":0,"custom":{"name":"it","input":"b"}}]},"finish_reason":"tool_calls"}`,
		}, map[string]int{"edit": 1}},
		{"legacy fragmented function", []string{
			`{"index":0,"delta":{"function_call":{"name":"look","arguments":"{"}}}`,
			`{"index":0,"delta":{"function_call":{"name":"up","arguments":"}"}},"finish_reason":"function_call"}`,
		}, map[string]int{"lookup": 1}},
		{"free and reserved", []string{
			`{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"shell","arguments":"{}"}},{"index":1,"id":"call_2","type":"function","function":{"name":"web_search","arguments":"{}"}}]},"finish_reason":"tool_calls"}`,
		}, nil},
		{"truncated call", []string{
			`{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{"}}]},"finish_reason":"length"}`,
		}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := clientResponseTestContext()
			info := mappedClientResponseInfo()
			info.RelayMode, info.OriginModelName, info.IsStream, info.DisablePing = relayconstant.RelayModeChatCompletions, "gpt-test", true, true
			var body strings.Builder
			for _, choice := range test.frames {
				fmt.Fprintf(&body, "data: {\"id\":\"chat_1\",\"model\":\"upstream-model\",\"choices\":[%s]}\n\n", choice)
			}
			body.WriteString("data: {\"id\":\"chat_1\",\"choices\":[],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1,\"total_tokens\":3}}\n\ndata: [DONE]\n\n")
			_, relayErr := OaiStreamHandler(c, info, &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body.String()))})
			require.Nil(t, relayErr)
			if len(test.want) == 0 {
				if info.ResponsesUsageInfo != nil {
					assert.Empty(t, info.BuiltInTools)
				}
				return
			}
			require.NotNil(t, info.ResponsesUsageInfo)
			assert.Len(t, info.BuiltInTools, len(test.want))
			for name, count := range test.want {
				require.NotNil(t, info.BuiltInTools[name], name)
				assert.Equal(t, count, info.BuiltInTools[name].CallCount, name)
			}
		})
	}
}
