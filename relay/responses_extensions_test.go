package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNativeResponsesTransmitsOfficialExtensions(t *testing.T) {
	service.InitHttpClient()
	configureStreamRecoveryBillingTest(t)
	for _, test := range []struct {
		name string
		body string
		beta string
	}{
		{
			name: "HTTP multi-agent and plugin fields survive tier filtering",
			body: `{"model":"gpt-test","input":"Use the lookup tool","background":false,"service_tier":"fast","multi_agent":{"enabled":true,"max_concurrent_subagents":2},"tools":[{"type":"function","name":"lookup","async":true,"parameters":{"type":"object","properties":{"id":{"const":9007199254740993}}}},{"type":"tool_search","execution":"client"}]}`,
			beta: "responses_multi_agent=v1",
		},
		{
			name: "persistent reasoning and client-side media are forwarded",
			body: `{"model":"gpt-test","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,AAAA"}]},{"type":"video_read_call_output","call_id":"call_video","execution":"client","output":{"frames":[{"timestamp_seconds":1,"image_url":"data:image/jpeg;base64,AAAA"}]}}],"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}},"tools":[{"type":"clock"},{"type":"video_read","execution":"client"}]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/responses", r.URL.Path)
				assert.Equal(t, test.beta, r.Header.Get("OpenAI-Beta"))
				body, err := io.ReadAll(r.Body)
				if !assert.NoError(t, err) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				for _, path := range []string{"input", "background", "multi_agent", "reasoning", "tools"} {
					assert.Equal(t, gjson.Get(test.body, path).Raw, gjson.GetBytes(body, path).Raw, path)
				}
				assert.Equal(t, gjson.Get(test.body, "tools.0.parameters.properties.id.const").Raw, gjson.GetBytes(body, "tools.0.parameters.properties.id.const").Raw)
				assert.False(t, gjson.GetBytes(body, "service_tier").Exists())
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"resp_extensions","model":"gpt-test","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}],"usage":{"input_tokens":30,"output_tokens":5,"total_tokens":35}}`)
			}))
			t.Cleanup(upstream.Close)
			c, info, _ := newResponsesStreamRecoveryFixture(t, upstream.URL, false)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(test.body))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{})
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			require.NoError(t, common.UnmarshalBodyReusable(c, info.Request))
			require.Nil(t, ResponsesHelper(c, info))
			assert.True(t, info.ResponsesStreamRetryDisabled)
		})
	}
}

func TestResponsesBackgroundRejectsSubmissionWithoutLifecycle(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("background request reached the upstream before the gateway could track it")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(upstream.Close)
	c, info, _ := newResponsesStreamRecoveryFixture(t, upstream.URL, false)
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-test", Input: []byte(`"work"`), Background: common.GetPointer(true)}
	relayErr := ResponsesHelper(c, info)
	require.NotNil(t, relayErr)
	assert.Equal(t, types.ErrorCodeInvalidRequest, relayErr.GetErrorCode())
	assert.Equal(t, http.StatusBadRequest, relayErr.StatusCode)
}
