package interactionpackage

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/klauspost/compress/zstd"
)

type SealConfig struct {
	RootDir, OutputDir, SourceID, BatchID string
	WindowStart, WindowEnd                time.Time
	// Timezone controls date partitions; nil means UTC. Times are absolute instants.
	Timezone           *time.Location
	Recipient          age.Recipient
	MaxArchiveBytes    int64
	MaxCiphertextBytes int64
}

type sealPart struct {
	path, date, hash, metadataHash string
	manifest                       sealPartManifest
	size                           int64
}

type sealPartManifest struct {
	SchemaVersion   int                         `json:"schema_version"`
	SourceID        string                      `json:"source_id"`
	Date            string                      `json:"date"`
	Sequence        int                         `json:"sequence"`
	File            string                      `json:"file"`
	EventCount      int64                       `json:"event_count"`
	Bytes           int64                       `json:"bytes"`
	CompressedBytes int64                       `json:"compressed_bytes"`
	EncryptedBytes  int64                       `json:"encrypted_bytes"`
	Complete        bool                        `json:"complete"`
	Summary         *interactioncapture.Summary `json:"summary,omitempty"`
	EventIDs        []string                    `json:"event_ids,omitempty"`
}

func validPartManifestKeys(raw map[string]json.RawMessage) bool {
	allowed := map[string]bool{"schema_version": true, "source_id": true, "date": true, "sequence": true, "file": true, "event_count": true, "bytes": true, "compressed_bytes": true, "encrypted_bytes": true, "complete": true, "summary": true, "event_ids": true}
	if len(raw) < len(allowed)-2 || len(raw) > len(allowed) {
		return false
	}
	for key := range raw {
		if !allowed[key] {
			return false
		}
	}
	for key := range allowed {
		if key != "summary" && key != "event_ids" && raw[key] == nil {
			return false
		}
	}
	return true
}

// Seal retains the single-package API. A completed package is reconciled and
// reused, never replaced with newly randomized encryption.
func Seal(c SealConfig) (PackageManifest, error) {
	parts, summaries, err := collectSealParts(&c)
	if err != nil {
		return PackageManifest{}, err
	}
	return sealParts(c, parts, summaries)
}

