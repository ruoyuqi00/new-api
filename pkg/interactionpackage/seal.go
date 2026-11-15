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
	"time"
)

type SealConfig struct {
	RootDir         string
	OutputDir       string
	SourceID        string
	BatchID         string
	WindowStart     time.Time
	WindowEnd       time.Time
	Recipient       age.Recipient
	MaxArchiveBytes int64
}

func Seal(c SealConfig) (PackageManifest, error) {
	var m PackageManifest
	if c.RootDir == "" || c.OutputDir == "" || c.SourceID == "" || c.BatchID == "" || c.Recipient == nil || c.WindowStart.IsZero() || !c.WindowEnd.After(c.WindowStart) {
		return m, errors.New("invalid seal config")
	}
	if !safeID.MatchString(c.SourceID) || !safeID.MatchString(c.BatchID) {
		return m, errors.New("invalid source or batch id")
	}
	if c.MaxArchiveBytes <= 0 {
		c.MaxArchiveBytes = 1 << 30
	}
	if err := os.MkdirAll(c.OutputDir, 0700); err != nil {
		return m, err
	}
	files, err := filepath.Glob(filepath.Join(c.RootDir, c.SourceID, "*", "part-*.jsonl.zst.age"))
	if err != nil || len(files) == 0 {
		return m, errors.New("no completed parts")
	}
	archive := c.BatchID + ".tar.zst.age"
	tmp := filepath.Join(c.OutputDir, archive+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return m, err
	}
	h := sha256.New()
	mw := io.MultiWriter(f, h)
	aw, err := age.Encrypt(mw, c.Recipient)
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return m, err
	}
	zw, err := zstd.NewWriter(aw)
	if err != nil {
		return m, err
	}
	tw := tar.NewWriter(zw)
	m = PackageManifest{SchemaVersion: 1, SourceID: c.SourceID, BatchID: c.BatchID, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd, ArchiveName: archive}
	for _, p := range files {
		st, e := os.Lstat(p)
		if e != nil || st.Mode()&os.ModeSymlink != 0 {
			tw.Close()
			zw.Close()
			aw.Close()
			f.Close()
			os.Remove(tmp)
			return PackageManifest{}, errors.New("invalid part")
		}
		rel := filepath.Base(filepath.Dir(p)) + "/" + filepath.Base(p)
		in, e := os.Open(p)
		if e != nil {
			return PackageManifest{}, e
		}
		info, _ := in.Stat()
		if info.Size() > c.MaxArchiveBytes {
			return PackageManifest{}, errors.New("archive too large")
		}
		if e = tw.WriteHeader(&tar.Header{Name: rel, Mode: 0600, Size: info.Size(), ModTime: time.Unix(0, 0)}); e == nil {
			_, e = io.Copy(tw, in)
		}
		in.Close()
		if e != nil {
			return PackageManifest{}, e
		}
		m.Parts = append(m.Parts, Part{Name: rel, Size: info.Size()})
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
		os.Remove(tmp)
		return PackageManifest{}, err
	}
	st, _ := os.Stat(tmp)
	m.ArchiveSize = st.Size()
	m.ArchiveSHA256 = hex.EncodeToString(h.Sum(nil))
	if m.ArchiveSize > c.MaxArchiveBytes {
		os.Remove(tmp)
		return PackageManifest{}, errors.New("archive too large")
	}
	if err = os.Rename(tmp, filepath.Join(c.OutputDir, archive)); err != nil {
		return PackageManifest{}, err
	}
	b, _ := common.Marshal(m)
	if err = atomicWrite(filepath.Join(c.OutputDir, c.BatchID+".manifest.json"), b); err != nil {
		return PackageManifest{}, err
	}
	return m, nil
}
func atomicWrite(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
