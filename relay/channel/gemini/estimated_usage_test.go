package gemini

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestEstimatedNativeUsageMatchesBillingAndEmitsOnce(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-test:streamGenerateContent", nil)
	info := &relaycommon.RelayInfo{IsStream: true, RelayFormat: types.RelayFormatGemini, RequestURLPath: c.Request.URL.Path}
	info.SetEstimatePromptTokens(400)
	usage, err := EmitEstimatedNativeTextUsage(c, info, &dto.Usage{PromptTokens: 400, UsageSource: "estimated"})
	require.NoError(t, err)
	require.Equal(t, 1, usage.CompletionTokens)
	require.Equal(t, 400, usage.PromptTokensDetails.CachedTokens)
	require.Contains(t, w.Body.String(), `"cachedContentTokenCount":400`)
	require.Contains(t, w.Body.String(), `"candidatesTokenCount":1`)
	require.Contains(t, w.Body.String(), `"totalTokenCount":401`)
	require.Contains(t, w.Body.String(), `"usageSource":"estimated"`)
	require.Contains(t, w.Body.String(), `"finishReason":"OTHER"`)
	require.NotContains(t, w.Body.String(), `"finishReason":"STOP"`)
	first := w.Body.String()
	_, err = EmitEstimatedNativeTextUsage(c, info, usage)
	require.NoError(t, err)
	require.Equal(t, first, w.Body.String())
}
