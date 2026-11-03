package gemini

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiFunctionSchemaPreservesOrderAndSanitization(t *testing.T) {
	const schema = `{"$schema":"unsupported","type":"object","properties":{"zeta":{"type":["string","null"],"additionalProperties":false},"alpha":{"type":"array","items":[{"type":"object","properties":{"last":{"type":"integer"},"first":{"type":"null"}},"additionalProperties":false},{"type":"string"}]},"choice":{"anyOf":[{"type":"object","properties":{"z":{"type":"string"},"a":{"type":"string"}},"additionalProperties":true}]}},"required":["zeta"],"additionalProperties":false}`
	const expected = `{"type":"OBJECT","properties":{"zeta":{"type":"STRING","nullable":true},"alpha":{"type":"ARRAY","items":{"type":"OBJECT","properties":{"last":{"type":"INTEGER"},"first":{"nullable":true}}}},"choice":{"anyOf":[{"type":"OBJECT","properties":{"z":{"type":"STRING"},"a":{"type":"STRING"}}}]}},"required":["zeta"]}`
	for _, strict := range []bool{true, false} {
		t.Run(map[bool]string{true: "strict true", false: "strict false"}[strict], func(t *testing.T) {
			request := dto.GeneralOpenAIRequest{Tools: []dto.ToolCallRequest{{Type: "function", Function: dto.FunctionRequest{Name: "lookup", Parameters: json.RawMessage(schema), Strict: &strict}}}}
			before, err := common.Marshal(request)
			require.NoError(t, err)
			converted, err := CovertOpenAI2Gemini(nil, request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}})
			require.NoError(t, err)
			declaration := gjson.GetBytes(converted.Tools, "0.functionDeclarations.0")
			assert.False(t, declaration.Get("strict").Exists(), "Gemini does not accept the Chat strict flag")
			parameters := declaration.Get("parameters")
			assert.JSONEq(t, expected, parameters.Raw)
			assert.Equal(t, `{"zeta":{"type":"STRING","nullable":true},"alpha":{"type":"ARRAY","items":{"type":"OBJECT","properties":{"last":{"type":"INTEGER"},"first":{"nullable":true}}}},"choice":{"anyOf":[{"type":"OBJECT","properties":{"z":{"type":"STRING"},"a":{"type":"STRING"}}}]}}`, parameters.Get("properties").Raw)
			after, err := common.Marshal(request)
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after), "conversion must preserve the caller's schema and strict flag")
		})
	}
}

func TestGeminiFunctionSchemaKeepsEmptyAndDepthLimits(t *testing.T) {
	for _, representation := range []string{"raw", "map"} {
		t.Run(representation, func(t *testing.T) {
			var empty any = json.RawMessage(`{"type":"object","properties":{}}`)
			if representation == "map" {
				require.NoError(t, common.Unmarshal(empty.(json.RawMessage), &empty))
			}
			request := dto.GeneralOpenAIRequest{Tools: []dto.ToolCallRequest{{Type: "function", Function: dto.FunctionRequest{Name: "no_args", Parameters: empty}}}}
			converted, err := CovertOpenAI2Gemini(nil, request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}})
			require.NoError(t, err)
			assert.False(t, gjson.GetBytes(converted.Tools, "0.functionDeclarations.0.parameters").Exists())

			deep := `{"type":"string","additionalProperties":false}`
			for depth := 0; depth < 65; depth++ {
				deep = `{"type":"object","properties":{"child":` + deep + `},"additionalProperties":false}`
			}
			var parameters any = json.RawMessage(deep)
			if representation == "map" {
				require.NoError(t, common.Unmarshal([]byte(deep), &parameters))
			}
			request.Tools[0].Function.Parameters = parameters
			converted, err = CovertOpenAI2Gemini(nil, request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}})
			require.NoError(t, err)
			node := gjson.GetBytes(converted.Tools, "0.functionDeclarations.0.parameters."+strings.Repeat("properties.child.", 63)+"properties.child")
			assert.Equal(t, `{"type":"OBJECT"}`, node.Raw, "the depth boundary must sanitize and truncate the remaining schema")
		})
	}
}

