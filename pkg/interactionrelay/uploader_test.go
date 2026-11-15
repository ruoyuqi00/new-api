package interactionrelay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/stretchr/testify/require"
)

type recordingUploader struct {
	keys []string
	fail bool
}

func (r *recordingUploader) Put(_ context.Context, key string, body io.Reader, size int64, _ string) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return errors.New("size mismatch")
	}
	r.keys = append(r.keys, key)
	if r.fail {
		return errors.New("upload failed")
	}
	return nil
}

func readyTestBatch(t *testing.T, s *Store, source, batch string, body []byte) {
	t.Helper()
	h := sha256.Sum256(body)
	m := interactionpackage.PackageManifest{SchemaVersion: 1, SourceID: source, BatchID: batch, ArchiveName: batch + ".tar.zst.age", ArchiveSize: int64(len(body)), ArchiveSHA256: hex.EncodeToString(h[:])}
	_, err := s.create(source, m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(s.readyDir(source, batch), batch+".tar.zst.age"), body, 0600))
	require.NoError(t, s.setState(source, batch, "ready", nil))
}

func TestUploaderCountSelectsCompleteBatchesInQueueOrderAndCleansSuccess(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	readyTestBatch(t, s, "source-a", "batch-a", []byte("one"))
	readyTestBatch(t, s, "source-a", "batch-b", []byte("two"))
	require.NoError(t, os.WriteFile(filepath.Join(s.incomingDir("source-a", "batch-a"), "keep.txt"), []byte("keep"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(s.incomingDir("source-a", "batch-a"), "stale.partial"), []byte("stale"), 0600))
	up := &recordingUploader{}
	u := NewUploader(s, up)
	u.Now = func() time.Time { return time.Date(2026, 11, 14, 23, 2, 3, 0, time.UTC) }
	report := u.Upload(context.Background(), Selection{Count: 1, SourceID: "source-a"})
	require.Equal(t, 1, report.Uploaded)
	require.Len(t, up.keys, 2)
	require.True(t, strings.Contains(up.keys[0], "ins/2026-11-15/source-a_batch-a_part-0001.tar.zst.age"))
	require.True(t, strings.Contains(up.keys[1], "source-a_batch-a_manifest.json"))
	require.Equal(t, "confirmed", s.Status("source-a", "batch-a").Status)
	_, err = os.Stat(filepath.Join(s.readyDir("source-a", "batch-a"), "batch-a.tar.zst.age"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(s.incomingDir("source-a", "batch-a"), "keep.txt"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(s.incomingDir("source-a", "batch-a"), "stale.partial"))
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Equal(t, "ready", s.Status("source-a", "batch-b").Status)
}

func TestUploaderExactBatchOverridesCountAndFailedBatchRetained(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	readyTestBatch(t, s, "source-a", "batch-a", []byte("one"))
	readyTestBatch(t, s, "source-b", "batch-b", []byte("two"))
	up := &recordingUploader{fail: true}
	u := NewUploader(s, up)
	report := u.Upload(context.Background(), Selection{Count: 0, SourceID: "source-a", BatchID: "batch-a"})
	require.Equal(t, 1, report.Failed)
	require.Equal(t, "ready", s.Status("source-a", "batch-a").Status)
	require.Equal(t, "ready", s.Status("source-b", "batch-b").Status)
	require.Equal(t, "unknown", s.Status("source-a", "batch-b").Status)
}

func TestUploaderRejectsNegativeCountEvenWithExactBatch(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	u := NewUploader(s, &recordingUploader{})
	report := u.Upload(context.Background(), Selection{Count: -1, SourceID: "source-a", BatchID: "batch-a"})
	require.Equal(t, 1, report.Failed)
}

func TestUploaderFailsClosedWhenReadyParentIsReplaced(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	readyTestBatch(t, s, "source-a", "batch-a", []byte("one"))
	batch := s.Ready(1, "source-a", "batch-a")[0]
	ready := s.readyDir("source-a", "batch-a")
	require.NoError(t, os.Remove(filepath.Join(ready, "batch-a.tar.zst.age")))
	require.NoError(t, os.Remove(filepath.Join(ready, "batch-a.manifest.json")))
	require.NoError(t, os.Remove(ready))
	require.NoError(t, os.WriteFile(ready, []byte("foreign"), 0600))
	up := &recordingUploader{}
	err = NewUploader(s, up).uploadBatch(context.Background(), batch)
	require.Error(t, err)
	require.Empty(t, up.keys)
}

func TestCleanupFailsClosedWhenIncomingParentIsReplaced(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	readyTestBatch(t, s, "source-a", "batch-a", []byte("one"))
	incoming := s.incomingDir("source-a", "batch-a")
	require.NoError(t, os.Remove(incoming))
	require.NoError(t, os.WriteFile(incoming, []byte("foreign"), 0600))
	err = cleanupBatchFiles(s, "source-a", "batch-a")
	require.Error(t, err)
	_, err = os.Stat(filepath.Join(s.readyDir("source-a", "batch-a"), "batch-a.tar.zst.age"))
	require.NoError(t, err)
}

func TestUploaderFailsClosedWhenIncomingParentIsSymlink(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	readyTestBatch(t, s, "source-a", "batch-a", []byte("one"))
	batch := s.Ready(1, "source-a", "batch-a")[0]
	incoming := s.incomingDir("source-a", "batch-a")
	foreign := t.TempDir()
	require.NoError(t, os.Remove(incoming))
	if err := os.Symlink(foreign, incoming); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	err = NewUploader(s, &recordingUploader{}).uploadBatch(context.Background(), batch)
	require.Error(t, err)
}
