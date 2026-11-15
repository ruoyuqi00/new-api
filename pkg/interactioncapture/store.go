package interactioncapture

import (
	"bytes"
	"errors"
	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/klauspost/compress/zstd"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Store struct {
	cfg     StoreConfig
	mu      sync.Mutex
	summary Summary
	daily   map[string]Summary
	next    map[string]int
	seen    map[string]bool
}

func NewStore(cfg StoreConfig) (*Store, error) {
	if cfg.RootDir == "" || !safeEventToken.MatchString(cfg.SourceID) || cfg.Recipient == nil {
		return nil, errors.New("invalid store config")
	}
	if addr, err := netip.ParseAddr(cfg.SourceID); err == nil && addr.IsValid() {
		return nil, errors.New("invalid store config")
	}
	if cfg.Timezone == nil {
		cfg.Timezone = time.UTC
	}
	if cfg.MaxPartBytes <= 0 {
		cfg.MaxPartBytes = 8 << 20
	}
	root := filepath.Join(cfg.RootDir, cfg.SourceID)
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(root, 0700); err != nil {
		return nil, err
	}
	s := &Store{cfg: cfg, daily: make(map[string]Summary), next: make(map[string]int), seen: make(map[string]bool), summary: emptySummary(cfg.Timezone.String())}
	seenPath := filepath.Join(root, "event_ids.json")
	if b, err := os.ReadFile(seenPath); err == nil {
		_ = common.Unmarshal(b, &s.seen)
	}
	if err := filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		if filepath.Ext(p) == ".tmp" {
			return os.Remove(p)
		}
		if filepath.Ext(p) == ".age" {
			base := strings.TrimSuffix(filepath.Base(p), ".jsonl.zst.age")
			manifest := filepath.Join(filepath.Dir(p), base+".json")
			m, err := readPartManifest(manifest)
			if err != nil || !m.Complete || m.File != filepath.Base(p) || m.Date != filepath.Base(filepath.Dir(p)) {
				return os.Remove(p)
			}
			return nil
		}
		if filepath.Ext(p) != ".json" || filepath.Base(p) == "summary.json" {
			return nil
		}
		m, err := readPartManifest(p)
		if err != nil || !m.Complete || m.Sequence <= 0 {
			return nil
		}
		date := filepath.Base(filepath.Dir(p))
		if m.Date != date {
			return nil
		}
		if m.Sequence >= s.next[date] {
			s.next[date] = m.Sequence + 1
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || filepath.Base(p) != "summary.json" {
			return nil
		}
		date := filepath.Base(filepath.Dir(p))
		var candidate Summary
		b, err := os.ReadFile(p)
		if err != nil || common.Unmarshal(b, &candidate) != nil || candidate.Date != date {
			return nil
		}
		if candidate.Models == nil {
			candidate.Models = map[string]ModelSummary{}
		}
		if candidate.Dropped == nil {
			candidate.Dropped = map[string]int64{}
		}
		s.daily[date] = candidate
		mergeSummary(&s.summary, candidate)
		return nil
	}); err != nil {
		return nil, err
	}
	if s.summary.Timezone == "" {
		s.summary.Timezone = cfg.Timezone.String()
	}
	return s, nil
}

func emptySummary(timezone string) Summary {
	return Summary{Timezone: timezone, RawTextPersisted: true, Models: map[string]ModelSummary{}, Dropped: map[string]int64{}}
}

func mergeSummary(dst *Summary, src Summary) {
	dst.UnsealedParts += src.UnsealedParts
	dst.TotalRequests += src.TotalRequests
	dst.InputBytes += src.InputBytes
	dst.OutputBytes += src.OutputBytes
	dst.JSONLBytes += src.JSONLBytes
	dst.CompressedBytes += src.CompressedBytes
	dst.EncryptedBytes += src.EncryptedBytes
	if src.Date > dst.Date {
		dst.Date = src.Date
	}
	if dst.WindowStart.IsZero() || (!src.WindowStart.IsZero() && src.WindowStart.Before(dst.WindowStart)) {
		dst.WindowStart = src.WindowStart
	}
	if src.WindowEnd.After(dst.WindowEnd) {
		dst.WindowEnd = src.WindowEnd
	}
	for model, counts := range src.Models {
		current := dst.Models[model]
		current.Requests += counts.Requests
		current.InputBytes += counts.InputBytes
		current.OutputBytes += counts.OutputBytes
		current.PromptTokens += counts.PromptTokens
		current.CompletionTokens += counts.CompletionTokens
		dst.Models[model] = current
	}
	for reason, count := range src.Dropped {
		dst.Dropped[reason] += count
	}
}

