package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRawToolSchemaKeepsChatTokenEstimate(t *testing.T) {
	const schema = `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}},"required":["zeta","alpha"]}`
	var request GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"tools":[{"type":"function","function":{"name":"lookup","description":"Find data","parameters":`+schema+`}}]}`, &request))
	rawMeta := request.GetTokenCountMeta()
	var legacySchema any
	require.NoError(t, common.UnmarshalJsonStr(schema, &legacySchema))
	request.Tools[0].Function.Parameters = legacySchema
	assert.Equal(t, request.GetTokenCountMeta(), rawMeta)
}

func TestClaudeRawToolsSurviveAppend(t *testing.T) {
	const schema = `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}}}`
	var request ClaudeRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","tools":[{"name":"lookup","input_schema":`+schema+`,"cache_control":{"type":"ephemeral"}},{"type":"web_search_20250305","name":"web_search","max_uses":3}]}`, &request))
	request.AddTool(Tool{Name: "extra", InputSchema: map[string]any{"type": "object"}})
	encoded, err := common.Marshal(request)
	require.NoError(t, err)
	assert.Equal(t, int64(3), gjson.GetBytes(encoded, "tools.#").Int())
	assert.Equal(t, schema, gjson.GetBytes(encoded, "tools.0.input_schema").Raw)
	assert.Equal(t, "ephemeral", gjson.GetBytes(encoded, "tools.0.cache_control.type").String())
	assert.Equal(t, "web_search_20250305", gjson.GetBytes(encoded, "tools.1.type").String())
	assert.Equal(t, int64(3), gjson.GetBytes(encoded, "tools.1.max_uses").Int())
	assert.Equal(t, "extra", gjson.GetBytes(encoded, "tools.2.name").String())
}
