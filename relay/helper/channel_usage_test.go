package helper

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
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChannelUsageResponseRoundingAndCacheSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		io, cache  float64
		want       map[string]int64
	}{
		{"decimal ceiling", `{"usage":{"prompt_tokens":100,"completion_tokens":1,"total_tokens":101}}`, 1.1, 1,
			map[string]int64{"usage.prompt_tokens": 110, "usage.completion_tokens": 2, "usage.total_tokens": 112}},
		{"cache independent and inclusive", `{"usage":{"prompt_tokens":10,"completion_tokens":3,"total_tokens":13,"prompt_tokens_details":{"cached_tokens":3,"cache_write_tokens":2,"cached_creation_tokens":2}}}`, 1.5, 2,
			map[string]int64{"usage.prompt_tokens": 18, "usage.completion_tokens": 5, "usage.total_tokens": 23, "usage.prompt_tokens_details.cached_tokens": 6, "usage.prompt_tokens_details.cache_write_tokens": 4}},
		{"Gemini tool and reasoning components", `{"usageMetadata":{"promptTokenCount":9,"toolUsePromptTokenCount":1,"candidatesTokenCount":2,"thoughtsTokenCount":1,"cachedContentTokenCount":3,"totalTokenCount":13}}`, 1.5, 2,
			map[string]int64{"usageMetadata.promptTokenCount": 15, "usageMetadata.toolUsePromptTokenCount": 2, "usageMetadata.candidatesTokenCount": 3, "usageMetadata.thoughtsTokenCount": 2, "usageMetadata.totalTokenCount": 22}},
		{"large configured factor remains authoritative", `{"usage":{"input_tokens":200000,"output_tokens":10,"total_tokens":200010}}`, 100, 1,
			map[string]int64{"usage.input_tokens": 20000000, "usage.output_tokens": 1000, "usage.total_tokens": 20001000}},
		{"Gemini input only without total", `{"usageMetadata":{"promptTokenCount":100}}`, 1.5, 1,
			map[string]int64{"usageMetadata.promptTokenCount": 150, "usageMetadata.totalTokenCount": 150}},
		{"Gemini explicit components override inconsistent total", `{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":5,"thoughtsTokenCount":2,"totalTokenCount":1000}}`, 1.5, 1,
			map[string]int64{"usageMetadata.promptTokenCount": 150, "usageMetadata.candidatesTokenCount": 8, "usageMetadata.thoughtsTokenCount": 3, "usageMetadata.totalTokenCount": 161}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 42, ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: &tc.io, ClaudeCacheTokenMultiplier: &tc.cache}}}
			resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}, "Content-Length": []string{"1"}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			AdjustChannelUsageResponse(c, info, resp)
			AdjustChannelUsageResponse(c, info, resp)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			for path, want := range tc.want {
				assert.Equal(t, want, gjson.GetBytes(body, path).Int(), path)
			}
			assert.Empty(t, resp.Header.Get("Content-Length"))
			for name := range resp.Header {
				assert.NotContains(t, strings.ToLower(name), "multiplier")
			}
			if tc.io == 100 {
				usage := &dto.Usage{PromptTokens: 20000000, CompletionTokens: 1000, TotalTokens: 20001000}
				assert.False(t, service.ValidGPTTextUsage(usage))
				assert.True(t, service.ValidGPTTextUsage(usage, info))
			}
		})
	}
}

func TestChannelUsageStreamScalesFreshCumulativeReports(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	factor := 1.5
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 42, ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: &factor}}}
	usage := `{"usage":{"prompt_tokens":10,"completion_tokens":3,"total_tokens":13}}`
	resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(": keepalive\n\nevent: chunk\ndata: " + usage + "\n\ndata: " + usage + "\n\ndata: [DONE]\n\n"))}
	AdjustChannelUsageResponse(c, info, resp)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(body), `"prompt_tokens":15`))
	assert.Equal(t, 2, strings.Count(string(body), `"completion_tokens":5`))
	assert.Contains(t, string(body), ": keepalive\n\nevent: chunk\n")
	assert.Contains(t, string(body), "data: [DONE]\n\n")
	audit, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
	require.True(t, ok)
	assert.EqualValues(t, 10, audit["upstream"].(map[string]any)["usage"].(map[string]int64)["prompt_tokens"])
}

func TestChannelUsageLeavesClaudeExclusiveAndMissingUsageToExistingHandlers(t *testing.T) {
	for _, body := range []string{`{"usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":200}}`, `{"choices":[{"message":{"content":"answer"}}]}`} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		factor := 2.0
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: &factor}}}
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
		AdjustChannelUsageResponse(c, info, resp)
		actual, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, body, string(actual))
		_, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
		assert.False(t, ok)
	}
}

func TestChannelUsageRejectsInvalidCountsBeforeScaling(t *testing.T) {
	for _, body := range []string{`{"usage":{"prompt_tokens":-1,"completion_tokens":1,"total_tokens":0}}`, `{"usage":{"prompt_tokens":10000001,"completion_tokens":1,"total_tokens":10000002}}`, `{"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2,"prompt_tokens_details":{"cached_tokens":2}}}`} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		factor := 100.0
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: &factor}}}
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
		AdjustChannelUsageResponse(c, info, resp)
		_, err := io.ReadAll(resp.Body)
		require.Error(t, err)
		assert.Zero(t, info.UsageAdjustmentMaxTokens)
	}
}

func TestSeparateReasoningNormalizationIsLimitedToXAI(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		channel    int
		want       string
	}{
		{"OpenAI contradictory total stays untrusted", `{"usage":{"prompt_tokens":32,"completion_tokens":9,"total_tokens":135,"completion_tokens_details":{"reasoning_tokens":94}}}`, constant.ChannelTypeOpenAI, ""},
		{"xAI unexplained total stays untrusted", `{"usage":{"prompt_tokens":32,"completion_tokens":9,"total_tokens":136,"completion_tokens_details":{"reasoning_tokens":94}}}`, constant.ChannelTypeXai, ""},
		{"xAI Responses separate reasoning", `{"response":{"usage":{"input_tokens":32,"output_tokens":9,"total_tokens":135,"output_tokens_details":{"reasoning_tokens":94}}}}`, constant.ChannelTypeXai, "response.usage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			factor := 1.5
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: tc.channel, ChannelSetting: dto.ChannelSettings{ClaudeInputOutputTokenMultiplier: &factor}}}
			response := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}
			AdjustChannelUsageResponse(ctx, info, response)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			if tc.want == "" {
				assert.JSONEq(t, tc.body, string(body))
				return
			}
			assert.EqualValues(t, 48, gjson.GetBytes(body, tc.want+".input_tokens").Int())
			assert.EqualValues(t, 155, gjson.GetBytes(body, tc.want+".output_tokens").Int())
			assert.EqualValues(t, 203, gjson.GetBytes(body, tc.want+".total_tokens").Int())
			assert.EqualValues(t, 141, gjson.GetBytes(body, tc.want+".output_tokens_details.reasoning_tokens").Int())
		})
	}
}
