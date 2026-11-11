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
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const metadataResponseFixture = `{"type":"message","id":"msg_original","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"normal answer"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":100,"cache_read_input_tokens":800,"cache_creation_input_tokens":20}}`

func TestClaudeRemovesProviderExtensionFieldsWithoutFailing(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, channelID := range []int{2623, 2695} {
		for _, stream := range []bool{false, true} {
			for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
				t.Run(fmt.Sprintf("%d/stream=%t/%s", channelID, stream, format), func(t *testing.T) {
					writer := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(writer)
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
					info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", RelayFormat: format, IsStream: stream, ShouldIncludeUsage: true,
						ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, UpstreamModelName: "claude-opus-5-5",
							ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true}}}
					body := strings.TrimSuffix(metadataResponseFixture, "}") + `,"kiro_thinking":{"trace":"PRIVATE_VENDOR_PAYLOAD"},"DeepSeek.trace":true,"metadata":{"region":"keep","nested":[{"\u006biro_flag":true,"stable":7}]}}`
					if stream {
						body = "data: {\"type\":\"message_start\",\"kiro_thinking\":true,\"message\":" + body + "}\n\n" +
							"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"normal answer\",\"kiro_thinking\":true}}\n\n" +
							"data: {\"type\":\"message_delta\",\"KIRO_THINKING\":null,\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":100}}\n\n" +
							"data: {\"type\":\"message_stop\"}\n\n"
					}
					response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
					var usage *dto.Usage
					var failure *types.NewAPIError
					if stream {
						usage, failure = ClaudeStreamHandler(c, response, info)
					} else {
						usage, failure = ClaudeHandler(c, response, info)
					}
					require.Nil(t, failure)
					require.NotNil(t, usage)
					input, output, cache := 2, 100, 800
					if channelID == 2695 {
						input, output, cache = 3, 120, 960
					}
					assert.Equal(t, input, usage.PromptTokens)
					assert.Equal(t, output, usage.CompletionTokens)
					assert.Equal(t, cache, usage.PromptTokensDetails.CachedTokens)
					actual := writer.Body.String()
					assert.Contains(t, actual, "normal answer")
					for _, marker := range []string{"kiro_thinking", "KIRO_THINKING", "DeepSeek.trace", "kiro_flag", `\u006biro_flag`, "PRIVATE_VENDOR_PAYLOAD"} {
						assert.NotContains(t, actual, marker)
					}
					if format == types.RelayFormatClaude {
						frame, path := actual, "metadata"
						if stream {
							frame, path = strings.TrimPrefix(strings.Split(actual, "\n")[1], "data: "), "message.metadata"
						}
						assert.Equal(t, "keep", gjson.Get(frame, path+".region").String())
						assert.EqualValues(t, 7, gjson.Get(frame, path+".nested.0.stable").Int())
					}
				})
			}
		}
	}
}

func TestClaudeRejectsProviderIdentifiersInMetadata(t *testing.T) {
	for _, test := range []struct{ path, value string }{
		{path: "model", value: "kiro-claude-opus-5-5"},
		{path: "model", value: "deepseek-v4.1-flash"},
		{path: "id", value: "msg_KIRO_internal"},
		{path: "stop_reason", value: "kiro_error"},
		{path: "usage.provider", value: "Kiro"},
		{path: "metadata.provider", value: "kiro"},
		{path: "metadata.routes.0", value: "kiro"},
	} {
		for _, format := range []types.RelayFormat{types.RelayFormatClaude, types.RelayFormatOpenAI} {
			t.Run(test.path+"/"+string(format), func(t *testing.T) {
				writer := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(writer)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", RelayFormat: format,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 14, UpstreamModelName: "claude-opus-5-5"}}
				body, err := sjson.Set(strings.TrimSuffix(metadataResponseFixture, "}")+`,"kiro_thinking":true}`, test.path, test.value)
				require.NoError(t, err)
				usage, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(body))}, info)
				require.NotNil(t, failure)
				assert.Equal(t, http.StatusBadGateway, failure.StatusCode)
				assert.Empty(t, writer.Body.String(), "invalid metadata must never be forwarded")
				assert.NotContains(t, strings.ToLower(failure.ToPublicOpenAIError("req_local").Message), "kiro")
				require.NotNil(t, usage, "authoritative usage must remain available for existing settlement rules")
				assert.Equal(t, 100, usage.CompletionTokens)
				assert.Equal(t, 800, usage.PromptTokensDetails.CachedTokens)
				assert.Equal(t, gjson.Get(body, "model").String(), info.ActualResponseModel, "retain the original declaration internally")
			})
		}
	}
}

