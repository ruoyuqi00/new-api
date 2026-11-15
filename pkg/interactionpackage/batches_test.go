package interactionpackage

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func batchFixture(t *testing.T, count int) (SealConfig, *age.X25519Identity) {
	t.Helper()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	start := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MinFreeBytes: 1})
	require.NoError(t, err)
	for i := 0; i < count; i++ {
		require.NoError(t, store.Append(interactioncapture.Event{EventID: fmt.Sprintf("local-%d", i), Timestamp: start.Add(time.Duration(i+1) * time.Minute), Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "synthetic", ResponseText: "fixture", InputBytes: 9, OutputBytes: 7}))
	}
	parts := store.Parts()
	require.Len(t, parts, count)
	st, err := os.Stat(parts[0])
	require.NoError(t, err)
	return SealConfig{RootDir: root, OutputDir: filepath.Join(root, "out"), SourceID: "src", BatchID: "day-run", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Recipient: identity.Recipient(), MaxArchiveBytes: 64 << 10, MaxCiphertextBytes: st.Size() + 128}, identity
}

func TestSealBatchesBoundedUniqueAndRestartIdempotent(t *testing.T) {
	cfg, identity := batchFixture(t, 3)
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 3)
	seen := map[string]bool{}
	archives := map[string][]byte{}
	var requests int64
	for _, manifest := range manifests {
		assert.NotEqual(t, cfg.BatchID, manifest.BatchID)
		assert.LessOrEqual(t, manifest.ArchiveSize, cfg.MaxArchiveBytes)
		data, err := common.Marshal(manifest)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "event_ids")
		assert.NotContains(t, string(data), "local-")
		var parsed PackageManifest
		require.NoError(t, ParseManifest(data, &parsed))
		for _, part := range manifest.Parts {
			assert.False(t, seen[part.Name], "raw part delivered twice")
			seen[part.Name] = true
		}
		archivePath := filepath.Join(cfg.OutputDir, manifest.ArchiveName)
		archive, err := os.ReadFile(archivePath)
		require.NoError(t, err)
		archives[manifest.ArchiveName] = archive
		decrypted, err := age.Decrypt(bytes.NewReader(archive), identity)
		require.NoError(t, err)
		decoder, err := zstd.NewReader(decrypted)
		require.NoError(t, err)
		tr := tar.NewReader(decoder)
		for {
			header, err := tr.Next()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			if filepath.Base(header.Name) != "summary.json" {
				continue
			}
			data, err := io.ReadAll(tr)
			require.NoError(t, err)
			var summary interactioncapture.Summary
			require.NoError(t, common.Unmarshal(data, &summary))
			assert.EqualValues(t, len(manifest.Parts), summary.UnsealedParts)
			assert.EqualValues(t, len(manifest.Parts), summary.TotalRequests)
			assert.EqualValues(t, summary.TotalRequests*9, summary.InputBytes)
			assert.EqualValues(t, summary.TotalRequests*7, summary.OutputBytes)
			assert.EqualValues(t, summary.TotalRequests, summary.Models["model"].Requests)
			requests += summary.TotalRequests
		}
		decoder.Close()
	}
	assert.Len(t, seen, 3)
	assert.EqualValues(t, 3, requests)
	again, err := SealBatches(cfg)
	require.NoError(t, err)
	assert.Equal(t, manifests, again)
	for name, before := range archives {
		after, err := os.ReadFile(filepath.Join(cfg.OutputDir, name))
		require.NoError(t, err)
		assert.Equal(t, before, after, "restart must reuse encrypted artifact")
	}
	path := filepath.Join(cfg.OutputDir, manifests[0].ArchiveName)
	require.NoError(t, os.WriteFile(path, []byte("corrupt"), 0600))
	_, err = SealBatches(cfg)
	require.Error(t, err, "reconciliation must verify archive hash")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "corrupt", string(data), "completed package is never overwritten")
}

