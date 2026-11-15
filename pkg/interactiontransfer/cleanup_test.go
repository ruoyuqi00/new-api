package interactiontransfer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSenderLoadConfigUsesArchiveLimit(t *testing.T) {
	for key, value := range map[string]string{"INTERACTION_PACKAGE_RELAY_URL": "https://relay.invalid", "INTERACTION_PACKAGE_SOURCE_ID": "source-a", "INTERACTION_PACKAGE_DIR": t.TempDir(), "INTERACTION_PACKAGE_CA_FILE": "ca", "INTERACTION_PACKAGE_CLIENT_CERT_FILE": "cert", "INTERACTION_PACKAGE_CLIENT_KEY_FILE": "key", "INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES": "2147483648"} {
		t.Setenv(key, value)
	}
	cfg, err := LoadConfigFromEnv()
	require.NoError(t, err)
	assert.Equal(t, int64(2147483648), cfg.MaxBytes)
	t.Setenv("INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES", "-1")
	_, err = LoadConfigFromEnv()
	assert.Error(t, err)
}

func TestReconcileResumesCleanupWithoutArchive(t *testing.T) {
	for _, anchor := range []string{"manifest", "receipt"} {
		t.Run(anchor, func(t *testing.T) {
			dir := t.TempDir()
			archive, manifestPath := testPackage(t, dir, "batch-a", []byte("cipher"))
			data, err := os.ReadFile(manifestPath)
			require.NoError(t, err)
			var manifest interactionpackage.PackageManifest
			require.NoError(t, common.Unmarshal(data, &manifest))
			status := BatchStatus{Status: "confirmed", SourceID: "source-a", BatchID: "batch-a", SHA256: manifest.ArchiveSHA256, Size: manifest.ArchiveSize}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/packages/batch-a", r.URL.Path)
				body, marshalErr := common.Marshal(status)
				require.NoError(t, marshalErr)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			sender, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
			require.NoError(t, err)
			require.NoError(t, sender.writeReceipt(manifest, status))
			require.NoError(t, os.Remove(archive))
			if anchor == "receipt" {
				require.NoError(t, os.Remove(manifestPath))
			}
			require.NoError(t, sender.Reconcile(context.Background()))
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestReconcileRetainsOrphanMetadataWithoutBoundConfirmation(t *testing.T) {
	for _, state := range []string{"ready", "wrong-source", "wrong-hash", "missing-binding"} {
		t.Run(state, func(t *testing.T) {
			dir := t.TempDir()
			archive, manifestPath := testPackage(t, dir, "batch-a", []byte("cipher"))
			data, err := os.ReadFile(manifestPath)
			require.NoError(t, err)
			var manifest interactionpackage.PackageManifest
			require.NoError(t, common.Unmarshal(data, &manifest))
			status := BatchStatus{Status: "confirmed", SourceID: "source-a", BatchID: "batch-a", SHA256: manifest.ArchiveSHA256, Size: manifest.ArchiveSize}
			switch state {
			case "ready":
				status.Status = "ready"
			case "wrong-source":
				status.SourceID = "source-b"
			case "wrong-hash":
				status.SHA256 = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
			case "missing-binding":
				status.Size = 0
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, marshalErr := common.Marshal(status)
				require.NoError(t, marshalErr)
				_, _ = w.Write(body)
			}))
			defer server.Close()
			sender, err := NewSender(SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
			require.NoError(t, err)
			require.NoError(t, os.Remove(archive))
			require.NoError(t, sender.Reconcile(context.Background()))
			_, err = os.Stat(manifestPath)
			assert.NoError(t, err)
		})
	}
}

func TestReconcileDoesNotFollowOrphanManifestSymlink(t *testing.T) {
	dir := t.TempDir()
	foreign := filepath.Join(t.TempDir(), "foreign.json")
	require.NoError(t, os.WriteFile(foreign, []byte("retained"), 0600))
	if err := os.Symlink(foreign, filepath.Join(dir, "batch-a.manifest.json")); err != nil {
		t.Skip("symlinks unavailable")
	}
	sender, err := NewSender(SenderConfig{RelayURL: "https://relay.invalid", SourceID: "source-a", PackageDir: dir, HTTPClient: http.DefaultClient, TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, sender.Reconcile(context.Background()))
	data, err := os.ReadFile(foreign)
	require.NoError(t, err)
	assert.Equal(t, "retained", string(data))
}
