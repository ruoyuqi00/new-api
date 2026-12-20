package openai

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraChatCompletionsCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name       string
		model      string
		limit      string
		wantModel  string
		wantLimit  string
		wantEffort string
	}{
		{"legacy limit", "gpt-6.3-astra", `"max_tokens":1024`, "gpt-6.3-astra", "1024", "high"},
		{"explicit zero takes priority", "gpt-6.3-astra", `"max_tokens":1024,"max_completion_tokens":0`, "gpt-6.3-astra", "0", "high"},
		{"snapshot with effort suffix", "gpt-6.3-astra-2026-12-11-max", `"max_tokens":1024`, "gpt-6.3-astra-2026-12-11", "1024", "max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request dto.GeneralOpenAIRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"messages":[{"role":"system","content":"Be concise"}],"temperature":0,"top_p":0,"logprobs":false,"top_logprobs":0,"reasoning_effort":"high",`+tc.limit+`}`, &request))
			request.Model = tc.model
			info := &relaycommon.RelayInfo{
				OriginModelName: "public-alias",
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:       constant.ChannelTypeOpenAI,
					UpstreamModelName: tc.model,
				},
			}
			converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, &request)
			require.NoError(t, err)
			body, err := common.Marshal(converted)
			require.NoError(t, err)

			assert.Equal(t, tc.wantModel, gjson.GetBytes(body, "model").String())
			assert.Equal(t, tc.wantLimit, gjson.GetBytes(body, "max_completion_tokens").Raw)
			assert.Equal(t, tc.wantEffort, gjson.GetBytes(body, "reasoning_effort").String())
			assert.Equal(t, tc.wantEffort, info.ReasoningEffort)
			assert.Equal(t, "developer", gjson.GetBytes(body, "messages.0.role").String())
			for _, field := range []string{"max_tokens", "temperature", "top_p", "logprobs", "top_logprobs"} {
				assert.False(t, gjson.GetBytes(body, field).Exists(), field)
			}
		})
	}
}

func TestAstraResponsesPreservesNativeInputAndTools(t *testing.T) {
	const input = `[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,AAAA"},{"type":"input_text","text":"Describe the sound"}]}]`
	const tools = `[{"type":"function","name":"record","parameters":{"type":"object","properties":{}}}]`
	var request dto.OpenAIResponsesRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-6.3-astra-max","input":`+input+`,"tools":`+tools+`,"reasoning":{"summary":"auto","mode":"pro"},"service_tier":"ultrafast","max_output_tokens":512}`, &request))
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: request.Model,
		},
	}
	converted, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, request)
	require.NoError(t, err)
	body, err := common.Marshal(converted)
	require.NoError(t, err)

	assert.Equal(t, "gpt-6.3-astra", gjson.GetBytes(body, "model").String())
	assert.Equal(t, "gpt-6.3-astra", info.UpstreamModelName)
	assert.Equal(t, "max", gjson.GetBytes(body, "reasoning.effort").String())
	assert.Equal(t, "auto", gjson.GetBytes(body, "reasoning.summary").String())
	assert.False(t, gjson.GetBytes(body, "reasoning.mode").Exists())
	assert.False(t, gjson.GetBytes(body, "service_tier").Exists())
	assert.EqualValues(t, 512, gjson.GetBytes(body, "max_output_tokens").Int())
	assert.JSONEq(t, input, gjson.GetBytes(body, "input").Raw)
	assert.JSONEq(t, tools, gjson.GetBytes(body, "tools").Raw)
}
