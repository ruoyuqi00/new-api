package interactionpackage

import (
	"encoding/hex"
	"errors"
	"github.com/QuantumNous/new-api/common"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrMalformedManifest = errors.New("malformed package manifest")
var forbiddenKeys = []string{"request_text", "response_text", "event_id", "authorization", "cookie", "client_ip", "source_to_machine", "user_id", "hostname", "path"}
var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func ParseManifest(data []byte, m *PackageManifest) error {
	if m == nil || common.Unmarshal(data, m) != nil {
		return ErrMalformedManifest
	}
	archiveHashOK := false
	if len(m.ArchiveSHA256) == 64 {
		_, err := hex.DecodeString(m.ArchiveSHA256)
		archiveHashOK = err == nil
	}
	if m.SchemaVersion < 1 || !safeID.MatchString(m.SourceID) || !safeID.MatchString(m.BatchID) || m.WindowStart.IsZero() || !m.WindowEnd.After(m.WindowStart) || m.ArchiveName == "" || m.ArchiveSize <= 0 || !regexp.MustCompile(`^[A-Za-z0-9._-]+\.tar\.zst\.age$`).MatchString(m.ArchiveName) || !archiveHashOK || len(m.Parts) == 0 {
		return ErrMalformedManifest
	}
	for _, p := range m.Parts {
		if p.Name == "" || filepath.IsAbs(p.Name) || path.Clean(p.Name) != p.Name || strings.HasPrefix(p.Name, "../") || p.Size <= 0 || !safeID.MatchString(path.Base(path.Dir(p.Name))) || len(p.SHA256) != 64 {
			return ErrMalformedManifest
		}
		if _, err := hex.DecodeString(p.SHA256); err != nil {
			return ErrMalformedManifest
		}
		if _, err := time.Parse("2006-01-02", p.Date); err != nil {
			return ErrMalformedManifest
		}
	}
	low := strings.ToLower(string(data))
	for _, k := range forbiddenKeys {
		if strings.Contains(low, `"`+k+`"`) {
			return ErrMalformedManifest
		}
	}
	return nil
}
