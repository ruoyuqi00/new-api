package xai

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
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestXAIConfiguredMultipliersIncludeSeparateReasoningInReturnedAndSettledUsage(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	for _, tc := range []struct {
		name, rawUsage string
		io, cache      float64
		input, output  int
		read, write    int
		reasoning      int
	}{
		{"official separate reasoning", `{"prompt_tokens":32,"completion_tokens":9,"total_tokens":135,"prompt_tokens_details":{"cached_tokens":6},"completion_tokens_details":{"reasoning_tokens":94}}`, 1.5, 2, 51, 155, 12, 0, 141},
		{"already inclusive reasoning", `{"prompt_tokens":32,"completion_tokens":103,"total_tokens":135,"prompt_tokens_details":{"cached_tokens":6},"completion_tokens_details":{"reasoning_tokens":94}}`, 1.5, 2, 51, 155, 12, 0, 141},
		{"independent cache writes", `{"prompt_tokens":100,"completion_tokens":10,"total_tokens":130,"prompt_tokens_details":{"cached_tokens":30,"cache_write_tokens":20},"completion_tokens_details":{"reasoning_tokens":20}}`, 1.5, 2, 175, 45, 60, 40, 30},
		{"large configured factor", `{"prompt_tokens":200000,"completion_tokens":10,"total_tokens":200030,"completion_tokens_details":{"reasoning_tokens":20}}`, 100, 1, 20000000, 3000, 0, 0, 2000},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				writer := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(writer)
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				info := &relaycommon.RelayInfo{OriginModelName: "grok-test", RelayMode: relayconstant.RelayModeChatCompletions,
					RelayFormat: types.RelayFormatOpenAI, IsStream: stream, DisablePing: true,
					ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeXai, UpstreamModelName: "grok-test",
						ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: common.GetPointer(tc.io), ClaudeCacheTokenMultiplier: common.GetPointer(tc.cache)}}}
				body := `{"id":"chat_test","model":"grok-test","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + tc.rawUsage + `}`
				contentType := "application/json"
				if stream {
					contentType = "text/event-stream"
					body = "data: {\"id\":\"chat_test\",\"model\":\"grok-test\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":" + tc.rawUsage + "}\n\ndata: [DONE]\n\n"
				}
				response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}
				helper.AdjustChannelUsageResponse(ctx, info, response)
				var usage *dto.Usage
				var failure *types.NewAPIError
				if stream {
					usage, failure = xAIStreamHandler(ctx, info, response)
				} else {
					usage, failure = xAIHandler(ctx, info, response)
				}
				require.Nil(t, failure)
				require.NotNil(t, usage)
				assert.Equal(t, tc.input, usage.PromptTokens)
				assert.Equal(t, tc.output, usage.CompletionTokens)
				assert.Equal(t, tc.input+tc.output, usage.TotalTokens)
				assert.Equal(t, tc.read, usage.PromptTokensDetails.CachedTokens)
				assert.Equal(t, tc.write, usage.PromptTokensDetails.CacheCreationTokensTotal())
				assert.Equal(t, tc.reasoning, usage.CompletionTokenDetails.ReasoningTokens)
				var returned gjson.Result
				if stream {
					for _, line := range strings.Split(writer.Body.String(), "\n") {
						frame := strings.TrimPrefix(line, "data: ")
						if gjson.Get(frame, "usage").IsObject() {
							returned = gjson.Get(frame, "usage")
						}
					}
				} else {
					returned = gjson.Get(writer.Body.String(), "usage")
				}
				require.True(t, returned.IsObject())
				assert.EqualValues(t, tc.input, returned.Get("prompt_tokens").Int())
				assert.EqualValues(t, tc.output, returned.Get("completion_tokens").Int())
				assert.EqualValues(t, tc.input+tc.output, returned.Get("total_tokens").Int())
				assert.EqualValues(t, tc.read, returned.Get("prompt_tokens_details.cached_tokens").Int())
				assert.EqualValues(t, tc.reasoning, returned.Get("completion_tokens_details.reasoning_tokens").Int())
				assert.Empty(t, writer.Header().Get("X-Billable-Token-Multiplier"))
			})
		}
	}
}
