package interactionrelay

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func TestStoreReadyFiltersSourceAndBatch(t *testing.T) {
	r, err := NewReceiver(Config{RootDir: t.TempDir(), Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 2, MaxBytes: 1 << 20}, {ID: "source-b", Fingerprint: "fp-b", MaxConcurrent: 2, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-a", []byte("bytes"))
	s, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.WriteContent(context.Background(), strings.NewReader("bytes"), 5); err != nil {
		t.Fatal(err)
	}
	got := r.Store().Ready(10, "source-a", "batch-a")
	if len(got) != 1 || got[0].BatchID != "batch-a" {
		t.Fatalf("unexpected ready: %+v", got)
	}
	if len(r.Store().Ready(10, "source-b", "")) != 0 {
		t.Fatal("cross-source ready visible")
	}
}

func TestRecoveryPromotesAtomicallyPublishedArchiveAndVerifiesHash(t *testing.T) {
	root := t.TempDir()
	body := []byte("recovered")
	r, err := NewReceiver(Config{RootDir: root, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-recover", body)
	if _, err := r.Prepare(WithSource(context.Background(), "source-a"), m); err != nil {
		t.Fatal(err)
	}
	readyDir := filepath.Join(root, "state", "source-a", "batch-recover", "ready")
	incomingDir := filepath.Join(root, "state", "source-a", "batch-recover", "incoming")
	if err := os.WriteFile(filepath.Join(incomingDir, "interrupted.partial"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(readyDir, "batch-recover.tar.zst.age"), body, 0600); err != nil {
		t.Fatal(err)
	}
	r2, err := NewReceiver(Config{RootDir: root, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := r2.Store().Status("source-a", "batch-recover"); got.Status != "ready" {
		t.Fatalf("recovery status: %+v", got)
	}
	if entries, err := os.ReadDir(incomingDir); err != nil || len(entries) != 0 {
		t.Fatalf("interrupted partial retained: %v %d", err, len(entries))
	}
}

func TestRecoveryRemovesInvalidRetainedArchiveBeforeCapacityAccounting(t *testing.T) {
	root := t.TempDir()
	cfg := Config{RootDir: root, MaxBytes: 16, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: 16}, {ID: "source-b", Fingerprint: "fp-b", MaxBytes: 16}}}
	r, err := NewReceiver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"source-a", "source-b"} {
		m := relayManifest(source, "batch-"+source, []byte("valid"))
		s, err := r.Prepare(WithSource(context.Background(), source), m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.WriteContent(context.Background(), bytes.NewReader([]byte("valid")), 5); err != nil {
			t.Fatal(err)
		}
		ready := filepath.Join(root, "state", source, m.BatchID, "ready", m.BatchID+".tar.zst.age")
		if err := os.WriteFile(ready, []byte("bad"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	foreign := filepath.Join(root, "foreign-invalid.archive")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReceiver(Config{RootDir: root, MaxBytes: 5, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: 5}, {ID: "source-b", Fingerprint: "fp-b", MaxBytes: 5}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("cross-source/foreign file removed: %v", err)
	}
	for _, source := range []string{"source-a", "source-b"} {
		path := filepath.Join(root, "state", source, "batch-"+source, "ready", "batch-"+source+".tar.zst.age")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("invalid archive retained for %s: %v", source, err)
		}
	}
	r2, err := NewReceiver(Config{RootDir: root, MaxBytes: 5, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: 5}, {ID: "source-b", Fingerprint: "fp-b", MaxBytes: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r2.Prepare(WithSource(context.Background(), "source-a"), relayManifest("source-a", "new-batch", []byte("12345"))); err != nil {
		t.Fatalf("invalid retained archive consumed capacity: %v", err)
	}
}

func TestRecoveryRemovesOwnedNonRegularArchiveEntryWithoutTouchingForeignFiles(t *testing.T) {
	root := t.TempDir()
	cfg := Config{RootDir: root, MaxBytes: 8, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: 8}}}
	r, err := NewReceiver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("owned")
	m := relayManifest("source-a", "batch-entry", body)
	s, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body))); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(root, "state", "source-a", "batch-entry", "ready", "batch-entry.tar.zst.age")
	if err := os.Remove(ready); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(ready, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(root, "foreign-preserve")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReceiver(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ready); !os.IsNotExist(err) {
		t.Fatalf("owned non-regular archive retained: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("foreign file removed: %v", err)
	}
}

func TestRecoverySkipsRecordDirectoryMismatchWithoutCleanup(t *testing.T) {
	root := t.TempDir()
	cfg := Config{RootDir: root, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: 8}, {ID: "source-b", Fingerprint: "fp-b", MaxBytes: 8}}}
	r, err := NewReceiver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-mismatch", []byte("owned"))
	if _, err := r.Prepare(WithSource(context.Background(), "source-a"), m); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "state", "source-a", "batch-mismatch", "ready", "batch-mismatch.tar.zst.age")
	if err := os.WriteFile(archive, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	record, err := r.Store().readRecord("source-a", "batch-mismatch")
	if err != nil {
		t.Fatal(err)
	}
	record.SourceID = "source-b"
	recordBytes, err := common.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "state", "source-a", "batch-mismatch", "record.json"), recordBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if got := r.Store().Status("source-a", "batch-mismatch"); got.Status != "unknown" {
		t.Fatalf("mismatched record exposed by status: %+v", got)
	}
	if _, err := NewReceiver(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive); err != nil {
		t.Fatalf("mismatched record cleanup touched archive: %v", err)
	}
}
