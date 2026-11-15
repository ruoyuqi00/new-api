package controller

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type taskCaptureSink struct{ events []interactioncapture.Event }

func (s *taskCaptureSink) Active(time.Time) bool { return true }
func (s *taskCaptureSink) Publish(e interactioncapture.Event) bool {
	s.events = append(s.events, e)
	return true
}
func (s *taskCaptureSink) Drop(string) {}

func TestTaskCaptureUsesParsedPromptWithoutPrivateTaskFields(t *testing.T) {
	sink := &taskCaptureSink{}
	engine := gin.New()
	engine.Use(middleware.InteractionCapture(sink, 4096))
	engine.POST("/v1/videos", func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		info := &relaycommon.RelayInfo{OriginModelName: "sora-exact-model", ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "upstream-exact-model"}}
		annotateInteractionCapture(c, info)
		c.Set("task_request", relaycommon.TaskSubmitReq{Prompt: "draw 192.0.2.1", Image: "PRIVATE", Metadata: map[string]any{"email": "PRIVATE"}})
		defer updateInteractionCaptureModels(c, info)
		c.JSON(200, gin.H{"id": "PRIVATE", "status": "queued"})
	})
	r := httptest.NewRequest("POST", "/v1/videos", strings.NewReader("--multipart-body"))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	require.Equal(t, 200, w.Code)
	require.Len(t, sink.events, 1)
	e := sink.events[0]
	require.Equal(t, "draw 192.0.2.1", e.RequestText)
	require.Equal(t, "sora-exact-model", e.Model)
	require.Equal(t, "upstream-exact-model", e.UpstreamModel)
	require.Empty(t, e.ResponseText)
	require.NotContains(t, e.RequestText+e.ResponseText, "PRIVATE")
}
