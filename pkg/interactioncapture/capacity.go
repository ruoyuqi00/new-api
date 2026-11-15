package interactioncapture

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/shirou/gopsutil/disk"
)

// Recover both live capture files and any package staging left by a restart.
// The extra reservation covers a second encrypted archive and its manifest.
func (s *Store) recoverDiskUsage() error {
	s.fileSizes = make(map[string]int64)
	s.diskUsed, s.stagingBytes = 0, 0
	for _, root := range []string{s.cfg.RootDir, s.cfg.PackageDir} {
		if root == "" {
			continue
		}
		err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if os.IsNotExist(walkErr) {
				return nil
			}
			if walkErr != nil {
				return walkErr
			}
			if info.IsDir() {
				return nil
			}
			if _, counted := s.fileSizes[path]; counted {
				return nil
			}
			allocated := ((info.Size() + 4095) / 4096) * 4096
			s.fileSizes[path] = allocated
			s.diskUsed += allocated
			if strings.HasSuffix(path, ".jsonl.zst.age") {
				s.stagingBytes += allocated + 4096
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) writeBudgetFile(path string, data []byte) error {
	allocated := ((int64(len(data)) + 4095) / 4096) * 4096
	previous := s.fileSizes[path]
	stagingGrowth := int64(0)
	if strings.HasSuffix(path, ".jsonl.zst.age") {
		stagingGrowth = allocated + 4096
	}
	remaining := s.cfg.MaxDiskBytes - s.diskUsed - s.stagingBytes
	if remaining < allocated || remaining-allocated < stagingGrowth {
		return ErrCapacity
	}
	needed := uint64(s.cfg.MinFreeBytes) + uint64(s.stagingBytes) + uint64(allocated) + uint64(stagingGrowth)
	for _, root := range []string{s.cfg.RootDir, s.cfg.PackageDir} {
		if root == "" {
			continue
		}
		usage, err := disk.Usage(root)
		if err != nil {
			return errors.New("capture free space unavailable")
		}
		if usage.Free < needed {
			return ErrCapacity
		}
	}
	if err := atomicWrite(path, data); err != nil {
		return err
	}
	s.diskUsed += allocated - previous
	s.fileSizes[path] = allocated
	s.stagingBytes += stagingGrowth
	return nil
}

func (s *Store) removeBudgetFile(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	allocated, counted := s.fileSizes[path]
	if !counted {
		return nil
	}
	s.diskUsed -= allocated
	if strings.HasSuffix(path, ".jsonl.zst.age") {
		s.stagingBytes -= allocated + 4096
	}
	delete(s.fileSizes, path)
	return nil
}
