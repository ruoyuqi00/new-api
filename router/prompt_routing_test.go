package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestPromptRoutingAdminRoutesRequireAuthentication(t *testing.T) {
	old := common.GlobalApiRateLimitEnable
	common.GlobalApiRateLimitEnable = false
	t.Cleanup(func() { common.GlobalApiRateLimitEnable = old })
	engine := gin.New()
	SetApiRouter(engine)
	for _, test := range []struct{ method, path string }{{http.MethodGet, "/api/option/prompt_routing/options"}, {http.MethodPost, "/api/option/prompt_routing/test"}} {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(test.method, test.path, strings.NewReader(`{}`))
		engine.ServeHTTP(response, req)
		assert.Equal(t, http.StatusUnauthorized, response.Code, test.path)
	}
}
