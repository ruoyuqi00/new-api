package gemini

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiChatStreamToolCallsRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	oldStreamingTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldStreamingTimeout })
	info := &relaycommon.RelayInfo{
		IsStream: true, RelayFormat: types.RelayFormatOpenAI, DisablePing: true,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeGemini, UpstreamModelName: "gemini-test"},
	}
	const firstEvent = `{"candidates":[{"index":0,"content":{"role":"model","parts":[{"functionCall":{"id":"lookup-east","name":"lookup","args":{"reference":9007199254740993}},"thoughtSignature":"upstream-signature"},{"functionCall":{"id":"lookup-west","name":"lookup","args":{"reference":2}}}]}}]}`
	const lastEvent = `{"candidates":[{"index":0,"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"totalTokenCount":13}}`
	body := "data: " + firstEvent + "\n\ndata: " + lastEvent + "\n\ndata: [DONE]\n\n"
	usage, apiErr := GeminiChatStreamHandler(c, info, &http.Response{Body: io.NopCloser(strings.NewReader(body))})
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 13, usage.TotalTokens)

	var streamedCalls []gjson.Result
	var stopReason string
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		choice := gjson.Get(payload, "choices.0")
		if calls := choice.Get("delta.tool_calls").Array(); len(calls) > 0 {
			assert.Empty(t, choice.Get("finish_reason").Str)
			streamedCalls = append(streamedCalls, calls...)
		}
		if reason := choice.Get("finish_reason").Str; reason != "" {
			stopReason = reason
		}
	}
	require.Len(t, streamedCalls, 2)
	assert.Equal(t, "tool_calls", stopReason)
	assert.EqualValues(t, 0, streamedCalls[0].Get("index").Int())
	assert.EqualValues(t, 1, streamedCalls[1].Get("index").Int())
	assert.Equal(t, `{"reference":9007199254740993}`, streamedCalls[0].Get("function.arguments").Str)
	assert.Equal(t, "upstream-signature", streamedCalls[0].Get("extra_content.google.thought_signature").Str)
	assert.Empty(t, streamedCalls[1].Get("extra_content.google.thought_signature").Str)
	firstID, secondID := streamedCalls[0].Get("id").Str, streamedCalls[1].Get("id").Str
	require.NotEmpty(t, firstID)
	require.NotEmpty(t, secondID)
	require.NotEqual(t, firstID, secondID)

	replay, err := CovertOpenAI2Gemini(c, dto.GeneralOpenAIRequest{Messages: []dto.Message{
		{Role: "user", Content: "Run both lookups"},
		{Role: "assistant", ToolCalls: []byte("[" + streamedCalls[0].Raw + "," + streamedCalls[1].Raw + "]")},
		{Role: "tool", ToolCallId: firstID, Content: `{"reference":9007199254740993,"status":"east"}`},
		{Role: "tool", ToolCallId: secondID, Content: `{"status":"west"}`},
	}}, info)
	require.NoError(t, err)
	replayJSON, err := common.Marshal(replay)
	require.NoError(t, err)
	assert.Equal(t, "upstream-signature", gjson.GetBytes(replayJSON, "contents.1.parts.0.thoughtSignature").Str)
	assert.False(t, gjson.GetBytes(replayJSON, "contents.1.parts.1.thoughtSignature").Exists())
	assert.Equal(t, "9007199254740993", gjson.GetBytes(replayJSON, "contents.1.parts.0.functionCall.args.reference").Raw)
	assert.Equal(t, "9007199254740993", gjson.GetBytes(replayJSON, "contents.2.parts.0.functionResponse.response.reference").Raw)
	for i, id := range []string{"lookup-east", "lookup-west"} {
		part := gjson.GetBytes(replayJSON, "contents.1.parts").Array()[i]
		result := gjson.GetBytes(replayJSON, "contents.2.parts").Array()[i]
		assert.Equal(t, id, part.Get("functionCall.id").Str)
		assert.Equal(t, id, result.Get("functionResponse.id").Str)
	}
}

func TestGeminiNativeToolConfigAndHistoryRoundTrip(t *testing.T) {
	for _, style := range []struct{ name, request string }{
		{"camel case", `{"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["lookup"],"streamFunctionCallArguments":false}},"contents":[{"role":"model","parts":[{"functionCall":{"name":"lookup","id":"native-id","args":{"value":9007199254740993}},"thoughtSignature":"native-signature"}]},{"role":"user","parts":[{"functionResponse":{"id":"native-id","name":"lookup","response":{"ok":true}}}]}]}`},
		{"snake case", `{"tool_config":{"function_calling_config":{"mode":"ANY","allowed_function_names":["lookup"],"stream_function_call_arguments":false}},"contents":[{"role":"model","parts":[{"function_call":{"name":"lookup","id":"native-id","args":{"value":9007199254740993}},"thought_signature":"native-signature"}]},{"role":"user","parts":[{"function_response":{"id":"native-id","name":"lookup","response":{"ok":true}}}]}]}`},
	} {
		t.Run(style.name, func(t *testing.T) {
			var request dto.GeminiChatRequest
			require.NoError(t, common.UnmarshalJsonStr(style.request, &request))
			request.Tools = []byte(`[{"functionDeclarations":[{"name":"lookup"}]},{"googleSearch":{}},{"urlContext":{}}]`)
			converted, err := (&Adaptor{}).ConvertGeminiRequest(nil, nil, &request)
			require.NoError(t, err)
			wire, err := common.Marshal(converted)
			require.NoError(t, err)
			assert.Equal(t, "ANY", gjson.GetBytes(wire, "toolConfig.functionCallingConfig.mode").Str)
			assert.Equal(t, "lookup", gjson.GetBytes(wire, "toolConfig.functionCallingConfig.allowedFunctionNames.0").Str)
			assert.Equal(t, "false", gjson.GetBytes(wire, "toolConfig.functionCallingConfig.streamFunctionCallArguments").Raw)
			assert.JSONEq(t, string(request.Tools), gjson.GetBytes(wire, "tools").Raw)
			assert.Equal(t, "native-signature", gjson.GetBytes(wire, "contents.0.parts.0.thoughtSignature").Str)
			assert.Equal(t, "9007199254740993", gjson.GetBytes(wire, "contents.0.parts.0.functionCall.args.value").Raw)
			assert.Equal(t, "native-id", gjson.GetBytes(wire, "contents.1.parts.0.functionResponse.id").Str)
		})
	}
}

