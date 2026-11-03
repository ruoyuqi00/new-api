package claude

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeChatToolSchemaFidelity(t *testing.T) {
	const schema = `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}},"required":["zeta","alpha"],"additionalProperties":false}`
	for _, strict := range []string{"true", "false", ""} {
		t.Run("strict_"+strict, func(t *testing.T) {
			strictField := ""
			if strict != "" {
				strictField = `,"strict":` + strict
			}
			var request dto.ClaudeRequest
			require.NoError(t, common.UnmarshalJsonStr(`{"model":"claude-test","max_tokens":128,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"lookup","input_schema":`+schema+strictField+`}]}`, &request))
			encoded, err := common.Marshal(request)
			require.NoError(t, err)
			assert.Equal(t, schema, gjson.GetBytes(encoded, "tools.0.input_schema").Raw)
			chat, err := service.ClaudeToOpenAIRequest(request, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.NoError(t, err)
			chatEncoded, err := common.Marshal(chat)
			require.NoError(t, err)
			assert.Equal(t, strict, gjson.GetBytes(chatEncoded, "tools.0.function.strict").Raw)
			assert.Equal(t, schema, gjson.GetBytes(chatEncoded, "tools.0.function.parameters").Raw)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			back, err := RequestOpenAI2ClaudeMessage(c, *chat)
			require.NoError(t, err)
			backEncoded, err := common.Marshal(back)
			require.NoError(t, err)
			assert.Equal(t, strict, gjson.GetBytes(backEncoded, "tools.0.strict").Raw)
			assert.Equal(t, schema, gjson.GetBytes(backEncoded, "tools.0.input_schema").Raw)
		})
	}
}
