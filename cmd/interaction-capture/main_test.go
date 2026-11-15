package main

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpiredWindowNeverOpensListener(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	t.Setenv("INTERACTION_CAPTURE_START_AT", now.Add(-48*time.Hour).Format(time.RFC3339))
	t.Setenv("INTERACTION_CAPTURE_END_AT", now.Add(-24*time.Hour).Format(time.RFC3339))
	t.Setenv("INTERACTION_CAPTURE_LISTEN", "invalid")
	require.NoError(t, run())
}

func collectorFixture(t *testing.T) (interactioncapture.Window, age.Recipient) {
	t.Helper()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	t.Setenv("INTERACTION_CAPTURE_RECIPIENT", identity.Recipient().String())
	t.Setenv("INTERACTION_CAPTURE_ROOT_DIR", filepath.Join(t.TempDir(), "raw"))
	t.Setenv("INTERACTION_PACKAGE_DIR", filepath.Join(t.TempDir(), "packages"))
	t.Setenv("INTERACTION_PACKAGE_SOURCE_ID", "src")
	t.Setenv("INTERACTION_PACKAGE_BATCH_ID", "day-run")
	t.Setenv("INTERACTION_CAPTURE_TIMEZONE", "UTC")
	t.Setenv("INTERACTION_CAPTURE_MAX_DISK_BYTES", strconv.Itoa(1<<20))
	t.Setenv("INTERACTION_CAPTURE_MIN_FREE_BYTES", "1")
	start := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	return interactioncapture.Window{Start: start, End: start.Add(24 * time.Hour)}, identity.Recipient()
}

func TestCollectorHonorsConfiguredDiskBudget(t *testing.T) {
	w, _ := collectorFixture(t)
	t.Setenv("INTERACTION_CAPTURE_MAX_DISK_BYTES", "1")
	store, _, err := loadStore(w)
	require.NoError(t, err)
	err = store.Append(interactioncapture.Event{Timestamp: w.Start, Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "synthetic"})
	require.ErrorIs(t, err, interactioncapture.ErrCapacity)
}

func TestCollectorRejectsInvalidCapacityConfiguration(t *testing.T) {
	for _, name := range []string{"INTERACTION_CAPTURE_MAX_DISK_BYTES", "INTERACTION_CAPTURE_MIN_FREE_BYTES", "INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES", "INTERACTION_PACKAGE_MAX_CIPHERTEXT_BYTES"} {
		t.Run(name, func(t *testing.T) {
			w, _ := collectorFixture(t)
			t.Setenv(name, "invalid")
			_, _, err := loadStore(w)
			require.Error(t, err)
		})
	}
}

func TestCollectorRequiresPackageDestinationBeforeAcceptingEvents(t *testing.T) {
	w, _ := collectorFixture(t)
	t.Setenv("INTERACTION_PACKAGE_DIR", "")
	_, _, err := loadStore(w)
	require.Error(t, err)
}

func TestCollectorSealsEveryBatchWithinConfiguredBound(t *testing.T) {
	w, recipient := collectorFixture(t)
	store, _, err := loadStore(w)
	require.NoError(t, err)
	assert.Equal(t, "UTC", store.Snapshot().Timezone)
	for i := 0; i < 3; i++ {
		require.NoError(t, store.Append(interactioncapture.Event{Timestamp: w.Start.Add(time.Duration(i) * time.Minute), Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "synthetic"}))
	}
	parts := store.Parts()
	st, err := os.Stat(parts[0])
	require.NoError(t, err)
	t.Setenv("INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES", strconv.Itoa(64<<10))
	t.Setenv("INTERACTION_PACKAGE_MAX_CIPHERTEXT_BYTES", strconv.FormatInt(st.Size()+128, 10))
	require.NoError(t, sealWindow(w, recipient))
	files, err := filepath.Glob(filepath.Join(os.Getenv("INTERACTION_PACKAGE_DIR"), "*.manifest.json"))
	require.NoError(t, err)
	require.Len(t, files, 3)
	for _, path := range files {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var manifest interactionpackage.PackageManifest
		require.NoError(t, common.Unmarshal(data, &manifest))
		assert.LessOrEqual(t, manifest.ArchiveSize, int64(64<<10))
	}
}

func TestCollectorHTTPDiagnosticsDoNotLogPeerAddresses(t *testing.T) {
	server := newCollectorServer(nil)
	require.NotNil(t, server.ErrorLog)
	assert.Equal(t, io.Discard, server.ErrorLog.Writer())
}
