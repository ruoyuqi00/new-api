package middleware

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/gin-gonic/gin"
)

const captureContextKey = "interaction_capture"

var captureBufferedBytes atomic.Int64

type capturePublisher interface {
	Active(time.Time) bool
	Publish(interactioncapture.Event) bool
	Drop(string)
}

type captureState struct {
	event                interactioncapture.Event
	ready                bool
	requestError         bool
	metadataOnly         bool
	responseMetadataOnly bool
}

func CaptureEnabled(c *gin.Context) bool {
	_, ok := c.Get(captureContextKey)
	return ok && !common.GetContextKeyBool(c, constant.ContextKeyRelayInputFileExpanded)
}

func CaptureRequest(c *gin.Context, model string, raw []byte) {
	if common.GetContextKeyBool(c, constant.ContextKeyRelayInputFileExpanded) {
		return
	}
	value, ok := c.Get(captureContextKey)
	if !ok {
		return
	}
	s := value.(*captureState)
	if s.ready && !s.requestError && !s.metadataOnly {
		return
	}
	text, err := interactioncapture.ExtractRequestText(s.event.Endpoint, raw)
	if err != nil {
		if !captureMetadataOnlyEndpoint(s.event.Endpoint) {
			s.requestError = true
			return
		}
		s.event.Model = model
		s.event.InputBytes = int64(len(raw))
		s.requestError = false
		s.metadataOnly = true
		s.ready = true
		return
	}
	s.event.Model = model
	s.event.RequestText = text
	s.event.InputBytes = int64(len([]byte(text)))
	s.requestError = false
	s.metadataOnly = false
	s.ready = true
}

func SetCaptureModels(c *gin.Context, model, upstream string) {
	if value, ok := c.Get(captureContextKey); ok {
		s := value.(*captureState)
		s.event.Model = model
		s.event.UpstreamModel = upstream
	}
}

type captureResponseWriter struct {
	gin.ResponseWriter
	mu       sync.Mutex
	body     bytes.Buffer
	max      int
	overflow bool
}

func (w *captureResponseWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.overflow && n > 0 {
		incoming := int64(n)
		if int64(w.body.Len())+incoming > int64(w.max) {
			w.releaseCapture()
			w.overflow = true
			return n, err
		}
		if captureBufferedBytes.Add(incoming) > 64<<20 {
			captureBufferedBytes.Add(-incoming)
			w.releaseCapture()
			w.overflow = true
			return n, err
		}
		_, _ = w.body.Write(b[:n])
	}
	return n, err
}

func (w *captureResponseWriter) releaseCapture() {
	if n := w.body.Len(); n > 0 {
		captureBufferedBytes.Add(-int64(n))
		w.body.Reset()
	}
}
func (w *captureResponseWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *captureResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{w}, r)
}
func (w *captureResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func InteractionCapture(p capturePublisher, maxResponseBytes int) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now().UTC()
		endpoint := interactioncapture.CanonicalEndpoint(c.Request.URL.Path)
		if p == nil || c.Request.Method != http.MethodPost || endpoint == "" || !p.Active(start) {
			c.Next()
			return
		}
		s := &captureState{event: interactioncapture.Event{Timestamp: start, Endpoint: endpoint}}
		if observer, ok := p.(interface {
			Begin()
			End()
		}); ok {
			observer.Begin()
			defer observer.End()
		}
		c.Set(captureContextKey, s)
		original := c.Writer
		writer := &captureResponseWriter{ResponseWriter: original, max: maxResponseBytes}
		c.Writer = writer
		defer func() { c.Writer = original; writer.releaseCapture() }()
		c.Next()
		if common.GetContextKeyBool(c, constant.ContextKeyRelayInputFileExpanded) {
			p.Drop("managed_file_input")
			return
		}
		if writer.overflow {
			p.Drop("response_limit")
			return
		}
		if !s.ready || s.requestError {
			p.Drop("request_unavailable")
			return
		}
		if original.Status() >= http.StatusBadRequest {
			p.Drop("response_error")
			return
		}
		text, usage, err := interactioncapture.ExtractResponseText(endpoint, original.Header().Get("Content-Type"), writer.body.Bytes())
		if err != nil {
			if !captureMetadataOnlyEndpoint(endpoint) {
				p.Drop("unsupported_response")
				return
			}
			s.responseMetadataOnly = true
			s.event.OutputBytes = int64(writer.body.Len())
		}
		s.event.ResponseText, s.event.Usage = text, usage
		if s.event.Status == "" {
			s.event.Status = "success"
			if c.Request.Context().Err() != nil {
				s.event.Status = "partial"
			}
		}
		if !s.metadataOnly {
			s.event.InputBytes = int64(len([]byte(s.event.RequestText)))
		}
		if !s.responseMetadataOnly {
			s.event.OutputBytes = int64(len([]byte(s.event.ResponseText)))
		}
		_ = p.Publish(s.event)
	}
}

func captureMetadataOnlyEndpoint(endpoint string) bool {
	return strings.HasPrefix(endpoint, "/v1/images/") || strings.HasPrefix(endpoint, "/v1/audio/") || endpoint == "/v1/videos" || endpoint == "/v1/video/generations" || endpoint == "/v1/videos/generations" || endpoint == "/tasks/submit"
}
