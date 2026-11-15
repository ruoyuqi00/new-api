package interactionrelay

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
)

type Server struct {
	receiver *Receiver
	maxBody  int64
}

func NewServer(cfg Config) (*Server, error) {
	r, err := NewReceiver(cfg)
	if err != nil {
		return nil, err
	}
	return &Server{receiver: r, maxBody: r.cfg.MaxRequestBodyBytes}, nil
}
func NewHTTPServer(cfg Config) (*Server, error) { return NewServer(cfg) }
func (s *Server) Receiver() *Receiver           { return s.receiver }
func (s *Server) Handler() http.Handler         { return http.HandlerFunc(s.ServeHTTP) }
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	source, err := s.receiver.auth.SourceFromRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized)
		return
	}
	ctx := WithSource(r.Context(), source.ID)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/packages":
		s.handleManifest(w, r.WithContext(ctx), source.ID)
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/v1/packages/") && strings.HasSuffix(r.URL.Path, "/content"):
		s.handleContent(w, r.WithContext(ctx), source.ID)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/packages/"):
		s.handleStatus(w, r.WithContext(ctx), source.ID)
	default:
		writeError(w, http.StatusNotFound)
	}
}
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request, sourceID string) {
	if r.ContentLength > 0 && s.maxBody > 0 && r.ContentLength > s.maxBody {
		writeError(w, http.StatusRequestEntityTooLarge)
		return
	}
	body := http.MaxBytesReader(w, r.Body, s.maxBody)
	data, err := io.ReadAll(body)
	if err != nil {
		writeError(w, http.StatusBadRequest)
		return
	}
	var m interactionpackage.PackageManifest
	if err := common.Unmarshal(data, &m); err != nil {
		writeError(w, http.StatusBadRequest)
		return
	}
	session, err := s.receiver.Prepare(r.Context(), m)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, ErrCapacity) {
			status = http.StatusTooManyRequests
		}
		if errors.Is(err, ErrUnauthenticated) {
			status = http.StatusUnauthorized
		}
		writeError(w, status)
		return
	}
	status := s.receiver.Store().Status(sourceID, m.BatchID)
	if status.Status == "pending" || status.Status == "failed" {
		status.Status = "accepted"
	}
	writeStatus(w, http.StatusOK, status)
	_ = session
}
func (s *Server) handleContent(w http.ResponseWriter, r *http.Request, sourceID string) {
	batch, ok := batchFromPath(r.URL.Path, "/v1/packages/", "/content")
	if !ok {
		writeError(w, http.StatusNotFound)
		return
	}
	if r.ContentLength < 0 || s.maxBody > 0 && r.ContentLength > s.maxBody {
		writeError(w, http.StatusRequestEntityTooLarge)
		return
	}
	status := s.receiver.Store().Status(sourceID, batch)
	if status.Status == "unknown" {
		writeError(w, http.StatusNotFound)
		return
	}
	values := r.Header.Values("X-Content-SHA256")
	ok = len(values) == 1
	if !ok || !strings.EqualFold(strings.TrimSpace(values[0]), status.SHA256) {
		writeError(w, http.StatusBadRequest)
		return
	}
	session, err := s.receiver.PrepareExisting(r.Context(), sourceID, batch)
	if err != nil {
		writeError(w, http.StatusTooManyRequests)
		return
	}
	st, err := session.WriteContent(r.Context(), r.Body, r.ContentLength)
	if err != nil {
		if errors.Is(err, ErrCapacity) || errors.Is(err, ErrBatchInProgress) {
			writeError(w, http.StatusTooManyRequests)
		} else {
			writeError(w, http.StatusBadRequest)
		}
		return
	}
	writeStatus(w, http.StatusOK, st)
}
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, sourceID string) {
	batch, ok := batchFromPath(r.URL.Path, "/v1/packages/", "")
	if !ok {
		writeError(w, http.StatusNotFound)
		return
	}
	st := s.receiver.Store().Status(sourceID, batch)
	if st.Status == "unknown" {
		writeError(w, http.StatusNotFound)
		return
	}
	writeStatus(w, http.StatusOK, st)
}
func batchFromPath(path, prefix, suffix string) (string, bool) {
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return "", false
	}
	v := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if v == "" || strings.ContainsAny(v, "/\\") || !safeBatchID.MatchString(v) {
		return "", false
	}
	return v, true
}
func writeStatus(w http.ResponseWriter, code int, status BatchStatus) { writeJSON(w, code, status) }
func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := common.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}
func writeError(w http.ResponseWriter, code int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(http.StatusText(code)))
}