func collectSealParts(c *SealConfig) ([]sealPart, map[string][]byte, error) {
	if c.RootDir == "" || c.OutputDir == "" || !safeID.MatchString(c.SourceID) || !safeID.MatchString(c.BatchID) || forbiddenValue(c.SourceID) || forbiddenValue(c.BatchID) || c.Recipient == nil || c.WindowStart.IsZero() || !c.WindowEnd.After(c.WindowStart) {
		return nil, nil, errors.New("invalid seal config")
	}
	if c.Timezone == nil {
		c.Timezone = time.UTC
	}
	if c.Timezone.String() != "UTC" && c.Timezone.String() != "Asia/Shanghai" {
		return nil, nil, errors.New("unsupported package timezone")
	}
	c.WindowStart, c.WindowEnd = c.WindowStart.In(c.Timezone), c.WindowEnd.In(c.Timezone)
	if c.MaxArchiveBytes <= 0 {
		c.MaxArchiveBytes = 1 << 30
	}
	if c.MaxCiphertextBytes <= 0 {
		c.MaxCiphertextBytes = 512 << 20
	}
	if err := validateLocalPath(filepath.Join(c.RootDir, c.SourceID), false); err != nil {
		return nil, nil, err
	}
	files, err := filepath.Glob(filepath.Join(c.RootDir, c.SourceID, "*", "part-*.jsonl.zst.age"))
	if err != nil {
		return nil, nil, err
	}
	if len(files) == 0 {
		return nil, nil, errors.New("no completed parts")
	}
	sort.Strings(files)
	parts := make([]sealPart, 0, len(files))
	summaries := map[string][]byte{}
	nextSequence := map[string]int{}
	aggregates := map[string]*interactioncapture.Summary{}
	missingPartSummaries := map[string]bool{}
	for _, p := range files {
		date, base := filepath.Base(filepath.Dir(p)), filepath.Base(p)
		if _, err := time.Parse("2006-01-02", date); err != nil || !dateOverlapsWindow(date, c.WindowStart, c.WindowEnd) {
			return nil, nil, errors.New("part outside window")
		}
		if !partNamePattern.MatchString(base) {
			return nil, nil, errors.New("invalid part name")
		}
		if err := validateLocalPath(p, false); err != nil {
			return nil, nil, err
		}
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			return nil, nil, errors.New("invalid part")
		}
		mb, err := readLocalMetadata(strings.TrimSuffix(p, ".jsonl.zst.age") + ".json")
		if err != nil {
			return nil, nil, errors.New("missing part manifest")
		}
		var pm sealPartManifest
		var raw map[string]json.RawMessage
		pathSequence, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(base, "part-"), ".jsonl.zst.age"))
		if common.Unmarshal(mb, &raw) != nil || !validPartManifestKeys(raw) || common.Unmarshal(mb, &pm) != nil || pm.SchemaVersion != 1 || !pm.Complete || pm.Sequence <= 0 || pm.Sequence != pathSequence || pm.EventCount <= 0 || pm.SourceID != c.SourceID || pm.Date != date || pm.File != base || pm.EncryptedBytes != st.Size() || pm.Bytes <= 0 || pm.CompressedBytes <= 0 || int64(len(pm.EventIDs)) > pm.EventCount {
			return nil, nil, errors.New("invalid part manifest")
		}
		seenEventIDs := map[string]bool{}
		for _, eventID := range pm.EventIDs {
			if !safeID.MatchString(eventID) || seenEventIDs[eventID] {
				return nil, nil, errors.New("invalid local event token")
			}
			if address, err := netip.ParseAddr(eventID); err == nil && address.IsValid() {
				return nil, nil, errors.New("invalid local event token")
			}
			seenEventIDs[eventID] = true
		}
		// Generated local dedup tokens are never copied into public metadata.
		delete(raw, "event_ids")
		if scanForbidden(raw) != nil {
			return nil, nil, errors.New("invalid part metadata")
		}
		if pm.Sequence != nextSequence[date]+1 {
			return nil, nil, errors.New("missing sequence")
		}
		nextSequence[date] = pm.Sequence
		if pm.Summary != nil {
			sb, err := common.Marshal(pm.Summary)
			if err != nil || validateSummary(sb, date, *c) != nil || pm.Summary.UnsealedParts != 1 || pm.Summary.TotalRequests != pm.EventCount || pm.Summary.JSONLBytes != pm.Bytes || pm.Summary.CompressedBytes != pm.CompressedBytes || pm.Summary.EncryptedBytes != pm.EncryptedBytes {
				return nil, nil, errors.New("inconsistent part summary")
			}
			if aggregates[date] == nil {
				aggregates[date] = &interactioncapture.Summary{Models: map[string]interactioncapture.ModelSummary{}}
			}
			mergePackageSummary(aggregates[date], *pm.Summary)
		} else {
			missingPartSummaries[date] = true
		}
		// Keep only bounded metadata, not a model map per event, during discovery.
		pm.Summary = nil
		pm.EventIDs = nil
		hash, err := hashLocalFile(p)
		if err != nil {
			return nil, nil, err
		}
		mh := sha256.Sum256(mb)
		parts = append(parts, sealPart{path: p, date: date, manifest: pm, size: st.Size(), hash: hash, metadataHash: hex.EncodeToString(mh[:])})
		if summaries[date] == nil {
			sb, err := readLocalMetadata(filepath.Join(filepath.Dir(p), "summary.json"))
			if err != nil || validateSummary(sb, date, *c) != nil {
				return nil, nil, errors.New("invalid daily summary")
			}
			summaries[date] = sb
		}
	}
	for date, data := range summaries {
		var daily interactioncapture.Summary
		if common.Unmarshal(data, &daily) != nil {
			return nil, nil, errors.New("invalid daily summary")
		}
		var count, jsonlBytes, compressedBytes, encryptedBytes int64
		for _, part := range parts {
			if part.date != date {
				continue
			}
			count += part.manifest.EventCount
			jsonlBytes += part.manifest.Bytes
			compressedBytes += part.manifest.CompressedBytes
			encryptedBytes += part.size
		}
		if daily.UnsealedParts != nextSequence[date] || daily.TotalRequests != count || daily.JSONLBytes != jsonlBytes || daily.CompressedBytes != compressedBytes || daily.EncryptedBytes != encryptedBytes {
			return nil, nil, errors.New("inconsistent daily summary")
		}
		if !missingPartSummaries[date] {
			aggregate := aggregates[date]
			if aggregate.InputBytes != daily.InputBytes || aggregate.OutputBytes != daily.OutputBytes || !aggregate.WindowStart.Equal(daily.WindowStart) || !aggregate.WindowEnd.Equal(daily.WindowEnd) || !reflect.DeepEqual(aggregate.Models, daily.Models) {
				return nil, nil, errors.New("daily summary conflicts with committed parts")
			}
		}
	}
	if err := validateLocalPath(c.OutputDir, true); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(c.OutputDir, 0700); err != nil {
		return nil, nil, err
	}
	return parts, summaries, nil
}

