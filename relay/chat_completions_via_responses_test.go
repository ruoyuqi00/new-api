package relay

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	openaichannel "github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsResponsesEventStreamContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		want        bool
	}{
		{name: "plain", contentType: "text/event-stream", want: true},
		{name: "mixed case with charset", contentType: "Text/Event-Stream; charset=utf-8", want: true},
		{name: "json", contentType: "application/json", want: false},
		{name: "empty", contentType: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isResponsesEventStreamContentType(tt.contentType))
		})
	}
}

func TestChatCompletionsViaResponsesAppliesChannelOutputLimitPolicy(t *testing.T) {
	service.InitHttpClient()
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name        string
		ignoreLimit bool
		wantLimit   bool
	}{
		{name: "preserves client limit by default", wantLimit: true},
		{name: "removes client limit when enabled", ignoreLimit: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstreamBody := make(chan map[string]any, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				require.NoError(t, common.DecodeJson(r.Body, &body))
				upstreamBody <- body
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"fixture complete","type":"invalid_request_error"}}`))
			}))
			t.Cleanup(server.Close)

			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			maxCompletionTokens := uint(4096)
			request := &dto.GeneralOpenAIRequest{
				Model: "gpt-5.1",
				Messages: []dto.Message{{
					Role:    "user",
					Content: "hello",
				}},
				MaxCompletionTokens: &maxCompletionTokens,
			}
			info := &relaycommon.RelayInfo{
				OriginModelName: "gpt-5.1",
				RelayMode:       relayconstant.RelayModeChatCompletions,
				RelayFormat:     types.RelayFormatOpenAI,
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:       constant.ChannelTypeOpenAI,
					ApiType:           constant.APITypeOpenAI,
					ChannelBaseUrl:    server.URL,
					ApiKey:            "test-key",
					UpstreamModelName: "gpt-5.1",
					ChannelOtherSettings: dto.ChannelOtherSettings{
						IgnoreClientMaxOutputTokens: tt.ignoreLimit,
					},
				},
			}
			adaptor := &openaichannel.Adaptor{}
			adaptor.Init(info)

			_, relayErr := chatCompletionsViaResponses(c, info, adaptor, request)

			require.NotNil(t, relayErr)
			body := <-upstreamBody
			_, hasLimit := body["max_output_tokens"]
			assert.Equal(t, tt.wantLimit, hasLimit)
		})
	}
}

func TestAstraFastTierSurvivesChatToResponsesRelay(t *testing.T) {
	service.InitHttpClient()
	const modelName = "gpt-6.3-astra"
	for _, test := range []struct {
		name          string
		tier          string
		enabled       bool
		wantTier      string
		processedTier string
	}{
		{"fast enabled", `"fast"`, true, "fast", "priority"},
		{"priority alias", `"priority"`, true, "priority", "default"},
		{"passthrough disabled", `"fast"`, false, "", "default"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				assert.Equal(t, "/v1/responses", r.URL.Path)
				if test.wantTier == "" {
					assert.NotContains(t, body, "service_tier")
				} else {
					assert.Equal(t, test.wantTier, body["service_tier"])
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"resp_test","status":"completed","model":"gpt-6.3-astra","service_tier":"` + test.processedTier + `","output":[],"usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}}`))
			}))
			t.Cleanup(server.Close)

			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			request := &dto.GeneralOpenAIRequest{
				Model:       modelName,
				Messages:    []dto.Message{{Role: "user", Content: "hello"}},
				ServiceTier: []byte(test.tier),
			}
			info := &relaycommon.RelayInfo{
				OriginModelName: modelName,
				RelayMode:       relayconstant.RelayModeChatCompletions,
				RelayFormat:     types.RelayFormatOpenAI,
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:          constant.ChannelTypeOpenAI,
					ApiType:              constant.APITypeOpenAI,
					ChannelBaseUrl:       server.URL,
					ApiKey:               "test-key",
					UpstreamModelName:    modelName,
					ChannelOtherSettings: dto.ChannelOtherSettings{AllowServiceTier: test.enabled},
				},
			}
			adaptor := &openaichannel.Adaptor{}
			adaptor.Init(info)
			usage, relayErr := chatCompletionsViaResponses(c, info, adaptor, request)
			require.Nil(t, relayErr)
			require.NotNil(t, usage)
			assert.Equal(t, 5, usage.TotalTokens)
			var response dto.OpenAITextResponse
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, test.processedTier, response.ServiceTier)
		})
	}
}