func TestClaudeExtensionRemovalPreservesRawPayloadAndDuplicateFields(t *testing.T) {
	for _, test := range []struct {
		body, payload string
		stream        bool
	}{
		{body: `{"type":"message","model":"claude-opus-5-5","content":[{"type":"thinking","thinking":"Explain Kiro","signature":"signed-kiro-state"},{"type":"tool_use","id":"tool_kiro","name":"search","input":{"kiro_thinking":true}}]}`, payload: "content"},
		{body: `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tool_kiro","name":"search","input":{"kiro_thinking":true}}}`, payload: "content_block", stream: true},
		{body: `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"signed-kiro-state"}}`, payload: "delta", stream: true},
		{body: `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"kiro_thinking\":true}"}}`, payload: "delta", stream: true},
	} {
		t.Run(test.payload+"/"+test.body, func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, IsStream: test.stream,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2623}}
			responseInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
			body := strings.TrimSuffix(test.body, "}") + `,"kiro_thinking":true,"kiro_thinking":false,"metadata":{"keep":1e3,"keep":-0.0,"DeepSeek.trace":true}}`
			if test.stream {
				require.Nil(t, HandleStreamResponseData(c, info, responseInfo, body))
			} else {
				require.Nil(t, HandleClaudeResponseData(c, info, responseInfo, &http.Response{StatusCode: http.StatusOK}, []byte(body)))
			}
			actual := writer.Body.String()
			if test.stream {
				actual = strings.TrimPrefix(strings.Split(actual, "\n")[1], "data: ")
			}
			assert.Equal(t, gjson.Get(body, test.payload).Raw, gjson.Get(actual, test.payload).Raw)
			assert.False(t, gjson.Get(actual, "kiro_thinking").Exists(), "all duplicate vendor fields must be removed")
			assert.Contains(t, actual, `"metadata":{"keep":1e3,"keep":-0.0}`)
		})
	}
}

func TestClaudeStreamMetadataGuardPreservesUsageBeforeRejecting(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, terminal := range []string{
		`{"type":"message_start","message":{"id":"msg_kiro_internal","model":"claude-opus-5-5","usage":{"input_tokens":2,"output_tokens":1}}}`,
		`{"type":"message_delta","delta":{"stop_reason":"kiro_error"},"usage":{"output_tokens":100}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":100,"provider":"kiro"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn","provider":"kiro"},"usage":{"output_tokens":100}}`,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"normal answer","provider":"kiro"}}`,
		`{"type":"error","error":{"type":"kiro_error","message":"kiro private diagnostic"}}`,
	} {
		t.Run(terminal, func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", IsStream: true, RelayFormat: types.RelayFormatClaude,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 14, UpstreamModelName: "claude-opus-5-5"}}
			usage, failure := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader("data: " + terminal + "\n\n"))}, info)
			require.NotNil(t, failure)
			assert.Equal(t, http.StatusBadGateway, failure.StatusCode)
			assert.NotContains(t, strings.ToLower(writer.Body.String()), "kiro")
			assert.NotContains(t, strings.ToLower(failure.ToPublicClaudeError("req_local").Message), "kiro")
			require.NotNil(t, usage)
			if strings.Contains(terminal, `"output_tokens":100`) {
				assert.Equal(t, 100, usage.CompletionTokens)
				assert.True(t, info.StreamTerminalUsageSeen)
			}
		})
	}
}

func TestClaudeMetadataGuardLeavesContentAndSignedDataUnchanged(t *testing.T) {
	frames := []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tool_kiro","name":"search","input":{"query":"kiro"}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Explain Kiro"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"signed-kiro-state"}}`,
	}
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 14}}
	response := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	for _, frame := range frames {
		require.Nil(t, HandleStreamResponseData(c, info, response, frame))
		assert.Contains(t, writer.Body.String(), "data: "+frame+"\n\n")
	}
	body, err := sjson.Set(metadataResponseFixture, "content.0.text", "Explain Kiro")
	require.NoError(t, err)
	writer.Body.Reset()
	require.Nil(t, HandleClaudeResponseData(c, info, response, &http.Response{StatusCode: http.StatusOK}, []byte(body)))
	var original, actual map[string]any
	require.NoError(t, common.Unmarshal([]byte(body), &original))
	require.NoError(t, common.Unmarshal(writer.Body.Bytes(), &actual))
	assert.Equal(t, original, actual)
}

func TestClaudeMetadataGuardChecksEscapedValuesAndEmptyKeys(t *testing.T) {
	for _, body := range []string{
		strings.Replace(metadataResponseFixture, `"model":"claude-opus-5-5"`, `"model":"\u006biRo"`, 1),
		strings.TrimSuffix(metadataResponseFixture, "}") + `,"metadata":{"":"kiro"}}`,
		strings.TrimSuffix(metadataResponseFixture, "}") + `,"":"kiro"}`,
	} {
		writer := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(writer)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 14}}
		_, failure := ClaudeHandler(c, &http.Response{StatusCode: http.StatusOK,
			Body: io.NopCloser(strings.NewReader(body))}, info)
		require.NotNil(t, failure)
		assert.Empty(t, writer.Body.String())
	}
}

func TestClaudeConvertedStreamDoesNotExposeConfiguredProviderAlias(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", IsStream: true, ShouldIncludeUsage: true,
		RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 14, UpstreamModelName: "kiro-provider-alias"}}
	body := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_valid\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":2,\"output_tokens\":1}}}\n\n" +
		"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":100}}\n\n" +
		"data: {\"type\":\"message_stop\"}\n\n"
	usage, failure := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, info)
	require.Nil(t, failure)
	require.NotNil(t, usage)
	assert.Equal(t, 100, usage.CompletionTokens)
	assert.NotContains(t, strings.ToLower(writer.Body.String()), "kiro")
	assert.Contains(t, writer.Body.String(), `"model":"claude-opus-5-5"`)
}