func (s *Store) Append(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.appendLocked(e); err != nil {
		return err
	}
	return s.persistSeenLocked()
}

// AppendBatch validates the whole batch before writing, and skips event IDs
// already committed by a prior request retry.
func (s *Store) AppendBatch(events []Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, event := range events {
		if err := ValidateEvent(event); err != nil {
			return err
		}
	}
	snapshot := s.snapshotLocked(events)
	for _, event := range events {
		if event.EventID != "" && s.seen[event.EventID] {
			continue
		}
		if err := s.appendLocked(event); err != nil {
			_ = s.restoreLocked(snapshot)
			return err
		}
	}
	if err := s.persistSeenLocked(); err != nil {
		_ = s.restoreLocked(snapshot)
		return err
	}
	return nil
}

type storeSnapshot struct {
	summary         Summary
	daily           map[string]Summary
	next            map[string]int
	seen            map[string]bool
	metadata        map[string][]byte
	metadataMissing []string
	newFiles        []string
}

func cloneSummary(src Summary) Summary {
	dst := src
	dst.Models = map[string]ModelSummary{}
	for key, value := range src.Models {
		dst.Models[key] = value
	}
	dst.Dropped = map[string]int64{}
	for key, value := range src.Dropped {
		dst.Dropped[key] = value
	}
	return dst
}

func (s *Store) snapshotLocked(events []Event) storeSnapshot {
	daily := make(map[string]Summary, len(s.daily))
	for key, value := range s.daily {
		daily[key] = cloneSummary(value)
	}
	next := make(map[string]int, len(s.next))
	for key, value := range s.next {
		next[key] = value
	}
	seen := make(map[string]bool, len(s.seen))
	for key, value := range s.seen {
		seen[key] = value
	}
	metadata := make(map[string][]byte)
	metadataMissing := []string{}
	metadataPath := filepath.Join(s.cfg.RootDir, s.cfg.SourceID, "event_ids.json")
	if b, err := os.ReadFile(metadataPath); err == nil {
		metadata[metadataPath] = b
	} else if os.IsNotExist(err) {
		metadataMissing = append(metadataMissing, metadataPath)
	}
	newFiles := []string{}
	seenDates := map[string]bool{}
	for _, event := range events {
		if event.EventID != "" && s.seen[event.EventID] {
			continue
		}
		date := event.Timestamp.In(s.cfg.Timezone).Format("2006-01-02")
		seenDates[date] = true
		seq := next[date]
		if seq == 0 {
			seq = 1
		}
		newFiles = append(newFiles,
			filepath.Join(s.cfg.RootDir, s.cfg.SourceID, date, "part-"+formatSeq(seq)+".jsonl.zst.age"),
			filepath.Join(s.cfg.RootDir, s.cfg.SourceID, date, "part-"+formatSeq(seq)+".json"),
		)
		next[date] = seq + 1
	}
	for date := range seenDates {
		path := filepath.Join(s.cfg.RootDir, s.cfg.SourceID, date, "summary.json")
		if b, err := os.ReadFile(path); err == nil {
			metadata[path] = b
		} else if os.IsNotExist(err) {
			metadataMissing = append(metadataMissing, path)
		}
	}
	return storeSnapshot{summary: cloneSummary(s.summary), daily: daily, next: nextCopy(s.next), seen: seen, metadata: metadata, metadataMissing: metadataMissing, newFiles: newFiles}
}

func (s *Store) restoreLocked(snapshot storeSnapshot) error {
	for _, path := range snapshot.newFiles {
		_ = os.Remove(path)
	}
	for path, data := range snapshot.metadata {
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
	}
	for _, path := range snapshot.metadataMissing {
		_ = os.Remove(path)
	}
	s.summary = snapshot.summary
	s.daily = snapshot.daily
	s.next = snapshot.next
	s.seen = snapshot.seen
	return nil
}

