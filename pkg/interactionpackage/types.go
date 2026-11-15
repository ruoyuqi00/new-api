package interactionpackage

import "time"

type Part struct {
	Name     string `json:"name"`
	Date     string `json:"date"`
	Sequence int    `json:"sequence"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}
type PackageManifest struct {
	SchemaVersion int       `json:"schema_version"`
	SourceID      string    `json:"source_id"`
	BatchID       string    `json:"batch_id"`
	WindowStart   time.Time `json:"window_start"`
	WindowEnd     time.Time `json:"window_end"`
	ArchiveName   string    `json:"archive_name"`
	ArchiveSize   int64     `json:"archive_size"`
	ArchiveSHA256 string    `json:"archive_sha256"`
	Parts         []Part    `json:"parts"`
	Summaries     []string  `json:"summaries,omitempty"`
}
