package interactionpackage

import (
	"github.com/QuantumNous/new-api/common"
	"testing"
	"time"
)

func TestManifestRejectsMalformed(t *testing.T) {
	var m PackageManifest
	if err := ParseManifest([]byte("{}"), &m); err == nil {
		t.Fatal("expected error")
	}
}

func TestManifestRejectsNonHexAndTraversal(t *testing.T) {
	m := PackageManifest{SchemaVersion: 1, SourceID: "src", BatchID: "batch", WindowStart: time.Now().UTC(), WindowEnd: time.Now().UTC().Add(time.Hour), ArchiveName: "batch.tar.zst.age", ArchiveSize: 1, ArchiveSHA256: "zz"}
	m.Parts = []Part{{Name: "../part.age", Date: "2026-11-15", Sequence: 1, Size: 1, SHA256: "zz"}}
	b, _ := common.Marshal(m)
	if ParseManifest(b, &m) == nil {
		t.Fatal("expected malformed manifest")
	}
}
