package interactionpackage

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestManifestRejectsMalformed(t *testing.T) {
	var m PackageManifest
	if err := ParseManifest([]byte("{}"), &m); err == nil {
		t.Fatal("expected error")
	}
}

func TestManifestAcceptsContiguousSubsetButRejectsInternalSequenceGap(t *testing.T) {
	start := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	m := PackageManifest{SchemaVersion: 1, SourceID: "src", BatchID: "batch", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), ArchiveName: "batch.tar.zst.age", ArchiveSize: 100, ArchiveSHA256: strings.Repeat("a", 64), Summaries: []string{"2026-11-15/summary.json"}, Parts: []Part{
		{Name: "2026-11-15/part-000002.jsonl.zst.age", Date: "2026-11-15", Sequence: 2, Size: 1, SHA256: strings.Repeat("b", 64)},
		{Name: "2026-11-15/part-000003.jsonl.zst.age", Date: "2026-11-15", Sequence: 3, Size: 1, SHA256: strings.Repeat("c", 64)},
	}}
	data, err := common.Marshal(m)
	require.NoError(t, err)
	var parsed PackageManifest
	require.NoError(t, ParseManifest(data, &parsed))
	m.Parts[1].Name, m.Parts[1].Sequence = "2026-11-15/part-000004.jsonl.zst.age", 4
	data, err = common.Marshal(m)
	require.NoError(t, err)
	require.ErrorIs(t, ParseManifest(data, &parsed), ErrMalformedManifest)
}

func TestManifestRejectsNonHexAndTraversal(t *testing.T) {
	m := PackageManifest{SchemaVersion: 1, SourceID: "src", BatchID: "batch", WindowStart: time.Now().UTC(), WindowEnd: time.Now().UTC().Add(time.Hour), ArchiveName: "batch.tar.zst.age", ArchiveSize: 1, ArchiveSHA256: "zz"}
	m.Parts = []Part{{Name: "../part.age", Date: "2026-11-15", Sequence: 1, Size: 1, SHA256: "zz"}}
	b, _ := common.Marshal(m)
	if ParseManifest(b, &m) == nil {
		t.Fatal("expected malformed manifest")
	}
}
