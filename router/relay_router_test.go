package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNativeTokenCountRoutesRequireAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetRelayRouter(engine)
	for _, path := range []string{
		"/v1/messages/count_tokens",
		"/v1/responses/input_tokens",
		"/v1beta/models/gemini-example:countTokens",
	} {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"fixture"}`))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusUnauthorized, recorder.Code, path)
	}
}

func TestGeminiModelDetailRequiresAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetRelayRouter(engine)

	request := httptest.NewRequest(http.MethodGet, "/v1beta/models/gemini-example-c", nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}
