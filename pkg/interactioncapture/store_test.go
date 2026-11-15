package interactioncapture

import (
	"filippo.io/age"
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