func TestSealBatchesRecoversCertifiedPublicationWithoutReencrypting(t *testing.T) {
	for _, stage := range []string{"archive-staged", "archive-published"} {
		t.Run(stage, func(t *testing.T) {
			cfg, _ := batchFixture(t, 1)
			manifests, err := SealBatches(cfg)
			require.NoError(t, err)
			require.Len(t, manifests, 1)
			manifest := manifests[0]
			manifestPath := filepath.Join(cfg.OutputDir, manifest.BatchID+".manifest.json")
			archivePath := filepath.Join(cfg.OutputDir, manifest.ArchiveName)
			before, err := os.ReadFile(archivePath)
			require.NoError(t, err)
			// The local certificate must already exist before eligibility. Remove
			// only the visible manifest to model interruption before publication.
			certificate, err := os.ReadFile(manifestPath + ".pending")
			require.NoError(t, err)
			visible, err := os.ReadFile(manifestPath)
			require.NoError(t, err)
			assert.Equal(t, visible, certificate)
			require.NoError(t, os.Remove(manifestPath))
			if stage == "archive-staged" {
				require.NoError(t, os.Rename(archivePath, archivePath+".tmp"))
			}
			recovered, err := SealBatches(cfg)
			require.NoError(t, err)
			assert.Equal(t, manifests, recovered)
			after, err := os.ReadFile(archivePath)
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})
	}
}

func TestSealBatchesCleanedPublicationCannotRegenerateCiphertext(t *testing.T) {
	for _, laterStage := range []string{"ready", "certified-staging", "uncertified-staging"} {
		t.Run(laterStage, func(t *testing.T) {
			cfg, _ := batchFixture(t, 2)
			manifests, err := SealBatches(cfg)
			require.NoError(t, err)
			require.Len(t, manifests, 2)
			firstManifest := filepath.Join(cfg.OutputDir, manifests[0].BatchID+".manifest.json")
			firstArchive := filepath.Join(cfg.OutputDir, manifests[0].ArchiveName)
			secondManifest := filepath.Join(cfg.OutputDir, manifests[1].BatchID+".manifest.json")
			secondArchive := filepath.Join(cfg.OutputDir, manifests[1].ArchiveName)
			secondBytes, err := os.ReadFile(secondArchive)
			require.NoError(t, err)
			if laterStage != "ready" {
				require.NoError(t, os.Remove(secondManifest))
				require.NoError(t, os.Rename(secondArchive, secondArchive+".tmp"))
				secondArchive += ".tmp"
			}
			if laterStage == "uncertified-staging" {
				require.NoError(t, os.Remove(secondManifest+".pending"))
			}
			// Sender cleanup removes eligible artifacts after authenticated
			// confirmation, but packaging must retain its local certification.
			require.NoError(t, os.Remove(firstArchive))
			require.NoError(t, os.Remove(firstManifest))
			_, err = SealBatches(cfg)
			require.ErrorContains(t, err, "published package artifact missing")
			_, err = os.Stat(firstArchive)
			assert.True(t, os.IsNotExist(err), "a published BatchID must never be re-encrypted")
			_, err = os.Stat(firstManifest)
			assert.True(t, os.IsNotExist(err))
			certificate, err := os.ReadFile(firstManifest + ".pending")
			require.NoError(t, err)
			var certified PackageManifest
			require.NoError(t, ParseManifest(certificate, &certified))
			assert.Equal(t, manifests[0].ArchiveSHA256, certified.ArchiveSHA256)
			after, err := os.ReadFile(secondArchive)
			require.NoError(t, err)
			assert.Equal(t, secondBytes, after, "later batch progress must survive unchanged")
		})
	}
}

func TestSealBatchesOldJournalCannotRegeneratePreviouslyPublishedBatch(t *testing.T) {
	cfg, _ := batchFixture(t, 2)
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	journalPath := filepath.Join(cfg.OutputDir, ".src.packaging.json")
	data, err := os.ReadFile(journalPath)
	require.NoError(t, err)
	var journal packagingJournal
	require.NoError(t, common.Unmarshal(data, &journal))
	journal.SchemaVersion = 1 // The older format did not retain certificates.
	data, err = common.Marshal(journal)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(journalPath, data, 0600))
	for _, suffix := range []string{".tar.zst.age", ".manifest.json", ".manifest.json.pending"} {
		require.NoError(t, os.Remove(filepath.Join(cfg.OutputDir, manifests[0].BatchID+suffix)))
	}
	_, err = SealBatches(cfg)
	require.ErrorContains(t, err, "journal conflicts")
	_, err = os.Stat(filepath.Join(cfg.OutputDir, manifests[0].ArchiveName))
	assert.True(t, os.IsNotExist(err))
}

