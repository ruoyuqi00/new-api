package interactioncapture

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"os"
	"path/filepath"
)

type PartManifest struct {
	SchemaVersion   int      `json:"schema_version"`
	SourceID        string   `json:"source_id"`
	Date            string   `json:"date"`
	Sequence        int      `json:"sequence"`
	File            string   `json:"file"`
	EventCount      int64    `json:"event_count"`
	Bytes           int64    `json:"bytes"`
	CompressedBytes int64    `json:"compressed_bytes"`
	EncryptedBytes  int64    `json:"encrypted_bytes"`
	Complete        bool     `json:"complete"`
	Summary         *Summary `json:"summary,omitempty"`
	EventIDs        []string `json:"event_ids,omitempty"`
}

func readPartManifest(path string) (PartManifest, error) {
	var m PartManifest
	b, e := os.ReadFile(path)
	if e != nil {
		return m, e
	}
	e = common.Unmarshal(b, &m)
	return m, e
}
func manifestPath(dir string, seq int) string {
	return filepath.Join(dir, "part-"+formatSeq(seq)+".json")
}
func formatSeq(n int) string { return fmt.Sprintf("%06d", n) }