func TestGeminiResponseSchemaPreservesOrderAndExistingCleanup(t *testing.T) {
	request := dto.GeneralOpenAIRequest{ResponseFormat: &dto.ResponseFormat{Type: "json_schema", JsonSchema: json.RawMessage(`{"name":"answer","schema":{"title":"root","$schema":"draft","type":"object","properties":{"zeta":{"title":"field","type":"string"},"alpha":{"type":"array","items":{"type":"object","properties":{"last":{"type":"integer"},"first":{"type":"string"}},"additionalProperties":false}}},"additionalProperties":false}}`)}}
	before, err := common.Marshal(request)
	require.NoError(t, err)
	converted, err := CovertOpenAI2Gemini(nil, request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}})
	require.NoError(t, err)
	payload, err := common.Marshal(converted)
	require.NoError(t, err)
	schema := gjson.GetBytes(payload, "generationConfig.responseSchema")
	assert.JSONEq(t, `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"array","items":{"type":"object","properties":{"last":{"type":"integer"},"first":{"type":"string"}}}}}}`, schema.Raw)
	assert.Equal(t, `{"zeta":{"type":"string"},"alpha":{"type":"array","items":{"type":"object","properties":{"last":{"type":"integer"},"first":{"type":"string"}}}}}`, schema.Get("properties").Raw)
	after, err := common.Marshal(request)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestNativeGeminiSchemasPreserveOrderAcrossParseAndMarshal(t *testing.T) {
	for _, fields := range []struct{ declarations, schema string }{{"functionDeclarations", "responseSchema"}, {"function_declarations", "response_schema"}} {
		t.Run(fields.schema, func(t *testing.T) {
			body := `{"contents":[],"tools":[{"` + fields.declarations + `":[{"name":"lookup","parameters":{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}}}}]}],"generationConfig":{"` + fields.schema + `":{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}}}}}`
			var request dto.GeminiChatRequest
			require.NoError(t, common.Unmarshal([]byte(body), &request))
			request.SetTools(request.GetTools())
			payload, err := common.Marshal(request)
			require.NoError(t, err)
			assert.Equal(t, `{"zeta":{"type":"string"},"alpha":{"type":"integer"}}`, gjson.GetBytes(payload, "tools.0.functionDeclarations.0.parameters.properties").Raw)
			assert.Equal(t, `{"zeta":{"type":"string"},"alpha":{"type":"integer"}}`, gjson.GetBytes(payload, "generationConfig.responseSchema.properties").Raw)
		})
	}
}

func TestGeminiResponseSchemaKeepsCleanupDepthAndDeeperOrder(t *testing.T) {
	schema := `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}},"title":"retained leaf","additionalProperties":false}`
	for depth := 0; depth < 70; depth++ {
		schema = `{"type":"object","properties":{"child":` + schema + `},"title":"nested","additionalProperties":false}`
	}
	request := dto.GeneralOpenAIRequest{ResponseFormat: &dto.ResponseFormat{Type: "json_schema", JsonSchema: json.RawMessage(`{"name":"deep","schema":` + schema + `}`)}}
	converted, err := CovertOpenAI2Gemini(nil, request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}})
	require.NoError(t, err)
	payload, err := common.Marshal(converted)
	require.NoError(t, err)
	root := gjson.GetBytes(payload, "generationConfig.responseSchema")
	assert.False(t, root.Get("title").Exists())
	assert.False(t, root.Get("additionalProperties").Exists())
	boundary := root.Get(strings.Repeat("properties.child.", 4) + "properties.child")
	assert.Equal(t, "nested", boundary.Get("title").String(), "response cleanup must still stop at its existing depth of five")
	assert.True(t, boundary.Get("additionalProperties").Exists())
	leaf := root.Get(strings.Repeat("properties.child.", 69) + "properties.child")
	assert.Equal(t, "retained leaf", leaf.Get("title").String())
	assert.Equal(t, `{"zeta":{"type":"string"},"alpha":{"type":"integer"}}`, leaf.Get("properties").Raw, "deeper schemas must remain intact and retain source order")
}