func nextCopy(src map[string]int) map[string]int {
	dst := make(map[string]int, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func (s *Store) appendLocked(e Event) error {
	if err := ValidateEvent(e); err != nil {
		return err
	}
	date := e.Timestamp.In(s.cfg.Timezone).Format("2006-01-02")
	dir := filepath.Join(s.cfg.RootDir, s.cfg.SourceID, date)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return err
	}
	seq := s.next[date]
	if seq == 0 {
		seq = 1
	}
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
	removeTmp := true
	defer func() {
		if removeTmp {
			_ = os.Remove(tmp)
		}
	}()
	var compressed bytes.Buffer
	zw, err := zstd.NewWriter(&compressed)
	if err != nil {
		_ = f.Close()
		return err
	}
	if _, err = zw.Write(jsonl); err == nil {
		err = zw.Close()
	} else {
		_ = zw.Close()
	}
	if err != nil {
		_ = f.Close()
		return err
	}
	aw, err := age.Encrypt(f, s.cfg.Recipient)
	if err != nil {
		_ = f.Close()
		return err
	}
	if _, err = io.Copy(aw, bytes.NewReader(compressed.Bytes())); err == nil {
		err = aw.Close()
	} else {
		_ = aw.Close()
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
	removeTmp = false
	stat, err := os.Stat(part)
	if err != nil {
		return err
	}
	pm := PartManifest{SchemaVersion: 1, SourceID: s.cfg.SourceID, Date: date, Sequence: seq, File: filepath.Base(part), EventCount: 1, Bytes: int64(len(jsonl)), CompressedBytes: int64(compressed.Len()), EncryptedBytes: stat.Size(), Complete: true}
	mb, err := common.Marshal(pm)
	if err != nil {
		_ = os.Remove(part)
		return err
	}
	if err = atomicWrite(manifestPath(dir, seq), mb); err != nil {
		_ = os.Remove(part)
		return err
	}
	previous := s.summary
	previousDaily := s.daily[date]
	daily := previousDaily
	if daily.Models == nil {
		daily = emptySummary(s.cfg.Timezone.String())
	}
	applyEvent(&daily, e, date, int64(len(jsonl)), int64(compressed.Len()), stat.Size())
	applyEvent(&s.summary, e, date, int64(len(jsonl)), int64(compressed.Len()), stat.Size())
	s.daily[date] = daily
	if err = s.writeSummary(dir, daily); err != nil {
		s.summary = previous
		if previousDaily.Models == nil {
			delete(s.daily, date)
		} else {
			s.daily[date] = previousDaily
		}
		_ = os.Remove(part)
		_ = os.Remove(manifestPath(dir, seq))
		return err
	}
	s.next[date] = seq + 1
	if e.EventID != "" {
		s.seen[e.EventID] = true
	}
	return nil
}

func (s *Store) persistSeenLocked() error {
	b, err := common.Marshal(s.seen)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.cfg.RootDir, s.cfg.SourceID, "event_ids.json"), b)
}

func applyEvent(summary *Summary, e Event, date string, jsonlBytes, compressedBytes, encryptedBytes int64) {
	if summary.Models == nil {
		summary.Models = map[string]ModelSummary{}
	}
	if summary.Dropped == nil {
		summary.Dropped = map[string]int64{}
	}
	summary.RawTextPersisted = true
	summary.Date = date
	summary.TotalRequests++
	summary.InputBytes += e.InputBytes
	summary.OutputBytes += e.OutputBytes
	summary.JSONLBytes += jsonlBytes
	summary.CompressedBytes += compressedBytes
	summary.EncryptedBytes += encryptedBytes
	summary.UnsealedParts++
	if summary.WindowStart.IsZero() || e.Timestamp.Before(summary.WindowStart) {
		summary.WindowStart = e.Timestamp
	}
	if e.Timestamp.After(summary.WindowEnd) {
		summary.WindowEnd = e.Timestamp
	}
	model := summary.Models[e.Model]
	model.Requests++
	model.InputBytes += e.InputBytes
	model.OutputBytes += e.OutputBytes
	model.PromptTokens += int64(e.PromptTokens)
	model.CompletionTokens += int64(e.CompletionTokens)
	summary.Models[e.Model] = model
}

func (s *Store) writeSummary(dir string, summary Summary) error {
	b, err := common.Marshal(summary)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(dir, "summary.json"), b)
}

func (s *Store) Snapshot() Summary { s.mu.Lock(); defer s.mu.Unlock(); return s.summary }
func (s *Store) Close() error      { return nil }

func atomicWrite(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e2 := f.Close(); err == nil {
		err = e2
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Store) Parts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	_ = filepath.Walk(s.cfg.RootDir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() && filepath.Ext(p) == ".age" {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}
