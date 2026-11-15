package interactiontransfer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReconcileCleansOnlyConfirmedBatch(t *testing.T) {
	dir := t.TempDir()
	confirmed, confirmedManifest := testPackage(t, dir, "confirmed", []byte("one"))
	pending, _ := testPackage(t, dir, "pending", []byte("two"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "confirmed.receipt.json"), []byte("receipt"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "confirmed.transfer.log"), []byte("log"), 0600))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if filepath.Base(r.URL.Path) == "confirmed" {
			_, _ = w.Write([]byte(`{"status":"confirmed","source_id":"source-a","batch_id":"confirmed","archive_sha256":"7692c3ad3540bb803c020b3aee66cd8887123234ea0c6e7143c0add73ff431ed","archive_size":3}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"pending"}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, s.Reconcile(context.Background()))
	_, err = os.Stat(confirmed)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(dir, "confirmed.receipt.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(dir, "confirmed.transfer.log"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(confirmedManifest)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(pending)
	require.NoError(t, err)
}

func TestSenderConfigHasNoProviderSettings(t *testing.T) {
	_, err := NewSender(SenderConfig{RelayURL: "https://relay.invalid", SourceID: "source-a", PackageDir: t.TempDir(), HTTPClient: http.DefaultClient})
	require.Error(t, err)
}

func TestReconcileRetainsBatchWhenConfirmedResponseDoesNotBind(t *testing.T) {
	dir := t.TempDir()
	archive, _ := testPackage(t, dir, "batch-a", []byte("one"))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"confirmed","source_id":"other","batch_id":"other","archive_sha256":"bad","archive_size":99}`))
	}))
	defer server.Close()
	s, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, s.Reconcile(context.Background()))
	_, err = os.Stat(archive)
	require.NoError(t, err)
}
