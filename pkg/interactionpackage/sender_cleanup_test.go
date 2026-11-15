package interactionpackage_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/QuantumNous/new-api/pkg/interactiontransfer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfirmedSenderCleanupCannotReencryptPublishedBatch(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	output := filepath.Join(root, "out")
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MinFreeBytes: 1})
	require.NoError(t, err)
	start := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		require.NoError(t, store.Append(interactioncapture.Event{EventID: fmt.Sprintf("synthetic-%d", i), Timestamp: start.Add(time.Duration(i+1) * time.Minute), Model: "model", Endpoint: "/v1/chat/completions", Status: "success"}))
	}
	st, err := os.Stat(store.Parts()[0])
	require.NoError(t, err)
	cfg := interactionpackage.SealConfig{RootDir: root, OutputDir: output, SourceID: "src", BatchID: "run", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Recipient: identity.Recipient(), MaxArchiveBytes: 64 << 10, MaxCiphertextBytes: st.Size() + 128}
	manifests, err := interactionpackage.SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 2)
	first, second := manifests[0], manifests[1]
	secondBefore, err := os.ReadFile(filepath.Join(output, second.ArchiveName))
	require.NoError(t, err)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := interactiontransfer.BatchStatus{Status: "ready"}
		if r.URL.Path == "/v1/packages/"+first.BatchID {
			status = interactiontransfer.BatchStatus{Status: "confirmed", SourceID: "src", BatchID: first.BatchID, SHA256: first.ArchiveSHA256, Size: first.ArchiveSize}
		}
		data, err := common.Marshal(status)
		if err != nil {
			t.Errorf("encode fixture status: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	sender, err := interactiontransfer.NewSender(interactiontransfer.SenderConfig{RelayURL: server.URL, SourceID: "src", PackageDir: output, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, sender.Reconcile(context.Background()))
	for _, suffix := range []string{".tar.zst.age", ".manifest.json", ".receipt.json", ".transfer.log"} {
		_, err := os.Stat(filepath.Join(output, first.BatchID+suffix))
		assert.True(t, os.IsNotExist(err), "sender cleanup must remove %s", suffix)
	}
	certificate, err := os.ReadFile(filepath.Join(output, first.BatchID+".manifest.json.pending"))
	require.NoError(t, err)
	var sealed interactionpackage.PackageManifest
	require.NoError(t, interactionpackage.ParseManifest(certificate, &sealed))
	assert.Equal(t, first.ArchiveSHA256, sealed.ArchiveSHA256)
	_, err = interactionpackage.SealBatches(cfg)
	require.ErrorContains(t, err, "published package artifact missing")
	for _, suffix := range []string{".tar.zst.age", ".tar.zst.age.tmp", ".manifest.json"} {
		_, err := os.Stat(filepath.Join(output, first.BatchID+suffix))
		assert.True(t, os.IsNotExist(err), "restart must not regenerate %s", suffix)
	}
	secondAfter, err := os.ReadFile(filepath.Join(output, second.ArchiveName))
	require.NoError(t, err)
	assert.Equal(t, secondBefore, secondAfter)
}
