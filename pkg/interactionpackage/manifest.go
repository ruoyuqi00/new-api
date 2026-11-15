package interactionpackage

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"regexp"
	"strings"
)

var ErrMalformedManifest = errors.New("malformed package manifest")
var forbiddenKeys = []string{"request_text", "response_text", "event_id", "authorization", "cookie", "client_ip", "source_to_machine", "user_id", "hostname", "path"}
var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func ParseManifest(data []byte, m *PackageManifest) error {
	if m == nil || common.Unmarshal(data, m) != nil {
		return ErrMalformedManifest
	}
	if m.SchemaVersion < 1 || !safeID.MatchString(m.SourceID) || !safeID.MatchString(m.BatchID) || m.WindowStart.IsZero() || !m.WindowEnd.After(m.WindowStart) || m.ArchiveName == "" || m.ArchiveSize <= 0 || !regexp.MustCompile(`^[A-Za-z0-9._-]+\.tar\.zst\.age$`).MatchString(m.ArchiveName) || len(m.ArchiveSHA256) != 64 || len(m.Parts) == 0 {
		return ErrMalformedManifest
	}
	low := strings.ToLower(string(data))
	for _, k := range forbiddenKeys {
		if strings.Contains(low, `"`+k+`"`) {
			return ErrMalformedManifest
		}
	}
	return nil
}