type publicationGateRecipient struct {
	age.Recipient
	manifestPath string
}

func (r publicationGateRecipient) Wrap(key []byte) ([]*age.Stanza, error) {
	// Simulate another filesystem actor occupying the final destination after
	// reconciliation, so publication must stop before the manifest is eligible.
	if err := os.Mkdir(r.manifestPath, 0700); err != nil {
		return nil, err
	}
	return r.Recipient.Wrap(key)
}

func TestSealPersistsCertificateBeforeManifestEligibility(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	manifestPath := filepath.Join(cfg.OutputDir, cfg.BatchID+".manifest.json")
	recipient := cfg.Recipient
	cfg.Recipient = publicationGateRecipient{Recipient: recipient, manifestPath: manifestPath}
	_, err := Seal(cfg)
	require.Error(t, err, "the occupied destination must prevent eligibility")
	certificate, err := os.ReadFile(manifestPath + ".pending")
	require.NoError(t, err, "certification must be durable before publication is attempted")
	var sealed PackageManifest
	require.NoError(t, ParseManifest(certificate, &sealed))
	archivePath := filepath.Join(cfg.OutputDir, sealed.ArchiveName)
	before, err := os.ReadFile(archivePath)
	require.NoError(t, err)
	require.NoError(t, os.Remove(manifestPath))
	cfg.Recipient = recipient
	recovered, err := Seal(cfg)
	require.NoError(t, err)
	assert.Equal(t, sealed.ArchiveSHA256, recovered.ArchiveSHA256)
	after, err := os.ReadFile(archivePath)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestSealBatchesRejectsSourceMetadataChangesAfterPlanning(t *testing.T) {
	cfg, _ := batchFixture(t, 2)
	first, err := SealBatches(cfg)
	require.NoError(t, err)
	path := filepath.Join(cfg.RootDir, "src", "2026-11-15", "part-000001.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(data, '\n'), 0600))
	_, err = SealBatches(cfg)
	require.ErrorContains(t, err, "journal conflicts")
	for _, manifest := range first {
		_, err := os.Stat(filepath.Join(cfg.OutputDir, manifest.ArchiveName))
		require.NoError(t, err)
	}
}

func TestSealBatchesChangedRunLabelCannotDuplicateSourceParts(t *testing.T) {
	cfg, _ := batchFixture(t, 2)
	first, err := SealBatches(cfg)
	require.NoError(t, err)
	cfg.BatchID = "another-label"
	second, err := SealBatches(cfg)
	require.NoError(t, err)
	assert.Equal(t, first, second)
	files, err := filepath.Glob(filepath.Join(cfg.OutputDir, "*.manifest.json"))
	require.NoError(t, err)
	assert.Len(t, files, 2)
}

func TestSealBatchesMissingJournalCannotRepackageCompletedParts(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	first, err := SealBatches(cfg)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(cfg.OutputDir, ".src.packaging.json")))
	_, err = SealBatches(cfg)
	require.Error(t, err)
	files, err := filepath.Glob(filepath.Join(cfg.OutputDir, "*.manifest.json"))
	require.NoError(t, err)
	assert.Len(t, files, len(first))
}

func TestSealBatchesSourceModelTotalsMustMatchCommittedParts(t *testing.T) {
	cfg, _ := batchFixture(t, 2)
	path := filepath.Join(cfg.RootDir, "src", "2026-11-15", "summary.json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var summary interactioncapture.Summary
	require.NoError(t, common.Unmarshal(data, &summary))
	summary.Models = map[string]interactioncapture.ModelSummary{"other-model": {Requests: 2, InputBytes: 18, OutputBytes: 14}}
	data, err = common.Marshal(summary)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = SealBatches(cfg)
	require.Error(t, err, "per-package model totals must agree with committed source totals")
}

func TestSealBatchesLegacyPartMetadataCanSealButCannotSplit(t *testing.T) {
	cfg, _ := batchFixture(t, 2)
	for i := 1; i <= 2; i++ {
		path := filepath.Join(cfg.RootDir, "src", "2026-11-15", fmt.Sprintf("part-%06d.json", i))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var raw map[string]any
		require.NoError(t, common.Unmarshal(data, &raw))
		delete(raw, "summary")
		data, err = common.Marshal(raw)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0600))
	}
	_, err := SealBatches(cfg)
	require.ErrorContains(t, err, "requires complete per-part summary")
	cfg.MaxCiphertextBytes = 64 << 10
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 1)
	assert.Len(t, manifests[0].Parts, 2)
}

