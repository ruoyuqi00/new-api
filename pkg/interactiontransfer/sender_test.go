package interactiontransfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/stretchr/testify/require"
)

func testPackage(t *testing.T, dir, batch string, body []byte) (string, string) {
	t.Helper()
	archive := filepath.Join(dir, batch+".tar.zst.age")
	require.NoError(t, os.WriteFile(archive, body, 0600))
	h := sha256.Sum256(body)
	m := interactionpackage.PackageManifest{SchemaVersion: 1, SourceID: "source-a", BatchID: batch, WindowStart: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), WindowEnd: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), ArchiveName: batch + ".tar.zst.age", ArchiveSize: int64(len(body)), ArchiveSHA256: hex.EncodeToString(h[:]), Parts: []interactionpackage.Part{{Name: "2026-11-15/part-000001.jsonl.zst.age", Date: "2026-11-15", Sequence: 1, Size: 1, SHA256: hex.EncodeToString(h[:])}}, Summaries: []string{"2026-11-15/summary.json"}}
	manifest, err := common.Marshal(m)
	require.NoError(t, err)
	manifestPath := filepath.Join(dir, batch+".manifest.json")
	require.NoError(t, os.WriteFile(manifestPath, manifest, 0600))
	return archive, manifestPath
}

func TestSubmitNegotiatesThenStreamsExactBody(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("sealed ciphertext"))
	var got []byte
	var gotManifest interactionpackage.PackageManifest
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("X-Source-ID"))
		if r.Method == http.MethodPost {
			require.NoError(t, common.DecodeJson(r.Body, &gotManifest))
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
			return
		}
		got, _ = io.ReadAll(r.Body)
		require.Equal(t, int64(len(got)), r.ContentLength)
		_, _ = w.Write([]byte(`{"status":"ready","source_id":"source-a","batch_id":"batch-a","archive_sha256":"052dbf61721118e0a7581ebea9d34ec9fcc904f2f173a73f39e9c14f9c91c4a7","archive_size":17}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, s.Submit(context.Background(), archive))
	require.Equal(t, "batch-a", gotManifest.BatchID)
	require.Equal(t, []byte("sealed ciphertext"), got)
}

func TestSubmitRejectsMutationDuringStreaming(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("original"))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			require.NoError(t, os.WriteFile(archive, []byte("replacement"), 0600))
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
			return
		}
		_, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.Error(t, s.Submit(context.Background(), archive))
}

func TestSubmitRetainsPackageOnRelayOutage(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("cipher"))
	s, err := NewSender(SenderConfig{RelayURL: "https://127.0.0.1:1", SourceID: "source-a", PackageDir: dir, HTTPClient: &http.Client{Timeout: 50 * time.Millisecond}, TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.Error(t, s.Submit(context.Background(), archive))
	_, err = os.Stat(archive)
	require.NoError(t, err)
}

func TestSubmitRejectsDifferentHashResponse(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("cipher"))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"status":"rejected"}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.Error(t, s.Submit(context.Background(), archive))
	_, err = os.Stat(archive)
	require.NoError(t, err)
}

func TestSubmitDoesNotPersistReceiptForUnboundReadyResponse(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("cipher"))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.Error(t, s.Submit(context.Background(), archive))
	_, err = os.Stat(filepath.Join(dir, "batch-a.receipt.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestNewSenderRejectsNonHTTPSEvenWithInjectedClient(t *testing.T) {
	_, err := NewSender(SenderConfig{RelayURL: "http://relay.invalid", SourceID: "source-a", PackageDir: t.TempDir(), HTTPClient: http.DefaultClient, TestOnlyHTTPClient: true})
	require.Error(t, err)
}

func TestSubmitRejectsManifestForAnotherSource(t *testing.T) {
	dir := t.TempDir()
	archive, manifestPath := testPackage(t, dir, "batch-a", []byte("cipher"))
	data, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	data = []byte(strings.Replace(string(data), `"source_id":"source-a"`, `"source_id":"source-b"`, 1))
	require.NoError(t, os.WriteFile(manifestPath, data, 0600))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("must not contact relay") }))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.Error(t, s.Submit(context.Background(), archive))
}
