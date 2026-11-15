package interactionpackage

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/klauspost/compress/zstd"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type SealConfig struct {
	RootDir, OutputDir, SourceID, BatchID string
	WindowStart, WindowEnd                time.Time
	Recipient                             age.Recipient
	MaxArchiveBytes                       int64
}

type sealPart struct {
	path, date string
	manifest   sealPartManifest
	size       int64
	hash       string
}

type sealPartManifest struct {
	SchemaVersion   int    `json:"schema_version"`
	SourceID        string `json:"source_id"`
	Date            string `json:"date"`
	Sequence        int    `json:"sequence"`
	File            string `json:"file"`
	EventCount      int64  `json:"event_count"`
	Bytes           int64  `json:"bytes"`
	CompressedBytes int64  `json:"compressed_bytes"`
	EncryptedBytes  int64  `json:"encrypted_bytes"`
	Complete        bool   `json:"complete"`
}

func validPartManifestKeys(raw map[string]json.RawMessage) bool {
	allowed := map[string]bool{"schema_version": true, "source_id": true, "date": true, "sequence": true, "file": true, "event_count": true, "bytes": true, "compressed_bytes": true, "encrypted_bytes": true, "complete": true}
	if len(raw) != len(allowed) {
		return false
	}
	for key := range raw {
		if !allowed[key] {
			return false
		}
	}
	return true
}

