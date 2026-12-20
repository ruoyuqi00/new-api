package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMusicRoutesRequireAuthentication(t *testing.T) {
	router := gin.New()
	SetVideoRouter(router)
	SetMusicRouter(router)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/v1/music"},
		{http.MethodPost, "/v1/music/quote"},
		{http.MethodPost, "/v1/audio/voices"},
		{http.MethodGet, "/v1/music/task_x"},
		{http.MethodHead, "/v1/music/task_x/content/0"},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code, route.path)
	}
}
