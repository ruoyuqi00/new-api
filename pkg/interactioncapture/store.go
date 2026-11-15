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
	cfg          StoreConfig
	mu           sync.Mutex
	summary      Summary
	daily        map[string]Summary
	next         map[string]int
	seen         map[string]bool
	diskUsed     int64
	stagingBytes int64
	fileSizes    map[string]int64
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
	if cfg.MaxDiskBytes < 0 || cfg.MinFreeBytes < 0 {
		return nil, errors.New("invalid capture disk budget")
	}
	if cfg.MaxDiskBytes == 0 {
		cfg.MaxDiskBytes = 20 << 30
	}
	if cfg.MinFreeBytes == 0 {
		cfg.MinFreeBytes = 2 << 30
	}
	var err error
	cfg.RootDir, err = filepath.Abs(cfg.RootDir)
	if err != nil {
		return nil, err
	}
	if cfg.PackageDir != "" {
		cfg.PackageDir, err = filepath.Abs(cfg.PackageDir)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(cfg.PackageDir, 0700); err != nil {
			return nil, err
		}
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
		if err := common.Unmarshal(b, &s.seen); err != nil {
			return nil, errors.New("invalid legacy capture index")
		}
	}
	if s.seen == nil {
		s.seen = make(map[string]bool)
	}
	recoveredDaily := map[string]Summary{}
	journalComplete := map[string]bool{}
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
		if m.SourceID != cfg.SourceID || m.File != "part-"+formatSeq(m.Sequence)+".jsonl.zst.age" {
			return nil
		}
		partInfo, err := os.Lstat(filepath.Join(filepath.Dir(p), m.File))
		if err != nil || !partInfo.Mode().IsRegular() || partInfo.Size() != m.EncryptedBytes {
			return nil
		}
		if int64(len(m.EventIDs)) > m.EventCount {
			return errors.New("invalid part event journal")
		}
		for _, eventID := range m.EventIDs {
			if !safeEventToken.MatchString(eventID) {
				return errors.New("invalid part event journal")
			}
			if addr, err := netip.ParseAddr(eventID); err == nil && addr.IsValid() {
				return errors.New("invalid part event journal")
			}
			s.seen[eventID] = true
		}
		if _, found := journalComplete[date]; !found {
			journalComplete[date] = true
		}
		if m.Summary == nil {
			journalComplete[date] = false
		} else {
			if m.Summary.Date != date || m.Summary.TotalRequests != m.EventCount {
				return errors.New("invalid part summary journal")
			}
			daily, found := recoveredDaily[date]
			if !found {
				daily = emptySummary(cfg.Timezone.String())
			}
			mergeSummary(&daily, *m.Summary)
			recoveredDaily[date] = daily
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
		complete, hasParts := journalComplete[date]
		if !hasParts {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return nil
			}
			// Rollback may have removed the last committed journal before its aggregate.
			return os.Remove(p)
		}
		if complete {
			return nil
		}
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
	for date, complete := range journalComplete {
		if !complete {
			continue
		}
		daily := recoveredDaily[date]
		s.daily[date] = daily
		mergeSummary(&s.summary, daily)
	}
	if s.summary.Timezone == "" {
		s.summary.Timezone = cfg.Timezone.String()
	}
	if err := s.recoverDiskUsage(); err != nil {
		return nil, err
	}
	for date, complete := range journalComplete {
		if !complete {
			continue
		}
		path := filepath.Join(root, date, "summary.json")
		data, err := common.Marshal(s.daily[date])
		if err != nil {
			return nil, err
		}
		previous, readErr := os.ReadFile(path)
		if readErr == nil && bytes.Equal(previous, data) {
			continue
		}
		if err := s.writeBudgetFile(path, data); err != nil {
			return nil, err
		}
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
	return s.AppendBatch([]Event{e})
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
			restoreErr := s.restoreLocked(snapshot)
			if errors.Is(err, ErrCapacity) {
				s.summary.Dropped["capacity"] += int64(len(events))
			}
			return errors.Join(err, restoreErr)
		}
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
	seen := make(map[string]bool, len(events))
	for _, event := range events {
		if event.EventID != "" {
			seen[event.EventID] = s.seen[event.EventID]
		}
	}
	metadata := make(map[string][]byte)
	metadataMissing := []string{}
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
	defer func() {
		s.summary = snapshot.summary
		s.daily = snapshot.daily
		s.next = snapshot.next
		for eventID, existed := range snapshot.seen {
			if existed {
				s.seen[eventID] = true
			} else {
				delete(s.seen, eventID)
			}
		}
	}()
	var restoreErr error
	for _, path := range snapshot.newFiles {
		if err := s.removeBudgetFile(path); err != nil {
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	for path, data := range snapshot.metadata {
		current, readErr := os.ReadFile(path)
		if readErr == nil && bytes.Equal(current, data) {
			continue
		}
		if err := s.writeBudgetFile(path, data); err != nil {
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	for _, path := range snapshot.metadataMissing {
		if err := s.removeBudgetFile(path); err != nil {
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	if restoreErr != nil {
		return errors.Join(restoreErr, s.recoverDiskUsage())
	}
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
	var compressed bytes.Buffer
	zw, err := zstd.NewWriter(&compressed)
	if err != nil {
		return err
	}
	if _, err = zw.Write(jsonl); err == nil {
		err = zw.Close()
	} else {
		_ = zw.Close()
	}
	if err != nil {
		return err
	}
	var encrypted bytes.Buffer
	aw, err := age.Encrypt(&encrypted, s.cfg.Recipient)
	if err != nil {
		return err
	}
	if _, err = io.Copy(aw, bytes.NewReader(compressed.Bytes())); err == nil {
		err = aw.Close()
	} else {
		_ = aw.Close()
	}
	if err != nil {
		return err
	}
	if err = s.writeBudgetFile(part, encrypted.Bytes()); err != nil {
		return err
	}
	stat, err := os.Stat(part)
	if err != nil {
		return err
	}
	pm := PartManifest{SchemaVersion: 1, SourceID: s.cfg.SourceID, Date: date, Sequence: seq, File: filepath.Base(part), EventCount: 1, Bytes: int64(len(jsonl)), CompressedBytes: int64(compressed.Len()), EncryptedBytes: stat.Size(), Complete: true}
	partSummary := emptySummary(s.cfg.Timezone.String())
	applyEvent(&partSummary, e, date, int64(len(jsonl)), int64(compressed.Len()), stat.Size())
	pm.Summary = &partSummary
	if e.EventID != "" {
		pm.EventIDs = []string{e.EventID}
	}
	mb, err := common.Marshal(pm)
	if err != nil {
		_ = os.Remove(part)
		return err
	}
	if err = s.writeBudgetFile(manifestPath(dir, seq), mb); err != nil {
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
	return s.writeBudgetFile(filepath.Join(dir, "summary.json"), b)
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
