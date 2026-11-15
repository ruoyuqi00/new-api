package interactioncapture

import (
	"filippo.io/age"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreAppendCreatesEncryptedPart(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	s, err := NewStore(StoreConfig{RootDir: t.TempDir(), SourceID: "src", Recipient: id.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Append(Event{Timestamp: time.Now().UTC(), Model: "m", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "ip 1.2.3.4", ResponseText: "ok"}); err != nil {
		t.Fatal(err)
	}
}

func TestStoreRestartRecoversSequenceAndSummary(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	root := t.TempDir()
	e1 := Event{Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "exact 1.2.3.4", ResponseText: "exact 2001:db8::1", InputBytes: 2}
	e2 := e1
	e2.Timestamp = e1.Timestamp.Add(24 * time.Hour)
	s, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: id.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(e1); err != nil {
		t.Fatal(err)
	}
	e1b := e1
	e1b.Timestamp = e1.Timestamp.Add(time.Hour)
	if err := s.Append(e1b); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: id.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(e2); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().TotalRequests; got != 3 {
		t.Fatalf("requests=%d", got)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "2026-11-15", "part-000002.jsonl.zst.age")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "2026-11-16", "part-000001.jsonl.zst.age")); err != nil {
		t.Fatal(err)
	}
}

func TestStoreRejectsUnsafeSourceID(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	for _, sourceID := range []string{"../escape", "/absolute", "10.0.0.1", ""} {
		if _, err := NewStore(StoreConfig{RootDir: t.TempDir(), SourceID: sourceID, Recipient: id.Recipient()}); err == nil {
			t.Fatalf("expected unsafe source ID %q to be rejected", sourceID)
		}
	}
}

func TestStoreAppendBatchRollsBackWhenLaterEventFails(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	root := t.TempDir()
	s, err := NewStore(StoreConfig{RootDir: root, SourceID: "src", Recipient: id.Recipient(), MaxPartBytes: 256})
	if err != nil {
		t.Fatal(err)
	}
	first := Event{EventID: "first", Timestamp: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), Model: "m", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "small"}
	second := first
	second.EventID = "second"
	second.RequestText = string(make([]byte, 2048))
	if err := s.AppendBatch([]Event{first, second}); err == nil {
		t.Fatal("expected second event capacity failure")
	}
	if got := s.Snapshot().TotalRequests; got != 0 {
		t.Fatalf("batch rollback left %d requests", got)
	}
	if parts := s.Parts(); len(parts) != 0 {
		t.Fatalf("batch rollback left %d parts", len(parts))
	}
	if err := s.Append(first); err != nil {
		t.Fatal(err)
	}
}
