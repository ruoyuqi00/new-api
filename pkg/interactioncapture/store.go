package interactioncapture

import (
	"bytes"
	"errors"
	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/klauspost/compress/zstd"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Store struct {
	cfg     StoreConfig
	mu      sync.Mutex
	summary Summary
	next    int
}

func NewStore(cfg StoreConfig) (*Store, error) {
	if cfg.RootDir == "" || cfg.SourceID == "" || cfg.Recipient == nil {
		return nil, errors.New("invalid store config")
	}
	if cfg.Timezone == nil {
		cfg.Timezone = time.UTC
	}
	if cfg.MaxPartBytes <= 0 {
		cfg.MaxPartBytes = 8 << 20
	}
	if err := os.MkdirAll(filepath.Join(cfg.RootDir, cfg.SourceID), 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(filepath.Join(cfg.RootDir, cfg.SourceID), 0700); err != nil {
		return nil, err
	}
	s := &Store{cfg: cfg, next: 1, summary: Summary{Timezone: cfg.Timezone.String(), RawTextPersisted: true, Models: map[string]ModelSummary{}, Dropped: map[string]int64{}}}
	filepath.Walk(filepath.Join(cfg.RootDir, cfg.SourceID), func(p string, info os.FileInfo, e error) error {
		if e != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if filepath.Ext(p) == ".tmp" {
			_ = os.Remove(p)
			return nil
		}
		if filepath.Ext(p) != ".json" || filepath.Base(p) == "summary.json" {
			return nil
		}
		var m PartManifest
		if b, e := os.ReadFile(p); e == nil && common.Unmarshal(b, &m) == nil && m.Complete {
			if m.Sequence >= s.next {
				s.next = m.Sequence + 1
			}
		}
		return nil
	})
	var latest Summary
	filepath.Walk(filepath.Join(cfg.RootDir, cfg.SourceID), func(p string, info os.FileInfo, e error) error {
		if e != nil || info.IsDir() || filepath.Base(p) != "summary.json" {
			return nil
		}
		var candidate Summary
		if b, e := os.ReadFile(p); e == nil && common.Unmarshal(b, &candidate) == nil && candidate.TotalRequests >= latest.TotalRequests {
			latest = candidate
		}
		return nil
	})
	if latest.Models == nil {
		latest.Models = map[string]ModelSummary{}
	}
	if latest.Dropped == nil {
		latest.Dropped = map[string]int64{}
	}
	if latest.Timezone == "" {
		latest.Timezone = cfg.Timezone.String()
	}
	s.summary = latest
	return s, nil
}
func (s *Store) Append(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidateEvent(e); err != nil {
		return err
	}
	date := e.Timestamp.In(s.cfg.Timezone).Format("2006-01-02")
	dir := filepath.Join(s.cfg.RootDir, s.cfg.SourceID, date)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	seq := s.next
	jsonl, err := common.Marshal(e)
	if err != nil {
		return err
	}
	jsonl = append(jsonl, '\n')
	if int64(len(jsonl)) > s.cfg.MaxPartBytes {
		return ErrCapacity
	}
	part := filepath.Join(dir, "part-"+formatSeq(seq)+".jsonl.zst.age")
	tmp := part + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	var compressed bytes.Buffer
	zw, err := zstd.NewWriter(&compressed)
	if err != nil {
		return err
	}
	if _, err = zw.Write(jsonl); err == nil {
		err = zw.Close()
	}
	if err != nil {
		return err
	}
	aw, err := age.Encrypt(f, s.cfg.Recipient)
	if err != nil {
		return err
	}
	if _, err = io.Copy(aw, bytes.NewReader(compressed.Bytes())); err == nil {
		err = aw.Close()
	}
	if e2 := f.Sync(); err == nil {
		err = e2
	}
	if e2 := f.Close(); err == nil {
		err = e2
	}
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, part); err != nil {
		return err
	}
	s.next++
	stat, statErr := os.Stat(part)
	if statErr != nil {
		return statErr
	}
	m := PartManifest{SchemaVersion: 1, SourceID: s.cfg.SourceID, Date: date, Sequence: seq, File: filepath.Base(part), EventCount: 1, Bytes: int64(len(jsonl)), CompressedBytes: int64(compressed.Len()), EncryptedBytes: stat.Size(), Complete: true}
	mb, _ := common.Marshal(m)
	if err = atomicWrite(filepath.Join(dir, "part-"+formatSeq(seq)+".json"), mb); err != nil {
		_ = os.Remove(part)
		return err
	}
	prevBytes, _ := common.Marshal(s.summary)
	var previous Summary
	_ = common.Unmarshal(prevBytes, &previous)
	s.summary.Date = date
	s.summary.TotalRequests++
	s.summary.InputBytes += e.InputBytes
	s.summary.OutputBytes += e.OutputBytes
	s.summary.JSONLBytes += int64(len(jsonl))
	s.summary.CompressedBytes += int64(compressed.Len())
	s.summary.EncryptedBytes += stat.Size()
	ms := s.summary.Models[e.Model]
	ms.Requests++
	ms.InputBytes += e.InputBytes
	ms.OutputBytes += e.OutputBytes
	ms.PromptTokens += int64(e.PromptTokens)
	ms.CompletionTokens += int64(e.CompletionTokens)
	s.summary.Models[e.Model] = ms
	s.summary.UnsealedParts++
	if s.summary.WindowStart.IsZero() || e.Timestamp.Before(s.summary.WindowStart) {
		s.summary.WindowStart = e.Timestamp
	}
	if e.Timestamp.After(s.summary.WindowEnd) {
		s.summary.WindowEnd = e.Timestamp
	}
	if err := s.writeSummary(dir); err != nil {
		s.summary = previous
		s.next = seq
		_ = os.Remove(part)
		_ = os.Remove(filepath.Join(dir, "part-"+formatSeq(seq)+".json"))
		return err
	}
	return nil
}
func (s *Store) writeSummary(dir string) error {
	b, e := common.Marshal(s.summary)
	if e != nil {
		return e
	}
	return atomicWrite(filepath.Join(dir, "summary.json"), b)
}
func (s *Store) Snapshot() Summary { s.mu.Lock(); defer s.mu.Unlock(); return s.summary }
func (s *Store) Close() error      { return nil }
func atomicWrite(path string, b []byte) error {
	tmp := path + ".tmp"
	f, e := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	if e2 := f.Close(); e == nil {
		e = e2
	}
	if e != nil {
		os.Remove(tmp)
		return e
	}
	return os.Rename(tmp, path)
}
func (s *Store) Parts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	filepath.Walk(s.cfg.RootDir, func(p string, i os.FileInfo, e error) error {
		if e == nil && !i.IsDir() && filepath.Ext(p) == ".age" {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}
