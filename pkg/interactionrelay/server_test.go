package interactionrelay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func TestServerHealthFixedBody(t *testing.T) {
	s, err := NewServer(Config{RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "203.0.113.7:1234"
	s.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "203.0.113.7") {
		t.Fatalf("unexpected health response: %d %q", rr.Code, rr.Body.String())
	}
}

func TestServerCanonicalContentHashHeaderAndTrailingJSON(t *testing.T) {
	body := []byte("server-body")
	r, err := NewReceiver(Config{RootDir: t.TempDir(), Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{receiver: r, maxBody: 1 << 20}
	m := relayManifest("source-a", "batch-server", body)
	if _, err := r.Prepare(WithSource(context.Background(), "source-a"), m); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/v1/packages/batch-server/content", bytes.NewReader(body))
	req = req.WithContext(WithSource(req.Context(), "source-a"))
	h := sha256.Sum256(body)
	req.Header.Set("X-Content-SHA256", hex.EncodeToString(h[:]))
	rr := httptest.NewRecorder()
	s.handleContent(rr, req, "source-a")
	if rr.Code != http.StatusOK {
		t.Fatalf("canonical hash header rejected: %d %s", rr.Code, rr.Body.String())
	}

	trailing := httptest.NewRequest(http.MethodPost, "/v1/packages", strings.NewReader(mustJSON(m)+"{}"))
	trailing = trailing.WithContext(WithSource(trailing.Context(), "source-a"))
	trr := httptest.NewRecorder()
	s.handleManifest(trr, trailing, "source-a")
	if trr.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON accepted: %d", trr.Code)
	}
}

func mustJSON(v any) string {
	b, err := common.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
