package interactionrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/QuantumNous/new-api/pkg/interactiontransfer"
)

type BatchStatus = interactiontransfer.BatchStatus

type Batch struct {
	SourceID   string                             `json:"source_id"`
	BatchID    string                             `json:"batch_id"`
	SHA256     string                             `json:"archive_sha256"`
	Size       int64                              `json:"archive_size"`
	State      string                             `json:"state"`
	Manifest   interactionpackage.PackageManifest `json:"-"`
	Path       string                             `json:"-"`
	ObjectKeys []string                           `json:"object_keys,omitempty"`
	UploadedAt time.Time                          `json:"uploaded_at,omitempty"`
	CreatedAt  time.Time                          `json:"created_at"`
	UpdatedAt  time.Time                          `json:"updated_at"`
}

type diskRecord struct {
	SourceID   string    `json:"source_id"`
	BatchID    string    `json:"batch_id"`
	SHA256     string    `json:"archive_sha256"`
	Size       int64     `json:"archive_size"`
	State      string    `json:"state"`
	ObjectKeys []string  `json:"object_keys,omitempty"`
	UploadedAt time.Time `json:"uploaded_at,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Store struct {
	root string
	mu   sync.RWMutex
}

func validStoreID(v string) bool { return safeBatchID.MatchString(v) && !strings.ContainsAny(v, `/\\`) }

func NewStore(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("relay root directory required")
	}
	if err := os.MkdirAll(filepath.Join(root, "state"), 0700); err != nil {
		return nil, err
	}
	s := &Store{root: root}
	if err := s.Recover(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Store) RootDir() string { return s.root }
func (s *Store) batchDir(source, batch string) string {
	return filepath.Join(s.root, "state", source, batch)
}
func (s *Store) incomingDir(source, batch string) string {
	return filepath.Join(s.batchDir(source, batch), "incoming")
}
func (s *Store) readyDir(source, batch string) string {
	return filepath.Join(s.batchDir(source, batch), "ready")
}
func (s *Store) recordPath(source, batch string) string {
	return filepath.Join(s.batchDir(source, batch), "record.json")
}
func (s *Store) readRecord(source, batch string) (diskRecord, error) {
	if !validStoreID(source) || !validStoreID(batch) {
		return diskRecord{}, os.ErrInvalid
	}
	if info, err := os.Lstat(s.recordPath(source, batch)); err != nil || !info.Mode().IsRegular() {
		if err != nil {
			return diskRecord{}, err
		}
		return diskRecord{}, os.ErrInvalid
	}
	b, err := os.ReadFile(s.recordPath(source, batch))
	if err != nil {
		return diskRecord{}, err
	}
	var r diskRecord
	if err = common.Unmarshal(b, &r); err != nil {
		return r, err
	}
	return r, nil
}
func (s *Store) writeRecord(r diskRecord) error {
	if err := os.MkdirAll(s.batchDir(r.SourceID, r.BatchID), 0700); err != nil {
		return err
	}
	b, err := common.Marshal(r)
	if err != nil {
		return err
	}
	tmp := s.recordPath(r.SourceID, r.BatchID) + ".tmp"
	if err = os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, s.recordPath(r.SourceID, r.BatchID)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
func (s *Store) create(source string, m interactionpackage.PackageManifest) (diskRecord, error) {
	if !validStoreID(source) || !validStoreID(m.BatchID) {
		return diskRecord{}, os.ErrInvalid
	}
	for _, dir := range []string{filepath.Join(s.root, "state"), filepath.Join(s.root, "state", source), s.batchDir(source, m.BatchID)} {
		if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return diskRecord{}, os.ErrInvalid
		}
	}
	now := time.Now().UTC()
	r := diskRecord{SourceID: source, BatchID: m.BatchID, SHA256: m.ArchiveSHA256, Size: m.ArchiveSize, State: "pending", CreatedAt: now, UpdatedAt: now}
	if err := os.MkdirAll(s.incomingDir(source, m.BatchID), 0700); err != nil {
		return r, err
	}
	if info, err := os.Lstat(s.incomingDir(source, m.BatchID)); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if err != nil {
			return r, err
		}
		return r, os.ErrInvalid
	}
	if err := os.MkdirAll(s.readyDir(source, m.BatchID), 0700); err != nil {
		return r, err
	}
	if info, err := os.Lstat(s.readyDir(source, m.BatchID)); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if err != nil {
			return r, err
		}
		return r, os.ErrInvalid
	}
	manifest, err := common.Marshal(m)
	if err != nil {
		return r, err
	}
	if err := os.WriteFile(filepath.Join(s.readyDir(source, m.BatchID), m.BatchID+".manifest.json"), manifest, 0600); err != nil {
		return r, err
	}
	return r, s.writeRecord(r)
}
func (s *Store) setState(source, batch, state string, keys []string) error {
	return s.setStateAt(source, batch, state, keys, time.Time{})
}

func (s *Store) setStateAt(source, batch, state string, keys []string, uploadedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.readRecord(source, batch)
	if err != nil {
		return err
	}
	r.State = state
	r.UpdatedAt = time.Now().UTC()
	r.ObjectKeys = keys
	if !uploadedAt.IsZero() {
		r.UploadedAt = uploadedAt
	}
	return s.writeRecord(r)
}

func (s *Store) Status(sourceID, batchID string) BatchStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, err := s.readRecord(sourceID, batchID)
	if err != nil || r.SourceID != sourceID || r.BatchID != batchID {
		return BatchStatus{SourceID: sourceID, BatchID: batchID, Status: "unknown"}
	}
	return BatchStatus{SourceID: r.SourceID, BatchID: r.BatchID, Status: r.State, SHA256: r.SHA256, Size: r.Size}
}

func (s *Store) Ready(limit int, sourceFilter, batchFilter string) []Batch {
	if limit <= 0 {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Batch
	root := filepath.Join(s.root, "state")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() || d.Name() != "record.json" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		bits := strings.Split(filepath.ToSlash(rel), "/")
		if len(bits) != 3 {
			return nil
		}
		source, batch := bits[0], bits[1]
		if sourceFilter != "" && source != sourceFilter || batchFilter != "" && batch != batchFilter {
			return nil
		}
		r, e := s.readRecord(source, batch)
		if e != nil || r.SourceID != source || r.BatchID != batch || r.State != "ready" {
			return nil
		}
		manifestPath := filepath.Join(s.readyDir(source, batch), batch+".manifest.json")
		archivePath := filepath.Join(s.readyDir(source, batch), batch+".tar.zst.age")
		manifestInfo, manifestErr := os.Lstat(manifestPath)
		archiveInfo, archiveErr := os.Lstat(archivePath)
		if manifestErr != nil || archiveErr != nil || !manifestInfo.Mode().IsRegular() || !archiveInfo.Mode().IsRegular() {
			return nil
		}
		var manifest interactionpackage.PackageManifest
		if b, e := os.ReadFile(manifestPath); e != nil || common.Unmarshal(b, &manifest) != nil {
			return nil
		}
		out = append(out, Batch{SourceID: r.SourceID, BatchID: r.BatchID, SHA256: r.SHA256, Size: r.Size, State: r.State, ObjectKeys: r.ObjectKeys, UploadedAt: r.UploadedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Manifest: manifest, Path: archivePath})
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.Before(out[j].UpdatedAt)
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		if out[i].SourceID != out[j].SourceID {
			return out[i].SourceID < out[j].SourceID
		}
		return out[i].BatchID < out[j].BatchID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Store) Reservations() []Batch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Batch
	root := filepath.Join(s.root, "state")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || d.Name() != "record.json" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		bits := strings.Split(filepath.ToSlash(rel), "/")
		if len(bits) != 3 {
			return nil
		}
		r, e := s.readRecord(bits[0], bits[1])
		if e != nil || r.SourceID != bits[0] || r.BatchID != bits[1] || (r.State != "ready" && r.State != "pending" && r.State != "failed" && r.State != "confirmed") {
			return nil
		}
		out = append(out, Batch{SourceID: r.SourceID, BatchID: r.BatchID, Size: r.Size, State: r.State})
		return nil
	})
	return out
}

func (s *Store) Recover() error {
	root := filepath.Join(s.root, "state")
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() != "record.json" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		bits := strings.Split(filepath.ToSlash(rel), "/")
		if len(bits) != 3 {
			return nil
		}
		source, batch := bits[0], bits[1]
		r, e := s.readRecord(source, batch)
		if e != nil {
			return nil
		}
		if r.SourceID != source || r.BatchID != batch || !validStoreID(r.SourceID) || !validStoreID(r.BatchID) {
			// A tampered record cannot authorize cleanup of any derived path.
			return nil
		}
		partial, _ := filepath.Glob(filepath.Join(s.incomingDir(source, batch), "*.partial"))
		if len(partial) > 0 && r.State != "ready" && r.State != "confirmed" {
			for _, path := range partial {
				_ = os.Remove(path)
			}
			r.State = "failed"
			r.UpdatedAt = time.Now().UTC()
			_ = s.writeRecord(r)
		}
		ready := filepath.Join(s.readyDir(source, batch), batch+".tar.zst.age")
		if r.State == "pending" || r.State == "failed" {
			if validArchive(ready, r.Size, r.SHA256) {
				r.State = "ready"
				r.UpdatedAt = time.Now().UTC()
				_ = s.writeRecord(r)
			}
		}
		if r.State == "pending" {
			r.State = "failed"
			r.UpdatedAt = time.Now().UTC()
			_ = s.writeRecord(r)
		}
		if r.State == "ready" {
			if !validArchive(ready, r.Size, r.SHA256) {
				// The path is derived exclusively from validated source and batch IDs;
				// remove only this batch's invalid archive so its bytes cannot escape
				// admission accounting on the next restart.
				if _, statErr := os.Lstat(ready); statErr == nil {
					if removeErr := os.Remove(ready); removeErr != nil {
						return removeErr
					}
				}
				r.State = "failed"
				r.UpdatedAt = time.Now().UTC()
				_ = s.writeRecord(r)
			}
		}
		return nil
	})
}

func validArchive(path string, size int64, expected string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expected)
}
