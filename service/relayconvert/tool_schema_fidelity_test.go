package relayconvert

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatResponsesToolSchemaFidelity(t *testing.T) {
	const schema = `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}},"required":["zeta","alpha"],"additionalProperties":false}`
	for _, strict := range []string{"true", "false", ""} {
		t.Run("strict_"+strict, func(t *testing.T) {
			strictField := ""
			if strict != "" {
				strictField = `,"strict":` + strict
			}
			var chat dto.GeneralOpenAIRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-test","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":`+schema+strictField+`}}],"response_format":{"type":"json_schema","json_schema":{"name":"answer","schema":`+schema+strictField+`}}}`, &chat))
			encoded, err := common.Marshal(chat)
			require.NoError(t, err)
			assert.Equal(t, schema, gjson.GetBytes(encoded, "tools.0.function.parameters").Raw)
			responses, err := ChatCompletionsRequestToResponsesRequest(&chat)
			require.NoError(t, err)
			assert.Equal(t, strict, gjson.GetBytes(encoded, "tools.0.function.strict").Raw)
			assert.Equal(t, strict, gjson.GetBytes(responses.Tools, "0.strict").Raw)
			assert.Equal(t, schema, gjson.GetBytes(responses.Tools, "0.parameters").Raw)
			assert.Equal(t, schema, gjson.GetBytes(responses.Text, "format.schema").Raw)
			back, err := ResponsesRequestToChatCompletionsRequest(responses)
			require.NoError(t, err)
			backEncoded, err := common.Marshal(back)
			require.NoError(t, err)
			assert.Equal(t, strict, gjson.GetBytes(backEncoded, "tools.0.function.strict").Raw)
			assert.Equal(t, schema, gjson.GetBytes(backEncoded, "tools.0.function.parameters").Raw)
			assert.Equal(t, schema, gjson.GetBytes(backEncoded, "response_format.json_schema.schema").Raw)
		})
	}
}
