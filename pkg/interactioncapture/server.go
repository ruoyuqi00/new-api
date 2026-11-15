package interactioncapture

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/common"
)

const maxEventBatchBytes = 8 << 20

// ServeHTTP accepts collector events without logging or rewriting body text.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s == nil || r == nil {
		writeCollectorError(w, http.StatusInternalServerError)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		writeCollectorJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/events":
		s.handleEvents(w, r)
	case r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/stats"):
		writeCollectorJSON(w, http.StatusOK, s.Snapshot())
	default:
		writeCollectorError(w, http.StatusNotFound)
	}
}

func (s *Store) handleEvents(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, maxEventBatchBytes)
	var events []Event
	if err := common.DecodeJson(body, &events); err != nil || len(events) == 0 {
		writeCollectorError(w, http.StatusBadRequest)
		return
	}
	for _, event := range events {
		if err := ValidateEvent(event); err != nil || !s.cfg.Window.Start.IsZero() && !s.cfg.Window.Contains(event.Timestamp) {
			writeCollectorError(w, http.StatusBadRequest)
			return
		}
	}
	if err := s.AppendBatch(events); err != nil {
		if errors.Is(err, ErrCapacity) {
			writeCollectorError(w, http.StatusInsufficientStorage)
			return
		}
		writeCollectorError(w, http.StatusInternalServerError)
		return
	}
	writeCollectorJSON(w, http.StatusAccepted, map[string]int{"accepted": len(events)})
}

func writeCollectorJSON(w http.ResponseWriter, code int, value any) {
	b, err := common.Marshal(value)
	if err != nil {
		writeCollectorError(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func writeCollectorError(w http.ResponseWriter, code int) {
	http.Error(w, http.StatusText(code), code)
}
