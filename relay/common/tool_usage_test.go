package common

import (
	"net/http/httptest"
	"testing"

	projectcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestActualHostedToolCallsDoNotRequireClientDeclarations(t *testing.T) {
	info := &RelayInfo{}
	assert.True(t, info.RecordResponsesBuiltInToolCall(dto.BuildInCallWebSearchCall, "ws_1"))
	require.NotNil(t, info.ResponsesUsageInfo)
	require.NotNil(t, info.BuiltInTools[dto.BuildInToolWebSearch])
	assert.Equal(t, 1, info.BuiltInTools[dto.BuildInToolWebSearch].CallCount)
	assert.False(t, info.RecordResponsesBuiltInToolCall(dto.BuildInCallWebSearchCall, "ws_1"))
	assert.True(t, info.RecordResponsesBuiltInToolCall(dto.BuildInCallWebSearchCall, "ws_2"))
	assert.Equal(t, 2, info.BuiltInTools[dto.BuildInToolWebSearch].CallCount)
	assert.True(t, info.RecordResponsesBuiltInToolCall(dto.BuildInCallFileSearchCall, "fs_1"))
	assert.Equal(t, 1, info.BuiltInTools[dto.BuildInToolFileSearch].CallCount)
}

func TestReportedToolCountsReplaceObservedCallsIncludingZero(t *testing.T) {
	info := &RelayInfo{}
	require.True(t, info.RecordResponsesBuiltInToolCall("web_search_call", "ws_1"))
	info.SetBillableToolCount("web_search", 0)
	assert.False(t, info.RecordResponsesBuiltInToolCall("web_search_call", "ws_2"))
	assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
	info.SetBillableToolCount("web_search", -1)
	assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
	info.SetBillableToolCount("web_search", 3)
	assert.Equal(t, 3, info.BuiltInTools["web_search"].CallCount)
	info.SetBillableToolCount("web_search", 20_000)
	assert.Equal(t, MaxBillableToolCallCount, info.BuiltInTools["web_search"].CallCount)
	info.VendorToolUsage = func([]byte) map[string]int { return map[string]int{"web_search": 0, "file_search": 2} }
	info.ApplyVendorToolUsage([]byte(`{}`))
	assert.Zero(t, info.BuiltInTools["web_search"].CallCount)
	assert.Equal(t, 2, info.BuiltInTools["file_search"].CallCount)
}

func TestOnlyExplicitlyPricedClientToolsAreBilledAndHostedNamesAreReserved(t *testing.T) {
	previous, err := projectcommon.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{"lookup:gpt-test*":2,"custom_edit":1}`))
	info := &RelayInfo{OriginModelName: "gpt-other"}
	for _, name := range []string{"web_search", "web_search_preview", "file_search", "tool_search", "web_fetch", "code_execution", "image_generation", "shell", "apply_patch"} {
		assert.False(t, info.RecordToolCall("function_call", name, "call_"+name), name)
	}
	assert.False(t, info.RecordToolCall("function_call", "lookup", "unmatched_model"))
	info.OriginModelName = "gpt-test-1"
	assert.True(t, info.RecordToolCall("function_call", "lookup", "call_1"))
	assert.False(t, info.RecordToolCall("function_call", "lookup", "call_1"))
	assert.True(t, info.RecordToolCall("custom_tool_call", "custom_edit", "call_2"))
	assert.Equal(t, 1, info.BuiltInTools["lookup"].CallCount)
	assert.Equal(t, 1, info.BuiltInTools["custom_edit"].CallCount)
}

func TestBillableToolCountParsingDoesNotTurnMalformedUsageIntoZero(t *testing.T) {
	for _, test := range []struct {
		value string
		want  int
		valid bool
	}{
		{"0", 0, true}, {"3", 3, true}, {"1e10", MaxBillableToolCallCount, true},
		{"null", 0, false}, {`"0"`, 0, false}, {"-1", 0, false}, {"0.5", 0, false}, {"true", 0, false}, {"{}", 0, false},
	} {
		t.Run(test.value, func(t *testing.T) {
			count, valid := ParseBillableToolCount(gjson.Parse(test.value))
			assert.Equal(t, test.want, count)
			assert.Equal(t, test.valid, valid)
		})
	}
}

func TestRetryDiscardsPreviousAttemptToolCounts(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	info := &RelayInfo{ResponsesUsageInfo: &ResponsesUsageInfo{BuiltInTools: map[string]*BuildInToolInfo{
		dto.BuildInToolWebSearchPreview: {ToolName: dto.BuildInToolWebSearchPreview, Declared: true, CallCount: 3, SearchContextSize: "low", ExecutedCallIDs: map[string]struct{}{"ws_1": {}}},
	}}}
	info.VendorToolUsage = func([]byte) map[string]int { return map[string]int{"web_search_preview": 8} }
	info.WebSearchBillingKey, info.WebFetchBillingKey = "previous_search", "previous_fetch"
	info.InitChannelMeta(c)
	assert.Nil(t, info.VendorToolUsage)
	assert.Empty(t, info.WebSearchBillingKey)
	assert.Empty(t, info.WebFetchBillingKey)
	assert.Zero(t, info.BuiltInTools[dto.BuildInToolWebSearchPreview].CallCount)
	assert.Equal(t, "low", info.BuiltInTools[dto.BuildInToolWebSearchPreview].SearchContextSize)
	assert.True(t, info.RecordResponsesBuiltInToolCall(dto.BuildInCallWebSearchCall, "ws_1"))
	assert.Equal(t, 1, info.BuiltInTools[dto.BuildInToolWebSearchPreview].CallCount)
}

func TestRetryRemovesVendorKeysAndKeepsRequestedPreviewPricing(t *testing.T) {
	previous, err := projectcommon.Marshal(operation_setting.GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, operation_setting.LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, operation_setting.LoadToolPricesFromJSONString(`{}`))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	request := &dto.OpenAIResponsesRequest{Model: "gpt-4o", Tools: []byte(`[{"type":"web_search_preview"}]`)}
	info := GenRelayInfoResponses(c, request)
	info.OriginModelName = "gpt-4o"
	info.SetBillableToolCount("web_search", 0)
	info.SetBillableToolCount("web_search_preview", 0)
	info.SetBillableToolCount("bing_web_search", 0)
	info.InitChannelMeta(c)
	assert.NotContains(t, info.BuiltInTools, "web_search")
	assert.NotContains(t, info.BuiltInTools, "bing_web_search")
	require.True(t, info.RecordResponsesBuiltInToolCall("web_search_call", "ws_retry"))
	assert.Equal(t, 1, info.BuiltInTools["web_search_preview"].CallCount)
	assert.Equal(t, 25.0, operation_setting.GetToolPriceForModel(info.BuiltInTools["web_search_preview"].ToolName, info.OriginModelName))
}

func TestOnlyFinishedResponsesOutputsBecomeToolCounts(t *testing.T) {
	for _, status := range []string{"", "completed", "in_progress", "searching", "incomplete", "failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			info := &RelayInfo{}
			billed := info.RecordResponsesToolOutput(&dto.ResponsesOutput{Type: "web_search_call", ID: "ws_1", Status: status})
			assert.Equal(t, status == "" || status == "completed", billed)
		})
	}
}

func TestCodeInterpreterCountsDistinctAllocatedContainersOnEnabledChannel(t *testing.T) {
	info := &RelayInfo{ChannelMeta: &ChannelMeta{}}
	first := &dto.ResponsesOutput{Type: "code_interpreter_call", ID: "call_1", ContainerID: "cntr_1", Status: "completed"}
	assert.False(t, info.RecordResponsesToolOutput(first))
	info.ChannelOtherSettings.ResponsesHostedTools = []string{"code_interpreter"}
	assert.True(t, info.RecordResponsesToolOutput(first))
	assert.False(t, info.RecordResponsesToolOutput(&dto.ResponsesOutput{Type: "code_interpreter_call", ID: "call_2", ContainerID: "cntr_1", Status: "completed"}))
	assert.True(t, info.RecordResponsesToolOutput(&dto.ResponsesOutput{Type: "code_interpreter_call", ID: "call_3", ContainerID: "cntr_2", Status: "failed"}))
	assert.False(t, info.RecordResponsesToolOutput(&dto.ResponsesOutput{Type: "code_interpreter_call", ID: "call_4"}))
	assert.Equal(t, 2, info.BuiltInTools[dto.BuildInToolCodeInterpreter].CallCount)
}
