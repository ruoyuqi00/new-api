package interactionrelay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
)

var ErrSourceMismatch = errors.New("relay source mismatch")
var ErrBatchConflict = errors.New("relay batch already exists with different content")
var ErrInvalidBatch = errors.New("invalid relay batch")
var ErrBatchInProgress = errors.New("relay batch upload already in progress")
var safeBatchID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type sourceContextKey struct{}

func WithSource(ctx context.Context, sourceID string) context.Context {
	return context.WithValue(ctx, sourceContextKey{}, sourceID)
}
func sourceFromContext(ctx context.Context) string {
	v, _ := ctx.Value(sourceContextKey{}).(string)
	return v
}

type Receiver struct {
	mu    sync.Mutex
	cfg   Config
	auth  *Authenticator
	store *Store
	queue *admission
}

func NewReceiver(cfg Config) (*Receiver, error) {
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.RootDir, 0700); err != nil {
		return nil, err
	}
	auth, err := NewAuthenticator(cfg.Sources)
	if err != nil {
		return nil, err
	}
	store, err := NewStore(cfg.RootDir)
	if err != nil {
		return nil, err
	}
	q := newAdmission(cfg)
	for _, batch := range store.Ready(1000000, "", "") {
		q.reserveReady(batch.SourceID, batch.BatchID, batch.Size)
	}
	return &Receiver{cfg: cfg, auth: auth, store: store, queue: q}, nil
}
func (r *Receiver) Store() *Store                 { return r.store }
func (r *Receiver) Authenticator() *Authenticator { return r.auth }
func (r *Receiver) Prepare(ctx context.Context, m interactionpackage.PackageManifest) (UploadSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sourceID := sourceFromContext(ctx)
	if sourceID == "" {
		return UploadSession{}, ErrUnauthenticated
	}
	if !safeBatchID.MatchString(m.BatchID) || strings.ContainsAny(m.SourceID, "/\\") || m.ArchiveSize <= 0 || len(m.ArchiveSHA256) != 64 {
		return UploadSession{}, ErrInvalidBatch
	}
	manifestBytes, err := common.Marshal(m)
	if err != nil || interactionpackage.ParseManifest(manifestBytes, &m) != nil {
		return UploadSession{}, ErrInvalidBatch
	}
	source, ok := r.auth.byID[sourceID]
	if !ok {
		return UploadSession{}, ErrUnauthenticated
	}
	if m.SourceID != sourceID {
		return UploadSession{}, ErrSourceMismatch
	}
	if source.MaxBytes > 0 && m.ArchiveSize > source.MaxBytes {
		return UploadSession{}, ErrCapacity
	}
	if existing, err := r.store.readRecord(sourceID, m.BatchID); err == nil {
		if !strings.EqualFold(existing.SHA256, m.ArchiveSHA256) || existing.Size != m.ArchiveSize {
			return UploadSession{}, ErrBatchConflict
		}
		if existing.State == "ready" || existing.State == "confirmed" {
			return UploadSession{receiver: r, sourceID: sourceID, manifest: m, already: true}, nil
		}
		if err := r.queue.reserve(sourceID, m.BatchID, m.ArchiveSize); err != nil {
			return UploadSession{}, err
		}
		return UploadSession{receiver: r, sourceID: sourceID, manifest: m}, nil
	}
	if err := r.queue.reserve(sourceID, m.BatchID, m.ArchiveSize); err != nil {
		return UploadSession{}, err
	}
	if _, err := r.store.create(sourceID, m); err != nil {
		r.queue.release(sourceID, m.BatchID, m.ArchiveSize, "")
		return UploadSession{}, err
	}
	return UploadSession{receiver: r, sourceID: sourceID, manifest: m}, nil
}

type UploadSession struct {
	receiver *Receiver
	sourceID string
	manifest interactionpackage.PackageManifest
	already  bool
	finished bool
}