func TestSealBatchesRejectsOversizeBeforePublishing(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	cfg.MaxCiphertextBytes = 1
	_, err := SealBatches(cfg)
	require.Error(t, err)
	files, err := filepath.Glob(filepath.Join(cfg.OutputDir, "*.age"))
	require.NoError(t, err)
	assert.Empty(t, files)
	parts, err := filepath.Glob(filepath.Join(cfg.RootDir, "src", "*", "*.age"))
	require.NoError(t, err)
	assert.Len(t, parts, 1)
}

func TestSealBatchesPartitionsUsingArchiveLimitAlone(t *testing.T) {
	cfg, _ := batchFixture(t, 3)
	cfg.MaxCiphertextBytes = 64 << 10
	cfg.MaxArchiveBytes = 12000
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 3)
	for _, manifest := range manifests {
		assert.LessOrEqual(t, manifest.ArchiveSize, cfg.MaxArchiveBytes)
	}
}

func TestSealBatchesShanghaiMidnightIncludesOnlyTheSelectedDay(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	start := time.Date(2026, 11, 15, 0, 0, 0, 0, loc)
	root := t.TempDir()
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), Timezone: loc, MinFreeBytes: 1})
	require.NoError(t, err)
	require.NoError(t, store.Append(interactioncapture.Event{Timestamp: start, Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "synthetic"}))
	cfg := SealConfig{RootDir: root, OutputDir: filepath.Join(root, "out"), SourceID: "src", BatchID: "midnight", WindowStart: start.UTC(), WindowEnd: start.Add(24 * time.Hour).UTC(), Timezone: loc, Recipient: identity.Recipient()}
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 1)
	require.Len(t, manifests[0].Parts, 1)
	assert.Equal(t, "2026-11-15", manifests[0].Parts[0].Date)
	data, err := common.Marshal(manifests[0])
	require.NoError(t, err)
	var parsed PackageManifest
	require.NoError(t, ParseManifest(data, &parsed), "RFC3339 round-trip must retain the Shanghai partition offset")
	cfg.WindowStart, cfg.WindowEnd = start.Add(-24*time.Hour).UTC(), start.UTC()
	cfg.OutputDir = filepath.Join(root, "excluded")
	_, err = SealBatches(cfg)
	require.Error(t, err, "the midnight ending this half-open day belongs to the next day")
}

func TestSealBatchesUsesExplicitTimezoneAtMidnight(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	// The fixture's one event is 08:01 Shanghai, inside this half-open day.
	cfg.WindowStart = time.Date(2026, 11, 15, 0, 0, 0, 0, loc).UTC()
	cfg.WindowEnd = cfg.WindowStart.Add(24 * time.Hour)
	cfg.Timezone = loc
	// Source summary's timezone must agree; fixed-offset RFC3339 parsing alone
	// must never silently select a different date partition.
	_, err = SealBatches(cfg)
	require.Error(t, err)
	cfg.Timezone = time.UTC
	cfg.WindowStart = time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	cfg.WindowEnd = cfg.WindowStart.Add(24 * time.Hour)
	manifests, err := SealBatches(cfg)
	require.NoError(t, err)
	require.Len(t, manifests, 1)
	assert.Equal(t, cfg.WindowEnd, manifests[0].WindowEnd)
}

func TestSealBatchesRejectsTraversalAndSymlinkMetadata(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	invalid := cfg
	invalid.SourceID = "../src"
	_, err := SealBatches(invalid)
	require.Error(t, err)
	summaryPath := filepath.Join(cfg.RootDir, "src", "2026-11-15", "summary.json")
	original := filepath.Join(t.TempDir(), "summary.json")
	require.NoError(t, os.Rename(summaryPath, original))
	if err := os.Symlink(original, summaryPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err = SealBatches(cfg)
	require.Error(t, err)
}

func TestSealNeverOverwritesCompletedArchive(t *testing.T) {
	cfg, _ := batchFixture(t, 1)
	first, err := Seal(cfg)
	require.NoError(t, err)
	path := filepath.Join(cfg.OutputDir, first.ArchiveName)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	_, err = Seal(cfg)
	require.NoError(t, err)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}
