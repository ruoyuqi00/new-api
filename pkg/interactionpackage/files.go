package interactionpackage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

// All local data and metadata must stay in ordinary files and directories.
// Checking every ancestor also rejects a symlinked source/date/output directory.
func validateLocalPath(name string, allowMissing bool) error {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return errors.New("invalid local package path")
	}
	for current := absolute; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			if !allowMissing || !os.IsNotExist(err) {
				return errors.New("local package path unavailable")
			}
		} else if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && (current != absolute || !info.Mode().IsRegular())) {
			return errors.New("invalid local package path")
		}
		if filepath.Dir(current) == current {
			return nil
		}
	}
}

func readLocalMetadata(name string) ([]byte, error) {
	if err := validateLocalPath(name, false); err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("package metadata too large or unavailable")
	}
	return data, nil
}

func hashLocalFile(name string) (string, error) {
	if err := validateLocalPath(name, false); err != nil {
		return "", err
	}
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, f)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Hard-link publication is exclusive on both Windows and Unix; Rename may
// replace an existing target on Unix. Only our staging link is removed.
func publishExclusive(staging, final string) error {
	if err := linkExclusive(staging, final); err != nil {
		return err
	}
	return os.Remove(staging)
}

func linkExclusive(staging, final string) error {
	if err := validateLocalPath(staging, false); err != nil {
		return err
	}
	if err := validateLocalPath(final, true); err != nil {
		return err
	}
	if err := os.Link(staging, final); err != nil {
		return errors.New("package destination exists or cannot be published")
	}
	return nil
}

func writeExclusive(name string, data []byte) error {
	if err := validateLocalPath(name, true); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".package-metadata-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publishExclusive(f.Name(), name)
}

func reconcilePackage(c SealConfig, expected PackageManifest) (PackageManifest, bool, error) {
	manifestPath := filepath.Join(c.OutputDir, c.BatchID+".manifest.json")
	pending := manifestPath + ".pending"
	path := manifestPath
	_, err := os.Lstat(path)
	if os.IsNotExist(err) {
		path = pending
		_, err = os.Lstat(path)
	}
	if os.IsNotExist(err) {
		for _, name := range []string{expected.ArchiveName, expected.ArchiveName + ".tmp"} {
			if _, err := os.Lstat(filepath.Join(c.OutputDir, name)); !os.IsNotExist(err) {
				return PackageManifest{}, false, errors.New("uncertified package exists; manual recovery required")
			}
		}
		return PackageManifest{}, false, nil
	}
	data, err := readLocalMetadata(path)
	if err != nil {
		return PackageManifest{}, false, err
	}
	var existing PackageManifest
	if ParseManifest(data, &existing) != nil || existing.SourceID != expected.SourceID || existing.BatchID != expected.BatchID || !existing.WindowStart.Equal(expected.WindowStart) || !existing.WindowEnd.Equal(expected.WindowEnd) || existing.ArchiveName != expected.ArchiveName || existing.ArchiveSize > c.MaxArchiveBytes || !reflect.DeepEqual(existing.Parts, expected.Parts) || !reflect.DeepEqual(existing.Summaries, expected.Summaries) {
		return PackageManifest{}, false, errors.New("existing package conflicts with source snapshot")
	}
	archive := filepath.Join(c.OutputDir, existing.ArchiveName)
	staging := archive + ".tmp"
	archivePath := archive
	if _, err := os.Lstat(archive); os.IsNotExist(err) && path == pending {
		if _, err := os.Lstat(staging); os.IsNotExist(err) {
			return PackageManifest{}, false, errors.New("published package artifact missing; local publication certificate retained")
		}
		archivePath = staging
	}
	hash, err := hashLocalFile(archivePath)
	if err != nil || hash != existing.ArchiveSHA256 {
		return PackageManifest{}, false, errors.New("existing package archive hash mismatch")
	}
	st, err := os.Stat(archivePath)
	if err != nil || st.Size() != existing.ArchiveSize {
		return PackageManifest{}, false, errors.New("existing package archive size mismatch")
	}
	if archivePath == staging {
		if err := publishExclusive(staging, archive); err != nil {
			return PackageManifest{}, false, err
		}
	}
	if path == manifestPath {
		if _, err := os.Lstat(pending); os.IsNotExist(err) {
			if err := writeExclusive(pending, data); err != nil {
				return PackageManifest{}, false, err
			}
		}
	}
	if path == pending {
		if err := linkExclusive(pending, manifestPath); err != nil {
			return PackageManifest{}, false, err
		}
	}
	return existing, true, nil
}