func Seal(c SealConfig) (m PackageManifest, err error) {
	if c.RootDir == "" || c.OutputDir == "" || !safeID.MatchString(c.SourceID) || !safeID.MatchString(c.BatchID) || c.Recipient == nil || c.WindowStart.IsZero() || !c.WindowEnd.After(c.WindowStart) {
		return m, errors.New("invalid seal config")
	}
	if c.MaxArchiveBytes <= 0 {
		c.MaxArchiveBytes = 1 << 30
	}
	files, err := filepath.Glob(filepath.Join(c.RootDir, c.SourceID, "*", "part-*.jsonl.zst.age"))
	if err != nil {
		return m, err
	}
	if len(files) == 0 {
		return m, errors.New("no completed parts")
	}
	sort.Strings(files)
	parts := make([]sealPart, 0, len(files))
	seenDates := map[string]bool{}
	seenSeq := map[string]map[int]bool{}
	for _, p := range files {
		date := filepath.Base(filepath.Dir(p))
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return m, errors.New("invalid part date")
		}
		if !dateOverlapsWindow(date, c.WindowStart, c.WindowEnd) {
			return m, errors.New("part outside window")
		}
		base := filepath.Base(p)
		if !regexp.MustCompile(`^part-[0-9]{6}\.jsonl\.zst\.age$`).MatchString(base) {
			return m, errors.New("invalid part name")
		}
		pathSequence, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(base, "part-"), ".jsonl.zst.age"))
		st, err := os.Lstat(p)
		if err != nil {
			return m, err
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return m, errors.New("invalid part")
		}
		mb, err := os.ReadFile(filepath.Join(filepath.Dir(p), strings.TrimSuffix(base, ".jsonl.zst.age")+".json"))
		if err != nil {
			return m, errors.New("missing part manifest")
		}
		var pm sealPartManifest
		var rawManifest map[string]json.RawMessage
		if common.Unmarshal(mb, &rawManifest) != nil || !validPartManifestKeys(rawManifest) || scanForbidden(rawManifest) != nil || common.Unmarshal(mb, &pm) != nil || pm.SchemaVersion != 1 || !pm.Complete || pm.Sequence <= 0 || pm.Sequence != pathSequence || pm.EventCount <= 0 || pm.SourceID != c.SourceID || pm.Date != date || pm.File != base || pm.EncryptedBytes != st.Size() || pm.Bytes <= 0 || pm.CompressedBytes <= 0 {
			return m, errors.New("invalid part manifest")
		}
		if seenSeq[date] == nil {
			seenSeq[date] = map[int]bool{}
		}
		if seenSeq[date][pm.Sequence] {
			return m, errors.New("duplicate sequence")
		}
		seenSeq[date][pm.Sequence] = true
		in, err := os.Open(p)
		if err != nil {
			return m, err
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, in)
		closeErr := in.Close()
		if copyErr != nil {
			return m, copyErr
		}
		if closeErr != nil {
			return m, closeErr
		}
		parts = append(parts, sealPart{path: p, date: date, manifest: pm, size: st.Size(), hash: hex.EncodeToString(h.Sum(nil))})
		if !seenDates[date] {
			seenDates[date] = true
			summaryPath := filepath.Join(filepath.Dir(p), "summary.json")
			sb, err := os.ReadFile(summaryPath)
			if err != nil {
				return m, errors.New("missing summary")
			}
			if err := validateSummary(sb, date, c); err != nil {
				return m, err
			}
		}
	}
	for date, seqs := range seenSeq {
		for i := 1; i <= len(seqs); i++ {
			if !seqs[i] {
				return m, errors.New("missing sequence")
			}
		}
		_ = date
	}
	if len(parts) == 0 {
		return m, errors.New("no completed parts")
	}
	if err := os.MkdirAll(c.OutputDir, 0700); err != nil {
		return m, err
	}
	archive := c.BatchID + ".tar.zst.age"
	tmp := filepath.Join(c.OutputDir, archive+".tmp")
	final := filepath.Join(c.OutputDir, archive)
	manifestPath := filepath.Join(c.OutputDir, c.BatchID+".manifest.json")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return m, err
	}
	published := false
	writersClosed := false
	defer func() {
		if !writersClosed {
			_ = f.Close()
		}
		if !published {
			_ = os.Remove(tmp)
			_ = os.Remove(final)
		}
	}()
	hashWriter := sha256.New()
	aw, err := age.Encrypt(io.MultiWriter(f, hashWriter), c.Recipient)
	if err != nil {
		return m, err
	}
	zw, err := zstd.NewWriter(aw)
	if err != nil {
		_ = aw.Close()
		return m, err
	}
	tw := tar.NewWriter(zw)
	m = PackageManifest{SchemaVersion: 1, SourceID: c.SourceID, BatchID: c.BatchID, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd, ArchiveName: archive}
	for _, p := range parts {
		rel := p.date + "/" + filepath.Base(p.path)
		if err = tw.WriteHeader(&tar.Header{Name: rel, Mode: 0600, Size: p.size, ModTime: time.Unix(0, 0)}); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, err
		}
		in, openErr := os.Open(p.path)
		if openErr != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, openErr
		}
		_, copyErr := io.Copy(tw, in)
		closeErr := in.Close()
		if copyErr != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, copyErr
		}
		if closeErr != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, closeErr
		}
		m.Parts = append(m.Parts, Part{Name: rel, Date: p.date, Sequence: p.manifest.Sequence, Size: p.size, SHA256: p.hash})
	}
	for _, date := range sortedDates(seenDates) {
		summaryName := date + "/summary.json"
		sb, readErr := os.ReadFile(filepath.Join(c.RootDir, c.SourceID, date, "summary.json"))
		if readErr != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, readErr
		}
		if err = tw.WriteHeader(&tar.Header{Name: summaryName, Mode: 0600, Size: int64(len(sb)), ModTime: time.Unix(0, 0)}); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, err
		}
		if _, err = tw.Write(sb); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			_ = aw.Close()
			return PackageManifest{}, err
		}
		m.Summaries = append(m.Summaries, summaryName)
	}
	if err = tw.Close(); err == nil {
		err = zw.Close()
	} else {
		_ = zw.Close()
	}
	if err == nil {
		err = aw.Close()
	} else {
		_ = aw.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	writersClosed = true
	if err != nil {
		return PackageManifest{}, err
	}
	st, err := os.Stat(tmp)
	if err != nil {
		return m, err
	}
	m.ArchiveSize = st.Size()
	m.ArchiveSHA256 = hex.EncodeToString(hashWriter.Sum(nil))
	if m.ArchiveSize > c.MaxArchiveBytes {
		return PackageManifest{}, errors.New("archive too large")
	}
	if err = os.Rename(tmp, final); err != nil {
		return m, err
	}
	b, err := common.Marshal(m)
	if err != nil {
		return m, err
	}
	if err = atomicWrite(manifestPath, b); err != nil {
		return m, err
	}
	published = true
	return m, nil
}

func dateOverlapsWindow(date string, start, end time.Time) bool {
	loc := start.Location()
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return false
	}
	return day.Before(end.In(loc)) && day.AddDate(0, 0, 1).After(start.In(loc))
}

func sortedDates(dates map[string]bool) []string {
	out := make([]string, 0, len(dates))
	for date := range dates {
		out = append(out, date)
	}
	sort.Strings(out)
	return out
}

func atomicWrite(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
