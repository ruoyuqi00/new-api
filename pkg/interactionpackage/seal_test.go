package interactionpackage

import (
	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSealRejectsMidnightEndDate(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MinFreeBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	eventTime := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	if err := store.Append(interactioncapture.Event{Timestamp: eventTime, Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "1.2.3.4", ResponseText: "2001:db8::1"}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "out")
	_, err = Seal(SealConfig{RootDir: root, OutputDir: out, SourceID: "src", BatchID: "batch", WindowStart: eventTime.Add(-time.Hour), WindowEnd: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), Recipient: identity.Recipient()})
	if err == nil {
		t.Fatal("expected midnight end to exclude date")
	}
}

func TestSealRejectsForbiddenSummaryMetadata(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "src", Recipient: identity.Recipient(), MinFreeBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	eventTime := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	if err := store.Append(interactioncapture.Event{Timestamp: eventTime, Model: "model", Endpoint: "/v1/chat/completions", Status: "success", RequestText: "body", ResponseText: "response"}); err != nil {
		t.Fatal(err)
	}
	summaryPath := filepath.Join(root, "src", "2026-11-15", "summary.json")
	var summary map[string]any
	b, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := common.Unmarshal(b, &summary); err != nil {
		t.Fatal(err)
	}
	summary["body"] = "secret"
	b, err = common.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(summaryPath, b, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = Seal(SealConfig{RootDir: root, OutputDir: filepath.Join(root, "out"), SourceID: "src", BatchID: "batch", WindowStart: eventTime.Add(-time.Hour), WindowEnd: eventTime.Add(time.Hour), Recipient: identity.Recipient()})
	if err == nil {
		t.Fatal("expected forbidden summary metadata rejection")
	}
}