func (s UploadSession) WriteContent(ctx context.Context, body io.Reader, declaredSize int64) (BatchStatus, error) {
	if s.receiver == nil {
		return BatchStatus{}, ErrInvalidBatch
	}
	current := s.receiver.store.Status(s.sourceID, s.manifest.BatchID)
	if current.Status == "ready" || current.Status == "confirmed" {
		return current, nil
	}
	if s.already {
		return s.receiver.store.Status(s.sourceID, s.manifest.BatchID), nil
	}
	lease, err := s.receiver.queue.claim(s.sourceID, s.manifest.BatchID, s.manifest.ArchiveSize)
	if err != nil {
		return BatchStatus{SourceID: s.sourceID, BatchID: s.manifest.BatchID, Status: "pending", SHA256: s.manifest.ArchiveSHA256, Size: s.manifest.ArchiveSize}, ErrBatchInProgress
	}
	if declaredSize != s.manifest.ArchiveSize {
		return s.fail(errors.New("content size mismatch"), "", lease)
	}
	if body == nil {
		return s.fail(errors.New("content body required"), "", lease)
	}
	for _, dir := range []string{s.receiver.store.incomingDir(s.sourceID, s.manifest.BatchID), s.receiver.store.readyDir(s.sourceID, s.manifest.BatchID)} {
		info, err := os.Lstat(dir)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return s.fail(errors.New("invalid relay storage path"), "", lease)
		}
	}
	name := make([]byte, 16)
	if _, err := rand.Read(name); err != nil {
		return s.fail(err, "", lease)
	}
	partial := filepath.Join(s.receiver.store.incomingDir(s.sourceID, s.manifest.BatchID), hex.EncodeToString(name)+".partial")
	f, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return s.fail(err, "", lease)
	}
	h := sha256.New()
	limited := io.LimitReader(body, s.manifest.ArchiveSize+1)
	n, copyErr := io.Copy(io.MultiWriter(f, h), limited)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		return s.fail(firstErr(copyErr, closeErr), partial, lease)
	}
	if err := ctx.Err(); err != nil {
		return s.fail(err, partial, lease)
	}
	if n != s.manifest.ArchiveSize || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), s.manifest.ArchiveSHA256) {
		return s.fail(errors.New("content digest mismatch"), partial, lease)
	}
	ready := filepath.Join(s.receiver.store.readyDir(s.sourceID, s.manifest.BatchID), s.manifest.BatchID+".tar.zst.age")
	if err := os.Rename(partial, ready); err != nil {
		return s.fail(err, partial, lease)
	}
	if err := s.receiver.store.setState(s.sourceID, s.manifest.BatchID, "ready", nil); err != nil {
		return s.fail(err, "", lease)
	}
	s.receiver.queue.complete(s.sourceID, s.manifest.BatchID, lease)
	return s.receiver.store.Status(s.sourceID, s.manifest.BatchID), nil
}
func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
func (s UploadSession) fail(err error, partial, lease string) (BatchStatus, error) {
	cleanupErr := error(nil)
	retained := false
	if partial != "" {
		if removeErr := os.Remove(partial); removeErr != nil && !os.IsNotExist(removeErr) {
			cleanupErr = removeErr
			retained = true
		}
	}
	_ = s.receiver.store.setState(s.sourceID, s.manifest.BatchID, "failed", nil)
	ready := filepath.Join(s.receiver.store.readyDir(s.sourceID, s.manifest.BatchID), s.manifest.BatchID+".tar.zst.age")
	if validArchive(ready, s.manifest.ArchiveSize, s.manifest.ArchiveSHA256) {
		retained = true
	}
	if retained {
		s.receiver.queue.complete(s.sourceID, s.manifest.BatchID, lease)
	} else {
		s.receiver.queue.release(s.sourceID, s.manifest.BatchID, s.manifest.ArchiveSize, lease)
	}
	if cleanupErr != nil {
		err = errors.Join(err, cleanupErr)
	}
	return s.receiver.store.Status(s.sourceID, s.manifest.BatchID), err
}

func (r *Receiver) PrepareExisting(ctx context.Context, sourceID, batchID string) (UploadSession, error) {
	if sourceFromContext(ctx) != sourceID {
		return UploadSession{}, ErrSourceMismatch
	}
	if !safeBatchID.MatchString(batchID) {
		return UploadSession{}, ErrInvalidBatch
	}
	rec, err := r.store.readRecord(sourceID, batchID)
	if err != nil {
		return UploadSession{}, err
	}
	return UploadSession{receiver: r, sourceID: sourceID, manifest: interactionpackage.PackageManifest{SourceID: sourceID, BatchID: batchID, ArchiveSize: rec.Size, ArchiveSHA256: rec.SHA256}, already: rec.State == "ready" || rec.State == "confirmed"}, nil
}
