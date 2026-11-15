package interactionintegration

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
	"github.com/QuantumNous/new-api/pkg/interactionrelay"
	"github.com/QuantumNous/new-api/pkg/interactiontransfer"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

type fakeObjectStore struct {
	keys   []string
	bodies map[string][]byte
	fail   bool
	server *httptest.Server
}

func (s *fakeObjectStore) Put(_ context.Context, key string, body io.Reader, size int64, checksum string) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return io.ErrShortBuffer
	}
	h := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(h[:]), checksum) {
		return os.ErrInvalid
	}
	if s.fail {
		return os.ErrPermission
	}
	if s.server != nil {
		req, err := http.NewRequest(http.MethodPut, s.server.URL+"/"+key, bytes.NewReader(b))
		if err != nil {
			return err
		}
		resp, err := s.server.Client().Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return os.ErrPermission
		}
	}
	if s.bodies == nil {
		s.bodies = map[string][]byte{}
	}
	s.keys = append(s.keys, key)
	s.bodies[key] = append([]byte(nil), b...)
	return nil
}

func testManifest(source, batch string, body []byte) interactionpackage.PackageManifest {
	h := sha256.Sum256(body)
	return interactionpackage.PackageManifest{
		SchemaVersion: 1, SourceID: source, BatchID: batch,
		WindowStart: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
		WindowEnd:   time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC),
		ArchiveName: batch + ".tar.zst.age", ArchiveSize: int64(len(body)), ArchiveSHA256: hex.EncodeToString(h[:]),
		Parts:     []interactionpackage.Part{{Name: "2026-11-15/part-000001.jsonl.zst.age", Date: "2026-11-15", Sequence: 1, Size: int64(len(body)), SHA256: hex.EncodeToString(h[:])}},
		Summaries: []string{"2026-11-15/summary.json"},
	}
}

func requestWithCert(method, path string, body []byte, cert *x509.Certificate) *http.Request {
	r := httptest.NewRequest(method, "https://relay.test"+path, bytes.NewReader(body))
	r.TLS = (&tlsState{cert: cert}).state()
	return r
}

// tlsState keeps the HTTP integration test in-process while exercising the same
// certificate fingerprint lookup used by the HTTPS server.
type tlsState struct{ cert *x509.Certificate }

func (s *tlsState) state() *tls.ConnectionState {
	return &tls.ConnectionState{PeerCertificates: []*x509.Certificate{s.cert}}
}

