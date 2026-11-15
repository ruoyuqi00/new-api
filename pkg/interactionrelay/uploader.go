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
	"time"

	"github.com/QuantumNous/new-api/common"
)

type ObjectUploader interface {
	Put(context.Context, string, io.Reader, int64, string) error
}

type Selection struct {
	Count    int
	SourceID string
	BatchID  string
}

type UploadFailure struct {
	SourceID string
	BatchID  string
	Err      error
}

type UploadReport struct {
	Selected int
	Uploaded int
	Failed   int
	Failures []UploadFailure
}

type Uploader struct {
	store  *Store
	remote ObjectUploader
	Now    func() time.Time
}

func NewUploader(store *Store, remote ObjectUploader) *Uploader {
	return &Uploader{store: store, remote: remote, Now: time.Now}
}

func (u *Uploader) Upload(ctx context.Context, selection Selection) UploadReport {
	var report UploadReport
	if u == nil || u.store == nil || u.remote == nil {
		report.Failures = append(report.Failures, UploadFailure{Err: errors.New("uploader dependencies required")})
		report.Failed++
		return report
	}
	if selection.Count < 0 {
		report.Failures = append(report.Failures, UploadFailure{SourceID: selection.SourceID, BatchID: selection.BatchID, Err: errors.New("upload count must not be negative")})
		report.Failed++
		return report
	}
	if selection.BatchID != "" {
		if selection.SourceID == "" {
			report.Failures = append(report.Failures, UploadFailure{BatchID: selection.BatchID, Err: errors.New("source ID required for exact batch")})
			report.Failed++
			return report
		}
		selection.Count = 1
	} else if selection.Count <= 0 {
		report.Failures = append(report.Failures, UploadFailure{Err: errors.New("positive count required")})
		report.Failed++
		return report
	}
	for _, confirmed := range u.store.Reservations() {
		if confirmed.State != "confirmed" || selection.SourceID != "" && confirmed.SourceID != selection.SourceID || selection.BatchID != "" && confirmed.BatchID != selection.BatchID {
			continue
		}
		archivePath := filepath.Join(u.store.readyDir(confirmed.SourceID, confirmed.BatchID), confirmed.BatchID+".tar.zst.age")
		if _, err := os.Stat(archivePath); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := cleanupBatchFiles(u.store, confirmed.SourceID, confirmed.BatchID); err != nil {
			report.Failed++
			report.Failures = append(report.Failures, UploadFailure{SourceID: confirmed.SourceID, BatchID: confirmed.BatchID, Err: err})
		}
	}
	batches := u.store.Ready(selection.Count, selection.SourceID, selection.BatchID)
	if selection.BatchID != "" && len(batches) != 1 {
		report.Failures = append(report.Failures, UploadFailure{SourceID: selection.SourceID, BatchID: selection.BatchID, Err: errors.New("complete batch not found")})
		report.Failed++
		return report
	}
	report.Selected = len(batches)
	for _, batch := range batches {
		if err := u.uploadBatch(ctx, batch); err != nil {
			report.Failed++
			report.Failures = append(report.Failures, UploadFailure{SourceID: batch.SourceID, BatchID: batch.BatchID, Err: err})
			continue
		}
		report.Uploaded++
	}
	return report
}

func (u *Uploader) uploadBatch(ctx context.Context, batch Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	nowFn := u.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	archivePath, err := validateBatchPaths(u.store, batch.SourceID, batch.BatchID)
	if err != nil {
		return err
	}
	archive, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	archiveKey := objectKey(now, batch.SourceID, batch.BatchID, "part-0001.tar.zst.age")
	putErr := u.remote.Put(ctx, archiveKey, archive, batch.Size, batch.SHA256)
	closeErr := archive.Close()
	if putErr != nil {
		return putErr
	}
	if closeErr != nil {
		return closeErr
	}
	manifestBytes, err := common.Marshal(batch.Manifest)
	if err != nil {
		return err
	}
	h := sha256.Sum256(manifestBytes)
	manifestKey := objectKey(now, batch.SourceID, batch.BatchID, "manifest.json")
	if err := u.remote.Put(ctx, manifestKey, strings.NewReader(string(manifestBytes)), int64(len(manifestBytes)), hex.EncodeToString(h[:])); err != nil {
		return err
	}
	uploadedAt := now.UTC()
	if err := u.store.setStateAt(batch.SourceID, batch.BatchID, "confirmed", []string{archiveKey, manifestKey}, uploadedAt); err != nil {
		return err
	}
	if err := cleanupBatchFiles(u.store, batch.SourceID, batch.BatchID); err != nil {
		return err
	}
	return nil
}

func objectKey(now time.Time, sourceID, batchID, filename string) string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return "ins/" + now.In(loc).Format("2006-01-02") + "/" + sourceID + "_" + batchID + "_" + filename
}

func cleanupBatchFiles(store *Store, sourceID, batchID string) error {
	if _, err := validateBatchPaths(store, sourceID, batchID); err != nil {
		return err
	}
	paths := []string{filepath.Join(store.readyDir(sourceID, batchID), batchID+".tar.zst.age"), filepath.Join(store.readyDir(sourceID, batchID), batchID+".manifest.json"), filepath.Join(store.batchDir(sourceID, batchID), batchID+".transfer.log")}
	paths = append(paths, filepath.Join(store.readyDir(sourceID, batchID), batchID+".transfer.log"), filepath.Join(store.incomingDir(sourceID, batchID), batchID+".transfer.log"))
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	entries, err := os.ReadDir(store.incomingDir(sourceID, batchID))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".partial") || strings.ContainsAny(entry.Name(), `/\\`) {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(store.incomingDir(sourceID, batchID), entry.Name()))
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(store.incomingDir(sourceID, batchID), entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func validateBatchPaths(store *Store, sourceID, batchID string) (string, error) {
	if store == nil || !validStoreID(sourceID) || !validStoreID(batchID) {
		return "", errors.New("invalid relay batch path")
	}
	paths := []string{store.root, filepath.Join(store.root, "state"), filepath.Join(store.root, "state", sourceID), store.batchDir(sourceID, batchID), store.incomingDir(sourceID, batchID), store.readyDir(sourceID, batchID)}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", errors.New("invalid relay batch storage path")
		}
	}
	archivePath := filepath.Join(store.readyDir(sourceID, batchID), batchID+".tar.zst.age")
	info, err := os.Lstat(archivePath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", errors.New("invalid relay archive path")
	}
	return archivePath, nil
}
