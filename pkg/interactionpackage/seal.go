package interactionpackage

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/klauspost/compress/zstd"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type SealConfig struct {
	RootDir, OutputDir, SourceID, BatchID string
	WindowStart, WindowEnd                time.Time
	Recipient                             age.Recipient
	MaxArchiveBytes                       int64
}

func Seal(c SealConfig) (m PackageManifest, err error) {
	if c.RootDir == "" || c.OutputDir == "" || !safeID.MatchString(c.SourceID) || !safeID.MatchString(c.BatchID) || c.Recipient == nil || c.WindowStart.IsZero() || !c.WindowEnd.After(c.WindowStart) {
		return m, errors.New("invalid seal config")
	}
	if c.MaxArchiveBytes <= 0 {
		c.MaxArchiveBytes = 1 << 30
	}
	if err = os.MkdirAll(c.OutputDir, 0700); err != nil {
		return m, err
	}
	files, _ := filepath.Glob(filepath.Join(c.RootDir, c.SourceID, "*", "part-*.jsonl.zst.age"))
	if len(files) == 0 {
		return m, errors.New("no completed parts")
	}
	sort.Strings(files)
	archive := c.BatchID + ".tar.zst.age"
	tmp := filepath.Join(c.OutputDir, archive+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return m, err
	}
	published := false
	defer func() {
		if !published {
			os.Remove(tmp)
		}
	}()
	h := sha256.New()
	aw, err := age.Encrypt(io.MultiWriter(f, h), c.Recipient)
	if err != nil {
		f.Close()
		return m, err
	}
	defer aw.Close()
	zw, err := zstd.NewWriter(aw)
	if err != nil {
		aw.Close()
		f.Close()
		return m, err
	}
	defer zw.Close()
	tw := tar.NewWriter(zw)
	defer tw.Close()
	m = PackageManifest{SchemaVersion: 1, SourceID: c.SourceID, BatchID: c.BatchID, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd, ArchiveName: archive}
	re := regexp.MustCompile(`^part-[0-9]{6}\.jsonl\.zst\.age$`)
	seenDates := map[string]bool{}
	seenSeq := map[string]map[int]bool{}
	for _, p := range files {
		date := filepath.Base(filepath.Dir(p))
		if _, e := time.Parse("2006-01-02", date); e != nil {
			return PackageManifest{}, e
		}
		loc := c.WindowStart.Location()
		day, _ := time.ParseInLocation("2006-01-02", date, loc)
		stt := c.WindowStart.In(loc)
		ett := c.WindowEnd.In(loc)
		startDay := time.Date(stt.Year(), stt.Month(), stt.Day(), 0, 0, 0, 0, loc)
		endDay := time.Date(ett.Year(), ett.Month(), ett.Day(), 0, 0, 0, 0, loc)
		if day.Before(startDay) || day.After(endDay) {
			return PackageManifest{}, errors.New("part outside window")
		}
		if !re.MatchString(filepath.Base(p)) {
			return PackageManifest{}, errors.New("invalid part name")
		}
		base := strings.TrimSuffix(filepath.Base(p), ".jsonl.zst.age")
		mb, e := os.ReadFile(filepath.Join(filepath.Dir(p), base+".json"))
		if e != nil {
			return PackageManifest{}, errors.New("missing part manifest")
		}
		var pm struct {
			SourceID       string `json:"source_id"`
			Date           string `json:"date"`
			File           string `json:"file"`
			Sequence       int    `json:"sequence"`
			EncryptedBytes int64  `json:"encrypted_bytes"`
			Complete       bool   `json:"complete"`
		}
		if common.Unmarshal(mb, &pm) != nil || !pm.Complete || pm.Sequence <= 0 || pm.SourceID != c.SourceID || pm.Date != date || pm.File != filepath.Base(p) {
			return PackageManifest{}, errors.New("invalid part manifest")
		}
		if seenSeq[date] == nil {
			seenSeq[date] = map[int]bool{}
		}
		if seenSeq[date][pm.Sequence] {
			return m, errors.New("duplicate sequence")
		}
		seenSeq[date][pm.Sequence] = true
		st, e := os.Lstat(p)
		if e != nil || st.Mode()&os.ModeSymlink != 0 {
			return PackageManifest{}, errors.New("invalid part")
		}
		in, e := os.Open(p)
		if e != nil {
			return m, e
		}
		if pm.EncryptedBytes > 0 && pm.EncryptedBytes != st.Size() {
			in.Close()
			return m, errors.New("part size mismatch")
		}
		rel := date + "/" + filepath.Base(p)
		if e = tw.WriteHeader(&tar.Header{Name: rel, Mode: 0600, Size: st.Size(), ModTime: time.Unix(0, 0)}); e == nil {
			_, e = io.Copy(tw, in)
		}
		in.Close()
		if e != nil {
			return m, e
		}
		ph := sha256.New()
		vf, _ := os.Open(p)
		io.Copy(ph, vf)
		vf.Close()
		m.Parts = append(m.Parts, Part{Name: rel, Date: date, Sequence: pm.Sequence, Size: st.Size(), SHA256: hex.EncodeToString(ph.Sum(nil))})
		if !seenDates[date] {
			seenDates[date] = true
			summaryName := date + "/summary.json"
			summaryPath := filepath.Join(filepath.Dir(p), "summary.json")
			sb, se := os.ReadFile(summaryPath)
			if se != nil {
				return m, errors.New("missing summary")
			}
			lowSummary := strings.ToLower(string(sb))
			for _, fk := range forbiddenKeys {
				if strings.Contains(lowSummary, `"`+fk+`"`) {
					return m, errors.New("forbidden summary metadata")
				}
			}
			var summary struct {
				Date string `json:"date"`
			}
			if common.Unmarshal(sb, &summary) != nil || summary.Date != "" && summary.Date != date {
				return m, errors.New("invalid summary")
			}
			if len(sb) == 0 {
				return m, errors.New("empty summary")
			}
			if e = tw.WriteHeader(&tar.Header{Name: summaryName, Mode: 0600, Size: int64(len(sb)), ModTime: time.Unix(0, 0)}); e != nil {
				return m, e
			}
			if _, e = tw.Write(sb); e != nil {
				return m, e
			}
			m.Summaries = append(m.Summaries, summaryName)
		}
	}
	for _, seqs := range seenSeq {
		for i := 1; i <= len(seqs); i++ {
			if !seqs[i] {
				return PackageManifest{}, errors.New("missing sequence")
			}
		}
	}
	if err = tw.Close(); err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = aw.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return PackageManifest{}, err
	}
	st, e := os.Stat(tmp)
	if e != nil {
		return m, e
	}
	m.ArchiveSize = st.Size()
	m.ArchiveSHA256 = hex.EncodeToString(h.Sum(nil))
	if m.ArchiveSize > c.MaxArchiveBytes {
		return PackageManifest{}, errors.New("archive too large")
	}
	final := filepath.Join(c.OutputDir, archive)
	if err = os.Rename(tmp, final); err != nil {
		return m, err
	}
	b, e := common.Marshal(m)
	if e != nil {
		os.Remove(final)
		return m, e
	}
	if err = atomicWrite(filepath.Join(c.OutputDir, c.BatchID+".manifest.json"), b); err != nil {
		os.Remove(final)
		return m, err
	}
	published = true
	return m, nil
}
func atomicWrite(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
