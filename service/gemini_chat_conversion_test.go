package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeminiToOpenAIRequestCorrelatesFunctionHistory(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		callIDs     []string
		responseIDs []string
	}{
		{
			name: "calls across turns have distinct IDs",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{"city":"Paris"}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"weather","response":{"temperature":20}}}]},
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{"city":"Tokyo"}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"weather","response":{"temperature":25}}}]}
			],"tools":[{"functionDeclarations":[{"name":"weather","parameters":{"type":"object","properties":{"city":{"type":"string","enum":["Paris","Tokyo"]}},"additionalProperties":false}}]}]}`,
			callIDs: []string{"call_1", "call_2"}, responseIDs: []string{"call_1", "call_2"},
		},
		{
			name: "parallel responses match function names out of order",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{}}},{"functionCall":{"name":"time","args":{}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"time","response":{"hour":10}}},{"functionResponse":{"name":"weather","response":{"temperature":20}}}]}
			]}`,
			callIDs: []string{"call_1", "call_2"}, responseIDs: []string{"call_2", "call_1"},
		},
		{
			name: "same name responses consume calls in order",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{"city":"Paris"}}},{"functionCall":{"name":"weather","args":{"city":"Tokyo"}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"weather","response":{"temperature":20}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"weather","response":{"temperature":25}}}]}
			]}`,
			callIDs: []string{"call_1", "call_2"}, responseIDs: []string{"call_1", "call_2"},
		},
		{
			name: "explicit IDs disambiguate same name and reserve future IDs",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{}}},{"functionCall":{"id":"provided","name":"weather","args":{}}}]},
				{"role":"user","parts":[{"functionResponse":{"id":"provided","name":"weather","response":{}}},{"functionResponse":{"name":"weather","response":{}}}]},
				{"role":"model","parts":[{"functionCall":{"id":"call_1","name":"time","args":{}}}]},
				{"role":"user","parts":[{"functionResponse":{"id":"call_1","name":"time","response":{}}}]}
			]}`,
			callIDs: []string{"call_2", "provided", "call_1"}, responseIDs: []string{"provided", "call_2", "call_1"},
		},
		{
			name: "unmatched explicit response does not consume a named call",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{}}}]},
				{"role":"user","parts":[{"functionResponse":{"id":"call_1","name":"weather","response":{}}},{"functionResponse":{"name":"weather","response":{}}}]}
			]}`,
			callIDs: []string{"call_2"}, responseIDs: []string{"call_1", "call_2"},
		},
		{
			name: "unmatched name leaves pending calls available for ordered fallback",
			body: `{"contents":[
				{"role":"model","parts":[{"functionCall":{"name":"weather","args":{}}},{"functionCall":{"name":"time","args":{}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"other","response":{}}},{"functionResponse":{"response":{}}},{"functionResponse":{"response":{}}},{"functionResponse":{"response":{}}}]}
			]}`,
			callIDs: []string{"call_1", "call_2"}, responseIDs: []string{"call_3", "call_1", "call_2", "call_4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var request dto.GeminiChatRequest
			require.NoError(t, common.Unmarshal([]byte(tt.body), &request))
			before, err := common.Marshal(request)
			require.NoError(t, err)
			converted, err := GeminiToOpenAIRequest(&request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.NoError(t, err)
			var callIDs, responseIDs []string
			for _, message := range converted.Messages {
				for _, call := range message.ParseToolCalls() {
					callIDs = append(callIDs, call.ID)
				}
				if message.Role == "tool" {
					responseIDs = append(responseIDs, message.ToolCallId)
				}
			}
			assert.Equal(t, tt.callIDs, callIDs)
			assert.Equal(t, tt.responseIDs, responseIDs)
			after, err := common.Marshal(request)
			require.NoError(t, err)
			assert.JSONEq(t, string(before), string(after), "conversion must preserve the source history")
			repeated, err := GeminiToOpenAIRequest(&request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.NoError(t, err)
			assert.Equal(t, converted, repeated, "generated IDs must be deterministic")
		})
	}
}

func TestGeminiToOpenAIRequestPreservesGenerationParameterPresence(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   map[string]any
	}{
		{name: "absent", config: `{}`, want: map[string]any{}},
		{name: "explicit zero", config: `{"topP":0,"topK":0,"maxOutputTokens":0,"candidateCount":0}`, want: map[string]any{"top_p": float64(0), "top_k": float64(0), "max_tokens": float64(0), "n": float64(0)}},
		{name: "positive", config: `{"topP":0.5,"topK":8,"maxOutputTokens":64,"candidateCount":2}`, want: map[string]any{"top_p": float64(0.5), "top_k": float64(8), "max_tokens": float64(64), "n": float64(2)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := dto.GeminiChatRequest{}
			require.NoError(t, common.Unmarshal([]byte(tt.config), &request.GenerationConfig))
			converted, err := GeminiToOpenAIRequest(&request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.NoError(t, err)
			encoded, err := common.Marshal(converted)
			require.NoError(t, err)
			var payload map[string]any
			require.NoError(t, common.Unmarshal(encoded, &payload))
			for _, key := range []string{"top_p", "top_k", "max_tokens", "n"} {
				want, present := tt.want[key]
				if present {
					assert.Contains(t, payload, key)
					assert.Equal(t, want, payload[key])
				} else {
					assert.NotContains(t, payload, key)
				}
			}
		})
	}
}

func TestGeminiToOpenAIRequestBoundsStopSequences(t *testing.T) {
	tests := []struct {
		name  string
		stops []string
		want  []string
	}{
		{name: "absent"},
		{name: "one", stops: []string{"a"}, want: []string{"a"}},
		{name: "three", stops: []string{"a", "b", "c"}, want: []string{"a", "b", "c"}},
		{name: "four", stops: []string{"a", "b", "c", "d"}, want: []string{"a", "b", "c", "d"}},
		{name: "five", stops: []string{"a", "b", "c", "d", "e"}, want: []string{"a", "b", "c", "d"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{StopSequences: tt.stops}}
			var converted *dto.GeneralOpenAIRequest
			require.NotPanics(t, func() {
				var err error
				converted, err = GeminiToOpenAIRequest(&request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
				require.NoError(t, err)
			})
			if tt.want == nil {
				assert.Nil(t, converted.Stop)
				return
			}
			stops, ok := converted.Stop.([]string)
			require.True(t, ok)
			assert.Equal(t, tt.want, stops)
			assert.Equal(t, tt.stops, request.GenerationConfig.StopSequences)
			stops[0] = "converted stop"
			assert.Equal(t, "a", request.GenerationConfig.StopSequences[0], "upstream changes must not mutate the source stop list")
		})
	}
}