func TestGeminiChatToolPolicyAtUpstreamBoundary(t *testing.T) {
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType: constant.ChannelTypeGemini, UpstreamModelName: "gemini-test",
	}}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	var chat dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{
		"messages":[{"role":"user","content":"test"}],
		"tools":[{"type":"function","function":{"name":"googleSearch","parameters":{"type":"object"}}}],
		"extra_body":{"google":{"tools":[{"urlContext":{}},{"googleMaps":{}}]}}
	}`, &chat))
	converted, err := CovertOpenAI2Gemini(ctx, chat, info)
	require.NoError(t, err)
	assert.Equal(t, "googleSearch", gjson.GetBytes(converted.Tools, "0.functionDeclarations.0.name").Str)
	assert.True(t, gjson.GetBytes(converted.Tools, "1.urlContext").IsObject())
	assert.True(t, gjson.GetBytes(converted.Tools, "2.googleMaps").IsObject())
	data, err := common.Marshal(converted)
	require.NoError(t, err)
	// The final request must still be checked when a channel injects tools
	// after the original request was routed or uses body passthrough.
	for _, body := range [][]byte{data, []byte(`{"tools":[{"google_search":{}}]}`), []byte(`{"tools":[{"fileSearch":{"fileSearchStoreNames":["fileSearchStores/other"]}}]}`)} {
		reader, closer, err := relaycommon.NewOutboundJSONBody(body)
		require.NoError(t, err)
		_, err = (&Adaptor{}).DoRequest(ctx, info, reader)
		require.NoError(t, closer.Close())
		var apiErr *types.NewAPIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	}

	// A disk-backed payload is still replayable and complete after the policy
	// check, including when tools follow inline content.
	original := common.GetDiskCacheConfig()
	t.Cleanup(func() { common.SetDiskCacheConfig(original) })
	common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: true, ThresholdMB: 0, MaxSizeMB: 4, Path: t.TempDir()})
	chat.Messages[0].Content = strings.Repeat("a", 1<<20)
	converted, err = CovertOpenAI2Gemini(ctx, chat, info)
	require.NoError(t, err)
	data, err = common.Marshal(converted)
	require.NoError(t, err)
	storage, err := common.CreateBodyStorage(data)
	require.NoError(t, err)
	defer storage.Close()
	require.True(t, storage.IsDisk())
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire, readErr := io.ReadAll(r.Body)
		assert.NoError(t, readErr)
		assert.Equal(t, int64(len(data)), r.ContentLength)
		assert.Equal(t, data, wire)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	service.InitHttpClient()
	info.ChannelBaseUrl = upstream.URL
	info.ChannelOtherSettings.GeminiGoogleMaps = true
	response, err := (&Adaptor{}).DoRequest(ctx, info, common.NewReplayableBodyReader(storage))
	require.NoError(t, err)
	require.NoError(t, response.(*http.Response).Body.Close())
}

func TestNativeGeminiOutputEvidenceFollowsSuccessfulWrites(t *testing.T) {
	timeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = timeout })
	for _, test := range []struct {
		name, event    string
		sent, rejected bool
	}{
		{"answer", `{"candidates":[{"content":{"parts":[{"text":"done"}]}}]}`, true, false},
		{"thought", `{"candidates":[{"content":{"parts":[{"thought":true,"text":"thinking"}]}}]}`, false, false},
		{"tool", `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{}}}]}}]}`, true, false},
		{"partial tool", `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","willContinue":true}}]}}]}`, false, false},
		{"safety", `{"candidates":[{"finishReason":"SAFETY"}]}`, false, true},
		{"upstream error", `{"error":{"code":500}}`, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-example-c:streamGenerateContent", nil)
			info := &relaycommon.RelayInfo{IsStream: true, DisablePing: true, RelayFormat: types.RelayFormatGemini,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeGemini, UpstreamModelName: "gemini-example"}}
			info.SetEstimatePromptTokens(12)
			_, err := GeminiTextGenerationStreamHandler(c, info, &http.Response{Body: io.NopCloser(strings.NewReader("data: " + test.event + "\n\ndata: [DONE]\n\n"))})
			require.Nil(t, err)
			assert.Equal(t, test.sent, info.GeminiStreamOutputSent)
			assert.Equal(t, test.rejected, info.GeminiStreamRejected)
		})
	}
}
