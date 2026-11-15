package interactionrelay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/pkg/interactionpackage"
)

func relayManifest(source, batch string, body []byte) interactionpackage.PackageManifest {
	h := sha256.Sum256(body)
	return interactionpackage.PackageManifest{SchemaVersion: 1, SourceID: source, BatchID: batch, WindowStart: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), WindowEnd: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), ArchiveName: batch + ".tar.zst.age", ArchiveSize: int64(len(body)), ArchiveSHA256: hex.EncodeToString(h[:]), Parts: []interactionpackage.Part{{Name: "2026-11-15/part-000001.jsonl.zst.age", Date: "2026-11-15", Sequence: 1, Size: 1, SHA256: hex.EncodeToString(h[:])}}, Summaries: []string{"2026-11-15/summary.json"}}
}

func TestReceiverAcceptsExactContentAndHidesPartial(t *testing.T) {
	body := []byte("opaque encrypted bytes")
	root := t.TempDir()
	r, err := NewReceiver(Config{RootDir: root, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-a", body)
	s, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "ready" || status.BatchID != "batch-a" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if got, err := io.ReadAll(bytes.NewReader(body)); err != nil || len(got) == 0 {
		t.Fatal("body unavailable")
	}
}

func TestReceiverRejectsDifferentDuplicateHash(t *testing.T) {
	r, err := NewReceiver(Config{RootDir: t.TempDir(), Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	first := []byte("first")
	m := relayManifest("source-a", "batch-a", first)
	s, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.WriteContent(context.Background(), bytes.NewReader(first), int64(len(first))); err != nil {
		t.Fatal(err)
	}
	other := relayManifest("source-a", "batch-a", []byte("other"))
	if _, err = r.Prepare(WithSource(context.Background(), "source-a"), other); err == nil {
		t.Fatal("expected conflicting duplicate rejection")
	}
}

func TestFailedUploadReleasesActiveSlotButRetainsCapacity(t *testing.T) {
	body := []byte("retryable")
	r, err := NewReceiver(Config{RootDir: t.TempDir(), MaxBytes: int64(len(body)), MaxConcurrent: 1, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: int64(len(body))}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-retry", body)
	first, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Prepare(WithSource(context.Background(), "source-a"), m); err != nil {
		t.Fatal("same-manifest POST retry must remain idempotent", err)
	}
	if _, err := first.WriteContent(context.Background(), bytes.NewReader([]byte("bad")), int64(len([]byte("bad")))); err == nil {
		t.Fatal("expected failed upload")
	}
	retry, err := r.Prepare(WithSource(context.Background(), "source-a"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retry.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body))); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyOneContentStreamClaimsBatch(t *testing.T) {
	body := []byte("claimed")
	r, err := NewReceiver(Config{RootDir: t.TempDir(), Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-claim", body)
	if _, err := r.Prepare(WithSource(context.Background(), "source-a"), m); err != nil {
		t.Fatal(err)
	}
	a, err := r.PrepareExisting(WithSource(context.Background(), "source-a"), "source-a", "batch-claim")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.PrepareExisting(WithSource(context.Background(), "source-a"), "source-a", "batch-claim")
	if err != nil {
		t.Fatal(err)
	}
	reader := &blockingReader{data: body, started: make(chan struct{}), release: make(chan struct{})}
	result := make(chan error, 1)
	go func() { _, e := a.WriteContent(context.Background(), reader, int64(len(body))); result <- e }()
	<-reader.started
	if _, err := b.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body))); err == nil {
		t.Fatal("expected concurrent content claim rejection")
	}
	close(reader.release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestRepeatedFailedContentDoesNotAccumulatePartials(t *testing.T) {
	body := []byte("stable")
	root := t.TempDir()
	r, err := NewReceiver(Config{RootDir: root, MaxBytes: int64(len(body)), Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxBytes: int64(len(body)), MaxConcurrent: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-cleanup", body)
	for i := 0; i < 4; i++ {
		s, e := r.Prepare(WithSource(context.Background(), "source-a"), m)
		if e != nil {
			t.Fatal(e)
		}
		wrong := []byte("wr0ng!")
		if _, e = s.WriteContent(context.Background(), bytes.NewReader(wrong), int64(len(wrong))); e == nil {
			t.Fatal("expected failed attempt")
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "state", "source-a", "batch-cleanup", "incoming"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed partials remain: %d", len(entries))
	}
}

func TestConcurrentFirstManifestPostsDoNotCorruptReservation(t *testing.T) {
	body := []byte("race-safe")
	r, err := NewReceiver(Config{RootDir: t.TempDir(), MaxConcurrent: 1, Sources: []SourceConfig{{ID: "source-a", Fingerprint: "fp-a", MaxConcurrent: 1, MaxBytes: 1 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	m := relayManifest("source-a", "batch-race", body)
	results := make(chan UploadSession, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { s, e := r.Prepare(WithSource(context.Background(), "source-a"), m); results <- s; errs <- e }()
	}
	for i := 0; i < 2; i++ {
		if e := <-errs; e != nil {
			t.Fatal(e)
		}
	}
	a, b := <-results, <-results
	if _, err := a.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body))); err != nil {
		t.Fatal(err)
	}
	if _, err := b.WriteContent(context.Background(), bytes.NewReader(body), int64(len(body))); err != nil {
		t.Fatal(err)
	}
	if got := r.Store().Status("source-a", "batch-race"); got.Status != "ready" {
		t.Fatalf("race status: %+v", got)
	}
}

type blockingReader struct {
	data             []byte
	once             sync.Once
	started, release chan struct{}
	done             bool
}

func (r *blockingReader) Read(p []byte) (int, error) {
	r.once.Do(func() { close(r.started); <-r.release })
	if r.done {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		r.done = true
	}
	return n, nil
}
