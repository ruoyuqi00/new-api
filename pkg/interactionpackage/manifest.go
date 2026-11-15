package interactionpackage

import (
	"encoding/hex"
	"errors"
	"github.com/QuantumNous/new-api/common"
	"net/netip"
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
		parts := strings.Split(p.Name, "/")
		if len(parts) != 2 || p.Name == "" || filepath.IsAbs(p.Name) || path.Clean(p.Name) != p.Name || strings.HasPrefix(p.Name, "../") || p.Size <= 0 || !safeID.MatchString(parts[0]) || !regexp.MustCompile(`^part-[0-9]{6}\.jsonl\.zst\.age$`).MatchString(parts[1]) || len(p.SHA256) != 64 {
			return ErrMalformedManifest
		}
		if _, err := hex.DecodeString(p.SHA256); err != nil {
			return ErrMalformedManifest
		}
		if _, err := time.Parse("2006-01-02", p.Date); err != nil {
			return ErrMalformedManifest
		}
	}
	seen := map[string]map[int]bool{}
	for _, p := range m.Parts {
		if p.Sequence <= 0 {
			return ErrMalformedManifest
		}
		if seen[p.Date] == nil {
			seen[p.Date] = map[int]bool{}
		}
		if seen[p.Date][p.Sequence] {
			return ErrMalformedManifest
		}
		seen[p.Date][p.Sequence] = true
	}
	for date, seqs := range seen {
		for i := 1; i <= len(seqs); i++ {
			if !seqs[i] {
				_ = date
				return ErrMalformedManifest
			}
		}
	}
	for _, name := range m.Summaries {
		parts := strings.Split(name, "/")
		if len(parts) != 2 || parts[1] != "summary.json" || !safeID.MatchString(parts[0]) {
			return ErrMalformedManifest
		}
	}
	for _, id := range []string{m.SourceID, m.BatchID} {
		if a, err := netip.ParseAddr(id); err == nil && a.IsValid() {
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