func sealParts(c SealConfig, parts []sealPart, summaries map[string][]byte) (m PackageManifest, err error) {
	m = PackageManifest{SchemaVersion: 1, SourceID: c.SourceID, BatchID: c.BatchID, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd, ArchiveName: c.BatchID + ".tar.zst.age"}
	for _, part := range parts {
		m.Parts = append(m.Parts, Part{Name: part.date + "/" + filepath.Base(part.path), Date: part.date, Sequence: part.manifest.Sequence, Size: part.size, SHA256: part.hash})
	}
	dates := make([]string, 0, len(summaries))
	for date := range summaries {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		m.Summaries = append(m.Summaries, date+"/summary.json")
	}
	if existing, found, err := reconcilePackage(c, m); found || err != nil {
		return existing, err
	}
	final := filepath.Join(c.OutputDir, m.ArchiveName)
	tmp := final + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return PackageManifest{}, errors.New("package staging already exists or is unavailable")
	}
	committed := false
	defer func() {
		_ = f.Close()
		if !committed {
			_ = os.Remove(tmp)
		}
	}()
	hash := sha256.New()
	bounded := &archiveLimitWriter{writer: io.MultiWriter(f, hash), remaining: c.MaxArchiveBytes}
	aw, err := age.Encrypt(bounded, c.Recipient)
	if err != nil {
		return PackageManifest{}, err
	}
	zw, err := zstd.NewWriter(aw, zstd.WithEncoderConcurrency(1))
	if err != nil {
		_ = aw.Close()
		return PackageManifest{}, err
	}
	tw := tar.NewWriter(zw)
	defer aw.Close()
	defer zw.Close()
	defer tw.Close()
	for _, part := range parts {
		if err := validateLocalPath(part.path, false); err != nil {
			return PackageManifest{}, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: part.date + "/" + filepath.Base(part.path), Mode: 0600, Size: part.size, ModTime: time.Unix(0, 0)}); err != nil {
			return PackageManifest{}, err
		}
		in, err := os.Open(part.path)
		if err != nil {
			return PackageManifest{}, err
		}
		h := sha256.New()
		n, copyErr := io.Copy(tw, io.TeeReader(in, h))
		closeErr := in.Close()
		if copyErr != nil || closeErr != nil || n != part.size || hex.EncodeToString(h.Sum(nil)) != part.hash {
			return PackageManifest{}, errors.New("source part changed while sealing")
		}
	}
	for _, date := range dates {
		data := summaries[date]
		if err := tw.WriteHeader(&tar.Header{Name: date + "/summary.json", Mode: 0600, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			return PackageManifest{}, err
		}
		if _, err := tw.Write(data); err != nil {
			return PackageManifest{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return PackageManifest{}, err
	}
	if err := zw.Close(); err != nil {
		return PackageManifest{}, err
	}
	if err := aw.Close(); err != nil {
		return PackageManifest{}, err
	}
	if err := f.Sync(); err != nil {
		return PackageManifest{}, err
	}
	if err := f.Close(); err != nil {
		return PackageManifest{}, err
	}
	m.ArchiveSize = c.MaxArchiveBytes - bounded.remaining
	m.ArchiveSHA256 = hex.EncodeToString(hash.Sum(nil))
	data, err := common.Marshal(m)
	if err != nil || ParseManifest(data, &m) != nil {
		return PackageManifest{}, errors.New("invalid sealed manifest")
	}
	// Persist certification before exposing the eligible manifest. Retain this
	// local certificate after sender cleanup, so a published batch can never be
	// re-encrypted with a different digest. It certifies local packaging only.
	pending := filepath.Join(c.OutputDir, c.BatchID+".manifest.json.pending")
	if err := writeExclusive(pending, data); err != nil {
		return PackageManifest{}, err
	}
	committed = true
	if err := publishExclusive(tmp, final); err != nil {
		return PackageManifest{}, err
	}
	if err := linkExclusive(pending, filepath.Join(c.OutputDir, c.BatchID+".manifest.json")); err != nil {
		return PackageManifest{}, err
	}
	return m, nil
}

type archiveLimitWriter struct {
	writer    io.Writer
	remaining int64
}

func (w *archiveLimitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, errors.New("archive too large")
	}
	n, err := w.writer.Write(p)
	w.remaining -= int64(n)
	return n, err
}

func dateOverlapsWindow(date string, start, end time.Time) bool {
	day, err := time.ParseInLocation("2006-01-02", date, start.Location())
	return err == nil && day.Before(end) && day.AddDate(0, 0, 1).After(start)
}
