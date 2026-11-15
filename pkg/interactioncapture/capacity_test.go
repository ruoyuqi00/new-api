package interactioncapture

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreCapacityRetainsExistingFilesAfterRestart(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	store, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient()})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "retained"}
	require.NoError(t, store.AppendBatch([]Event{event}))
	part := store.Parts()[0]
	before, err := os.ReadFile(part)
	require.NoError(t, err)
	store, err = NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MaxDiskBytes: 1024})
	require.NoError(t, err)
	event.EventID = "second"
	assert.ErrorIs(t, store.AppendBatch([]Event{event}), ErrCapacity)
	after, err := os.ReadFile(part)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, int64(1), store.Snapshot().TotalRequests)
	assert.Equal(t, int64(1), store.Snapshot().Dropped["capacity"])
}

func TestStoreCapacityIncludesPackageStagingOutsideCaptureRoot(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	packages := t.TempDir()
	staging := filepath.Join(packages, "batch.tar.zst.age.tmp")
	require.NoError(t, os.WriteFile(staging, make([]byte, 8192), 0600))
	store, err := NewStore(StoreConfig{RootDir: t.TempDir(), PackageDir: packages, SourceID: "src", Recipient: identity.Recipient(), MaxDiskBytes: 8192})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	assert.ErrorIs(t, store.AppendBatch([]Event{event}), ErrCapacity)
	assert.Empty(t, store.Parts())
	_, err = os.Stat(staging)
	assert.NoError(t, err)
}

func TestStoreCapacityPreservesFreeSpaceReserve(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	store, err := NewStore(StoreConfig{RootDir: t.TempDir(), SourceID: "src", Recipient: identity.Recipient(), MinFreeBytes: math.MaxInt64})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	assert.ErrorIs(t, store.AppendBatch([]Event{event}), ErrCapacity)
	assert.Empty(t, store.Parts())
}

func TestStoreCapacityReservesSpaceForSealedArchive(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	store, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MaxDiskBytes: 16 << 10})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	assert.ErrorIs(t, store.AppendBatch([]Event{event}), ErrCapacity)
	assert.Empty(t, store.Parts())
	assert.Equal(t, int64(0), store.Snapshot().TotalRequests)
}

func TestStoreCapacityRollbackReleasesBudgetForRetry(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	store, err := NewStore(StoreConfig{RootDir: t.TempDir(), SourceID: "src", Recipient: identity.Recipient(), MaxDiskBytes: 32 << 10, MaxPartBytes: 1024})
	require.NoError(t, err)
	first := Event{EventID: "first", Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	second := first
	second.EventID = "second"
	second.RequestText = string(make([]byte, 2048))
	assert.ErrorIs(t, store.AppendBatch([]Event{first, second}), ErrCapacity)
	assert.Empty(t, store.Parts())
	require.NoError(t, store.AppendBatch([]Event{first}))
	assert.Equal(t, int64(1), store.Snapshot().TotalRequests)
}

func TestStoreRestartsWithPartJournalWithoutRewritingLegacyIndex(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "src"), 0700))
	index := filepath.Join(root, "src", "event_ids.json")
	legacy := []byte(`{"legacy":true}`)
	require.NoError(t, os.WriteFile(index, legacy, 0600))
	store, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient()})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	require.NoError(t, store.AppendBatch([]Event{event}))
	data, err := os.ReadFile(index)
	require.NoError(t, err)
	assert.Equal(t, legacy, data)
	// Simulate a crash after the committed part journal but before summary update.
	require.NoError(t, os.Remove(filepath.Join(root, "src", "2026-11-15", "summary.json")))
	store, err = NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient()})
	require.NoError(t, err)
	require.NoError(t, store.AppendBatch([]Event{event}))
	assert.Len(t, store.Parts(), 1)
	assert.Equal(t, int64(1), store.Snapshot().TotalRequests)
	data, err = os.ReadFile(filepath.Join(root, "src", "2026-11-15", "summary.json"))
	require.NoError(t, err)
	var summary Summary
	require.NoError(t, common.Unmarshal(data, &summary))
	assert.Equal(t, int64(1), summary.TotalRequests)
}

func TestStoreDoesNotCreateCumulativeEventIndex(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	store, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient()})
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	require.NoError(t, store.AppendBatch([]Event{event}))
	_, err = os.Stat(filepath.Join(root, "src", "event_ids.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestStoreRollbackPreservesCommittedDedupAndAllowsRetryAfterRestart(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	cfg := StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MaxPartBytes: 1024}
	store, err := NewStore(cfg)
	require.NoError(t, err)
	first := Event{EventID: "first", Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	require.NoError(t, store.AppendBatch([]Event{first}))
	second := first
	second.EventID = "second"
	oversized := second
	oversized.EventID = "oversized"
	oversized.RequestText = string(make([]byte, 2048))
	assert.ErrorIs(t, store.AppendBatch([]Event{second, oversized}), ErrCapacity)
	store, err = NewStore(cfg)
	require.NoError(t, err)
	require.NoError(t, store.AppendBatch([]Event{first, second}))
	assert.Len(t, store.Parts(), 2)
	assert.Equal(t, int64(2), store.Snapshot().TotalRequests)
}

func TestStoreRestartDiscardsSummaryAfterRollbackRemovedAllParts(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	cfg := StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient()}
	store, err := NewStore(cfg)
	require.NoError(t, err)
	event := Event{EventID: "first", Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success"}
	require.NoError(t, store.AppendBatch([]Event{event}))
	dateDir := filepath.Join(root, "src", "2026-11-15")
	// A crash during rollback can leave the aggregate after deleting its journals.
	require.NoError(t, os.Remove(filepath.Join(dateDir, "part-000001.jsonl.zst.age")))
	require.NoError(t, os.Remove(filepath.Join(dateDir, "part-000001.json")))
	store, err = NewStore(cfg)
	require.NoError(t, err)
	assert.Empty(t, store.Parts())
	assert.Equal(t, int64(0), store.Snapshot().TotalRequests)
	_, err = os.Stat(filepath.Join(dateDir, "summary.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, store.AppendBatch([]Event{event}))
	assert.Len(t, store.Parts(), 1)
	assert.Equal(t, int64(1), store.Snapshot().TotalRequests)
}