func TestPackageRelayEndToEndIsolationAndCleanup(t *testing.T) {
	bodyA := []byte("opaque-body-source-a")
	bodyB := []byte("opaque-body-source-b")
	certA := &x509.Certificate{Raw: []byte("synthetic-cert-a")}
	certB := &x509.Certificate{Raw: []byte("synthetic-cert-b")}
	root := t.TempDir()
	config := interactionrelay.Config{RootDir: root, MaxBytes: 1 << 20, Sources: []interactionrelay.SourceConfig{
		{ID: "source-a", Fingerprint: interactionrelay.CertificateFingerprint(certA), MaxBytes: 1 << 20, MaxConcurrent: 2},
		{ID: "source-b", Fingerprint: interactionrelay.CertificateFingerprint(certB), MaxBytes: 1 << 20, MaxConcurrent: 2},
	}}
	srv, err := interactionrelay.NewServer(config)
	require.NoError(t, err)
	handler := srv.Handler()
	post := func(cert *x509.Certificate, m interactionpackage.PackageManifest) *httptest.ResponseRecorder {
		data, e := common.Marshal(m)
		require.NoError(t, e)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, requestWithCert(http.MethodPost, "/v1/packages", data, cert))
		return rec
	}
	put := func(cert *x509.Certificate, batch string, body []byte, hash string) *httptest.ResponseRecorder {
		req := requestWithCert(http.MethodPut, "/v1/packages/"+batch+"/content", body, cert)
		req.Header.Set("X-Content-SHA256", hash)
		req.ContentLength = int64(len(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	mA := testManifest("source-a", "batch-a", bodyA)
	mB := testManifest("source-b", "batch-b", bodyB)
	require.Equal(t, http.StatusOK, post(certA, mA).Code)
	require.Equal(t, http.StatusOK, post(certB, mB).Code)
	// A certificate cannot submit another source's package.
	require.Equal(t, http.StatusConflict, post(certB, mA).Code)
	hA := mA.ArchiveSHA256
	hB := mB.ArchiveSHA256
	require.Equal(t, http.StatusOK, put(certA, mA.BatchID, bodyA, hA).Code)
	require.Equal(t, http.StatusOK, put(certB, mB.BatchID, bodyB, hB).Code)
	archiveA := filepath.Join(root, "state", "source-a", "batch-a", "ready", "batch-a.tar.zst.age")
	manifestA := filepath.Join(root, "state", "source-a", "batch-a", "ready", "batch-a.manifest.json")
	unrelatedA := filepath.Join(root, "state", "source-a", "batch-a", "incoming", "keep.marker")
	require.NoError(t, os.WriteFile(unrelatedA, []byte("retain"), 0600))
	gotA, err := os.ReadFile(archiveA)
	require.NoError(t, err)
	require.Equal(t, bodyA, gotA, "relay must preserve exact encrypted body bytes")

	// Duplicate manifest/content is idempotent; a conflicting body is rejected.
	require.Equal(t, http.StatusOK, post(certA, mA).Code)
	other := testManifest("source-a", "batch-a", []byte("different"))
	require.Equal(t, http.StatusConflict, post(certA, other).Code)

	store := srv.Receiver().Store()
	var s3Methods []string
	fakeS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		s3Methods = append(s3Methods, req.Method)
		_, _ = io.Copy(io.Discard, req.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer fakeS3.Close()
	remote := &fakeObjectStore{server: fakeS3}
	uploader := interactionrelay.NewUploader(store, remote)
	uploader.Now = func() time.Time { return time.Date(2026, 11, 15, 0, 2, 0, 0, time.FixedZone("UTC+8", 8*60*60)) }
	report := uploader.Upload(context.Background(), interactionrelay.Selection{Count: 1, SourceID: "source-a"})
	require.Equal(t, 1, report.Selected)
	require.Equal(t, 1, report.Uploaded)
	require.Len(t, remote.keys, 2)
	require.Contains(t, remote.keys[0], "ins/2026-11-15/source-a_batch-a_")
	require.Equal(t, "confirmed", store.Status("source-a", "batch-a").Status)
	require.Equal(t, []string{http.MethodPut, http.MethodPut}, s3Methods)
	_, err = os.Stat(archiveA)
	require.ErrorIs(t, err, os.ErrNotExist, "successful upload leaves a state tombstone and cleans payload")
	_, err = os.Stat(manifestA)
	require.ErrorIs(t, err, os.ErrNotExist, "successful upload removes the exact manifest")
	_, err = os.Stat(unrelatedA)
	require.NoError(t, err, "successful upload preserves unrelated files")
	require.Equal(t, "ready", store.Status("source-b", "batch-b").Status)

	// A failed upload retains the ready archive and does not issue reads/deletes.
	failedRemote := &fakeObjectStore{fail: true}
	failed := interactionrelay.NewUploader(store, failedRemote)
	report = failed.Upload(context.Background(), interactionrelay.Selection{BatchID: "batch-b", SourceID: "source-b"})
	require.Equal(t, 1, report.Failed)
	require.Equal(t, "ready", store.Status("source-b", "batch-b").Status)
	require.Empty(t, failedRemote.keys)
	_, err = os.Stat(filepath.Join(root, "state", "source-b", "batch-b", "ready", "batch-b.tar.zst.age"))
	require.NoError(t, err, "failed upload retains archive")
	_, err = os.Stat(filepath.Join(root, "state", "source-b", "batch-b", "ready", "batch-b.manifest.json"))
	require.NoError(t, err, "failed upload retains manifest")

	manifestBytes, err := common.Marshal(mA)
	require.NoError(t, err)
	for _, forbidden := range []string{"request_text", "response_text", "authorization", "cookie", "client_ip", "source_to_machine"} {
		require.NotContains(t, strings.ToLower(string(manifestBytes)), forbidden)
	}
}

func TestBusinessSurfaceExcludesRelayProviderSettings(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	for _, path := range []string{
		filepath.Join(root, ".env.example"),
		filepath.Join(root, "docs", "operations", "INTERACTION_PACKAGE_SENDER.md"),
	} {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		text := strings.ToLower(string(data))
		for _, forbidden := range []string{
			"interaction_package_relay_" + "b2_",
			"<object-" + "endpoint>",
			"<object-" + "region>",
			"<object-" + "bucket>",
			"<object-" + "prefix>",
			"access_" + "key_id",
			"secret_" + "access_key",
		} {
			require.NotContains(t, text, forbidden, "%s must not contain relay-only setting %q", path, forbidden)
		}
	}
}

func TestSensitiveRelayErrorsDoNotEmbedPayloadOrAddress(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	checks := map[string][]string{
		filepath.Join(root, "controller", "task_video.go"): {
			"Task %s failed" + ": %s",
		},
		filepath.Join(root, "controller", "midjourney.go"): {
			"unknown mj_" + "id=%s",
			"构建" + "失败，",
		},
		filepath.Join(root, "relay", "channel", "gemini", "relay-gemini.go"): {
			"string(" + "body)",
			"source.Get" + "Identifier()",
			"url: '" + "%s'",
		},
		filepath.Join(root, "relay", "channel", "api_request.go"): {
			`"do request failed: "` + `+err.Error()`,
			`"SSE ping error: "` + `+err.Error()`,
		},
	}
	for path, forbidden := range checks {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, marker := range forbidden {
			require.NotContains(t, string(data), marker, "%s contains sensitive error marker %q", path, marker)
		}
	}
}

func TestSenderUnitUsesProvisionedSharedCaptureState(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	unit, err := os.ReadFile(filepath.Join(root, "scripts", "interaction-package-sender.service"))
	require.NoError(t, err)
	text := string(unit)
	require.Contains(t, text, "User=interaction-capture")
	require.Contains(t, text, "WorkingDirectory=/var/lib/new-api/interaction-capture")
	require.Contains(t, text, "StateDirectory=interaction-capture")
	require.Contains(t, text, "EnvironmentFile=/etc/new-api/interaction-package-sender.env")
}

func TestSenderReconcileCleansOnlyConfirmedPackage(t *testing.T) {
	dir := t.TempDir()
	body := []byte("sealed package bytes")
	m := testManifest("source-a", "sender-batch", body)
	archive := filepath.Join(dir, m.ArchiveName)
	manifestPath := filepath.Join(dir, m.BatchID+".manifest.json")
	require.NoError(t, os.WriteFile(archive, body, 0600))
	mb, err := common.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, mb, 0600))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size := strconv.FormatInt(m.ArchiveSize, 10)
		switch r.Method {
		case http.MethodPost:
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
		case http.MethodPut:
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write([]byte(`{"status":"ready","source_id":"source-a","batch_id":"sender-batch","archive_sha256":"` + m.ArchiveSHA256 + `","archive_size":` + size + `}`))
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"status":"confirmed","source_id":"source-a","batch_id":"sender-batch","archive_sha256":"` + m.ArchiveSHA256 + `","archive_size":` + size + `}`))
		}
	}))
	defer server.Close()
	sender, err := interactiontransfer.NewSender(interactiontransfer.SenderConfig{RelayURL: server.URL, SourceID: "source-a", PackageDir: dir, HTTPClient: server.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, sender.Submit(context.Background(), archive))
	require.FileExists(t, archive)
	transferLog, err := os.ReadFile(filepath.Join(dir, m.BatchID+".transfer.log"))
	require.NoError(t, err)
	for _, forbidden := range []string{"request_text", "response_text", "authorization", "cookie", "client_ip", "source_to_machine"} {
		require.NotContains(t, strings.ToLower(string(transferLog)), forbidden)
	}
	require.NoError(t, sender.Reconcile(context.Background()))
	require.NoFileExists(t, archive)
	require.NoFileExists(t, manifestPath)
	logData, err := os.ReadFile(filepath.Join(dir, m.BatchID+".transfer.log"))
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Empty(t, logData)
}

func TestCollectorSealsAndSendsExactEvent(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	root := t.TempDir()
	packages := t.TempDir()
	windowStart := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	windowEnd := windowStart.Add(2 * time.Hour)
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: "source-a", Recipient: identity.Recipient(), Timezone: time.UTC})
	require.NoError(t, err)
	event := interactioncapture.Event{EventID: "event-1", Timestamp: windowStart.Add(30 * time.Minute), Model: "model-a", Endpoint: "/v1/chat/completions", RequestText: "exact request text with a name", ResponseText: "exact response text with a secret", Status: "success", InputBytes: 31, OutputBytes: 33}
	payload, err := common.Marshal([]interactioncapture.Event{event})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "https://collector.test/v1/events", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	store.ServeHTTP(rec, req)
	require.Equal(t, http.StatusAccepted, rec.Code)
	require.Equal(t, int64(1), store.Snapshot().TotalRequests)
	retry := httptest.NewRecorder()
	store.ServeHTTP(retry, httptest.NewRequest(http.MethodPost, "https://collector.test/v1/events", bytes.NewReader(payload)))
	require.Equal(t, http.StatusAccepted, retry.Code)
	require.Equal(t, int64(1), store.Snapshot().TotalRequests, "lost response retry must be idempotent")
	invalidEvent := event
	invalidEvent.Model = ""
	partialPayload, err := common.Marshal([]interactioncapture.Event{event, invalidEvent})
	require.NoError(t, err)
	partial := httptest.NewRecorder()
	store.ServeHTTP(partial, httptest.NewRequest(http.MethodPost, "https://collector.test/v1/events", bytes.NewReader(partialPayload)))
	require.Equal(t, http.StatusBadRequest, partial.Code)
	require.Equal(t, int64(1), store.Snapshot().TotalRequests, "invalid batch must not partially append")
	health := httptest.NewRecorder()
	store.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "https://collector.test/healthz", nil))
	require.Equal(t, http.StatusOK, health.Code)

	manifest, err := interactionpackage.Seal(interactionpackage.SealConfig{RootDir: root, OutputDir: packages, SourceID: "source-a", BatchID: "batch-sealed", WindowStart: windowStart, WindowEnd: windowEnd, Recipient: identity.Recipient()})
	require.NoError(t, err)
	require.Equal(t, "source-a", manifest.SourceID)
	require.Equal(t, "batch-sealed", manifest.BatchID)
	archivePath := filepath.Join(packages, manifest.ArchiveName)
	archiveBytes, err := os.ReadFile(archivePath)
	require.NoError(t, err)
	hash := sha256.Sum256(archiveBytes)
	require.Equal(t, hex.EncodeToString(hash[:]), manifest.ArchiveSHA256)
	require.Equal(t, int64(len(archiveBytes)), manifest.ArchiveSize)
	manifestBytes, err := common.Marshal(manifest)
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(string(manifestBytes)), "request_text")
	require.NotContains(t, strings.ToLower(string(manifestBytes)), "response_text")
	assertSealedEvent(t, archiveBytes, identity, event)

	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
		case http.MethodPut:
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write([]byte(`{"status":"ready","source_id":"source-a","batch_id":"batch-sealed","archive_sha256":"` + manifest.ArchiveSHA256 + `","archive_size":` + strconv.FormatInt(manifest.ArchiveSize, 10) + `}`))
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"status":"confirmed","source_id":"source-a","batch_id":"batch-sealed","archive_sha256":"` + manifest.ArchiveSHA256 + `","archive_size":` + strconv.FormatInt(manifest.ArchiveSize, 10) + `}`))
		}
	}))
	defer relay.Close()
	sender, err := interactiontransfer.NewSender(interactiontransfer.SenderConfig{RelayURL: relay.URL, SourceID: "source-a", PackageDir: packages, HTTPClient: relay.Client(), TestOnlyHTTPClient: true})
	require.NoError(t, err)
	require.NoError(t, sender.Submit(context.Background(), archivePath))
	require.NoError(t, sender.Reconcile(context.Background()))
	_, err = os.Stat(archivePath)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(packages, "batch-sealed.manifest.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func assertSealedEvent(t *testing.T, archiveBytes []byte, identity *age.X25519Identity, want interactioncapture.Event) {
	t.Helper()
	decrypted, err := age.Decrypt(bytes.NewReader(archiveBytes), identity)
	require.NoError(t, err)
	decoder, err := zstd.NewReader(decrypted)
	require.NoError(t, err)
	defer decoder.Close()
	tr := tar.NewReader(decoder)
	found := false
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		partBytes, err := io.ReadAll(tr)
		require.NoError(t, err)
		if !strings.HasSuffix(header.Name, ".jsonl.zst.age") {
			continue
		}
		partReader, err := age.Decrypt(bytes.NewReader(partBytes), identity)
		require.NoError(t, err)
		partDecoder, err := zstd.NewReader(partReader)
		require.NoError(t, err)
		jsonl, err := io.ReadAll(partDecoder)
		partDecoder.Close()
		require.NoError(t, err)
		var got interactioncapture.Event
		require.NoError(t, common.Unmarshal(bytes.TrimSpace(jsonl), &got))
		require.Equal(t, want.EventID, got.EventID)
		require.Equal(t, want.RequestText, got.RequestText)
		require.Equal(t, want.ResponseText, got.ResponseText)
		found = true
	}
	require.True(t, found, "sealed archive must contain the event part")
}
