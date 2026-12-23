package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type captureEvents struct {
	events []interactioncapture.Event
	drops  []string
}

func (s *captureEvents) Active(time.Time) bool { return true }
func (s *captureEvents) Publish(e interactioncapture.Event) bool {
	s.events = append(s.events, e)
	return false
}
func (s *captureEvents) Drop(reason string) { s.drops = append(s.drops, reason) }

func TestInteractionCapturePreservesResponseAndRequestText(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 8<<20))
	engine.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Set("id", 123)
		c.Set("username", "PRIVATE")
		CaptureRequest(c, "actual-model", []byte(`{"messages":[{"role":"user","name":"PRIVATE","content":"你好 192.0.2.1"}],"user":"PRIVATE","metadata":{"ip":"198.51.100.1"}}`))
		SetCaptureModels(c, "actual-model", "upstream-model")
		c.Header("Content-Type", "text/event-stream")
		_, _ = c.Writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"::\"}}]}\n\n"))
		c.Writer.Flush()
		_, _ = c.Writer.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"1 hello\"}}]}\n\ndata: [DONE]\n\n"))
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.RemoteAddr = "203.0.113.5:1234"
	req.Header.Set("Authorization", "PRIVATE")
	engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, sink.events, 1)
	e := sink.events[0]
	require.Equal(t, "你好 192.0.2.1", e.RequestText)
	require.Equal(t, "::1 hello", e.ResponseText)
	require.Equal(t, "actual-model", e.Model)
	require.Equal(t, "upstream-model", e.UpstreamModel)
	require.Equal(t, int64(len([]byte(e.RequestText))), e.InputBytes)
	require.Equal(t, int64(len([]byte(e.ResponseText))), e.OutputBytes)
	require.Contains(t, rec.Body.String(), "::")
	require.Contains(t, rec.Body.String(), "1 hello")
	require.NotContains(t, e.RequestText+e.ResponseText, "PRIVATE")
}

func TestInteractionCaptureOverflowDropsWithoutChangingClientBytes(t *testing.T) {
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 4))
	engine.POST("/v1/chat/completions", func(c *gin.Context) {
		CaptureRequest(c, "m", []byte(`{"messages":[{"content":"hi"}]}`))
		c.Data(200, "application/json", []byte(strings.Repeat("x", 100)))
	})
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", nil))
	require.Equal(t, strings.Repeat("x", 100), w.Body.String())
	require.Empty(t, sink.events)
	require.Equal(t, []string{"response_limit"}, sink.drops)
}

func TestInteractionCaptureReleasesOversizedChunksForLaterRequests(t *testing.T) {
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 4))
	engine.POST("/v1/chat/completions", func(c *gin.Context) {
		CaptureRequest(c, "m", []byte(`{"messages":[{"content":"hi"}]}`))
		_, _ = c.Writer.Write([]byte("123"))
		_, _ = c.Writer.Write([]byte("456"))
	})
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", nil))
	}
	require.Equal(t, int64(0), captureBufferedBytes.Load())
	require.Equal(t, []string{"response_limit", "response_limit"}, sink.drops)

	metadataSink := &captureEvents{}
	metadataEngine := gin.New()
	metadataEngine.Use(InteractionCapture(metadataSink, 64))
	metadataEngine.POST("/v1/videos/generations", func(c *gin.Context) {
		CaptureRequest(c, "video-model", []byte{0, 1, 2, 3, 4})
		c.Data(200, "application/octet-stream", []byte{5, 6})
	})
	metadataWriter := httptest.NewRecorder()
	metadataEngine.ServeHTTP(metadataWriter, httptest.NewRequest("POST", "/v1/videos/generations", nil))
	require.Len(t, metadataSink.events, 1)
	require.Empty(t, metadataSink.events[0].RequestText)
	require.Equal(t, int64(5), metadataSink.events[0].InputBytes)
	require.Equal(t, int64(2), metadataSink.events[0].OutputBytes)
}

func TestInteractionCaptureCountsHTTPErrorWithoutPublishingEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 8<<20))
	body := `{"error":{"message":"PRIVATE credential sk-example user 192.0.2.1","type":"upstream_error"}}`
	engine.POST("/v1/responses", func(c *gin.Context) {
		CaptureRequest(c, "m", []byte(`{"input":"hello"}`))
		c.Data(http.StatusBadGateway, "application/json", []byte(body))
	})
	writer := httptest.NewRecorder()
	engine.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
	assert.Equal(t, http.StatusBadGateway, writer.Code)
	assert.Equal(t, body, writer.Body.String())
	assert.Empty(t, sink.events)
	assert.Equal(t, []string{"response_error"}, sink.drops)
}

func TestInteractionCapturePreservesResponsesLifecycleBytes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 8<<20))
	body := "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_PRIVATE\",\"output\":[]}}\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\" hello 192.0.2.1\\n \"}\n\nevent: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"item\":{\"id\":\"msg_PRIVATE\",\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\" hello 192.0.2.1\\n \"}]}}\n\n"
	engine.POST("/v1/responses", func(c *gin.Context) {
		CaptureRequest(c, "m", []byte(`{"input":[{"role":"user","content":[{"type":"input_text","text":"prompt 2001:db8::1"}]}],"metadata":{"text":"PRIVATE"}}`))
		c.Data(http.StatusOK, "text/event-stream", []byte(body))
	})
	writer := httptest.NewRecorder()
	engine.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
	assert.Equal(t, body, writer.Body.String())
	assert.Empty(t, sink.drops)
	require.Len(t, sink.events, 1)
	assert.Equal(t, "prompt 2001:db8::1", sink.events[0].RequestText)
	assert.Equal(t, " hello 192.0.2.1\n ", sink.events[0].ResponseText)
	assert.Equal(t, "success", sink.events[0].Status)
}

func TestInteractionCaptureSkipsManagedInputFilesAndTheirOutput(t *testing.T) {
	sink := &captureEvents{}
	engine := gin.New()
	engine.Use(InteractionCapture(sink, 8<<20))
	const body = `{"output":[{"type":"message","content":[{"type":"output_text","text":"private file contents"}]}]}`
	engine.POST("/v1/responses", func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyRelayInputFileExpanded, true)
		assert.False(t, CaptureEnabled(c))
		CaptureRequest(c, "m", []byte(`{"input":"private file contents"}`))
		c.Data(http.StatusOK, "application/json", []byte(body))
	})
	writer := httptest.NewRecorder()
	engine.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
	assert.Equal(t, http.StatusOK, writer.Code)
	assert.Equal(t, body, writer.Body.String())
	assert.Empty(t, sink.events)
	assert.Equal(t, []string{"managed_file_input"}, sink.drops)
}
