package interactiontransfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
)

type SenderConfig struct {
	RelayURL   string
	SourceID   string
	PackageDir string
	CAFile     string
	CertFile   string
	KeyFile    string
	HTTPClient *http.Client
	MaxBytes   int64
	// TestOnlyHTTPClient permits httptest TLS transports; production config must
	// load the mTLS client internally from CA/certificate/key files.
	TestOnlyHTTPClient bool
}

type validatedPackage struct {
	path         string
	manifestPath string
	manifest     interactionpackage.PackageManifest
	file         *os.File
	size         int64
}

type streamVerifier struct {
	r io.Reader
	h hash.Hash
	n int64
}

func (v *streamVerifier) Read(p []byte) (int, error) {
	n, err := v.r.Read(p)
	if n > 0 {
		_, _ = v.h.Write(p[:n])
		v.n += int64(n)
	}
	return n, err
}

type Sender struct {
	cfg    SenderConfig
	client *http.Client
}

// LoadConfigFromEnv reads only business-side relay settings. Unknown transfer
// provider settings are intentionally ignored and cannot be copied here.
func LoadConfigFromEnv() (SenderConfig, error) {
	cfg := SenderConfig{RelayURL: os.Getenv("INTERACTION_PACKAGE_RELAY_URL"), SourceID: os.Getenv("INTERACTION_PACKAGE_SOURCE_ID"), PackageDir: os.Getenv("INTERACTION_PACKAGE_DIR"), CAFile: os.Getenv("INTERACTION_PACKAGE_CA_FILE"), CertFile: os.Getenv("INTERACTION_PACKAGE_CLIENT_CERT_FILE"), KeyFile: os.Getenv("INTERACTION_PACKAGE_CLIENT_KEY_FILE")}
	if cfg.RelayURL == "" || cfg.SourceID == "" || cfg.PackageDir == "" || cfg.CAFile == "" || cfg.CertFile == "" || cfg.KeyFile == "" {
		return SenderConfig{}, errors.New("sender configuration incomplete")
	}
	return cfg, nil
}

type receipt struct {
	BatchID string `json:"batch_id"`
	Status  string `json:"status"`
	SHA256  string `json:"archive_sha256"`
	Size    int64  `json:"archive_size"`
	At      string `json:"received_at"`
}

func NewSender(cfg SenderConfig) (*Sender, error) {
	if strings.TrimSpace(cfg.RelayURL) == "" || strings.TrimSpace(cfg.SourceID) == "" || strings.TrimSpace(cfg.PackageDir) == "" {
		return nil, errors.New("sender relay URL and package directory required")
	}
	u, err := url.Parse(cfg.RelayURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid sender relay URL")
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = 1 << 30
	}
	if cfg.HTTPClient == nil {
		if cfg.CAFile == "" || cfg.CertFile == "" || cfg.KeyFile == "" {
			return nil, errors.New("sender mTLS files required")
		}
		tlsConfig, err := LoadTLS(cfg.CAFile, cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return nil, err
		}
		cfg.HTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConfig, Proxy: nil, DisableCompression: true, MaxIdleConnsPerHost: 2}, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	} else if !cfg.TestOnlyHTTPClient {
		return nil, errors.New("custom sender HTTP client requires test-only configuration")
	} else if cfg.HTTPClient.CheckRedirect == nil {
		client := *cfg.HTTPClient
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		cfg.HTTPClient = &client
	}
	return &Sender{cfg: cfg, client: cfg.HTTPClient}, nil
}

func (s *Sender) Submit(ctx context.Context, packagePath string) error {
	p, err := s.openPackage(packagePath)
	if err != nil {
		return err
	}
	defer p.file.Close()
	m := p.manifest
	manifestBody, err := common.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.cfg.RelayURL, "/")+"/v1/packages", strings.NewReader(string(manifestBody)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	status, err := s.doStatus(req)
	if err != nil {
		return err
	}
	if err := s.validateStatus(status, m, status.confirmed()); err != nil {
		return err
	}
	if status.confirmed() || status.normalized() == "ready" || status.normalized() == "pending" {
		if err := s.validateStatus(status, m, true); err != nil {
			if status.confirmed() {
				return err
			}
			return fmt.Errorf("%w: %v", ErrRetryable, err)
		}
		return s.writeReceipt(m, status)
	}
	if status.normalized() != "accepted" {
		return fmt.Errorf("%w: relay status %s", ErrPermanent, status.normalized())
	}
	if _, err := p.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	contentURL := strings.TrimRight(s.cfg.RelayURL, "/") + "/v1/packages/" + url.PathEscape(m.BatchID) + "/content"
	verifier := &streamVerifier{r: p.file, h: sha256.New()}
	contentReq, err := http.NewRequestWithContext(ctx, http.MethodPut, contentURL, io.NopCloser(verifier))
	if err != nil {
		return err
	}
	contentReq.ContentLength = m.ArchiveSize
	contentReq.Header.Set("Content-Type", "application/octet-stream")
	contentReq.Header.Set("X-Content-SHA256", m.ArchiveSHA256)
	contentStatus, err := s.doStatus(contentReq)
	if err != nil {
		return err
	}
	if !contentStatus.accepted() {
		return fmt.Errorf("%w: relay status %s", ErrPermanent, contentStatus.normalized())
	}
	if verifier.n != m.ArchiveSize || !strings.EqualFold(hex.EncodeToString(verifier.h.Sum(nil)), m.ArchiveSHA256) {
		return errors.New("package changed while streaming")
	}
	if st, err := p.file.Stat(); err != nil || st.Size() != p.size {
		return errors.New("package changed while streaming")
	}
	if err := s.validateStatus(contentStatus, m, true); err != nil {
		if contentStatus.confirmed() {
			return err
		}
		return fmt.Errorf("%w: %v", ErrRetryable, err)
	}
	return s.writeReceipt(m, contentStatus)
}

func (s *Sender) Reconcile(ctx context.Context) error {
	entries, err := os.ReadDir(s.cfg.PackageDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tar.zst.age") {
			continue
		}
		packagePath := filepath.Join(s.cfg.PackageDir, entry.Name())
		p, err := s.openPackage(packagePath)
		if err != nil {
			continue
		}
		p.file.Close()
		m := p.manifest
		status, err := s.fetchStatus(ctx, m.BatchID)
		if err != nil {
			continue
		}
		if !status.confirmed() || s.validateStatus(status, m, true) != nil {
			continue
		}
		for _, path := range []string{packagePath, p.manifestPath, filepath.Join(s.cfg.PackageDir, m.BatchID+".receipt.json"), filepath.Join(s.cfg.PackageDir, m.BatchID+".transfer.log")} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (s *Sender) readPackage(packagePath string) (string, string, interactionpackage.PackageManifest, error) {
	p, err := s.openPackage(packagePath)
	if err != nil {
		return "", "", interactionpackage.PackageManifest{}, err
	}
	if err := p.file.Close(); err != nil {
		return "", "", interactionpackage.PackageManifest{}, err
	}
	return p.path, p.manifestPath, p.manifest, nil
}

func (s *Sender) openPackage(packagePath string) (*validatedPackage, error) {
	var m interactionpackage.PackageManifest
	root, err := filepath.Abs(s.cfg.PackageDir)
	if err != nil {
		return nil, errors.New("invalid package directory")
	}
	candidate, err := filepath.Abs(packagePath)
	if err != nil {
		return nil, errors.New("invalid package path")
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return nil, errors.New("package outside configured directory")
	}
	st, err := os.Lstat(candidate)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return nil, errors.New("invalid package file")
	}
	if st.Size() <= 0 || st.Size() > s.cfg.MaxBytes {
		return nil, errors.New("package size outside limit")
	}
	packagePath = candidate
	archiveName := filepath.Base(packagePath)
	if !strings.HasSuffix(archiveName, ".tar.zst.age") {
		return nil, errors.New("invalid package name")
	}
	manifestPath := filepath.Join(filepath.Dir(packagePath), strings.TrimSuffix(archiveName, ".tar.zst.age")+".manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil || interactionpackage.ParseManifest(manifestBytes, &m) != nil || m.ArchiveName != archiveName || m.ArchiveSize != st.Size() {
		return nil, errors.New("invalid package manifest")
	}
	if m.SourceID != s.cfg.SourceID {
		return nil, errors.New("package source mismatch")
	}
	f, err := os.Open(packagePath)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, f)
	if copyErr != nil {
		_ = f.Close()
		return nil, copyErr
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.ArchiveSHA256) {
		_ = f.Close()
		return nil, errors.New("package hash mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &validatedPackage{path: packagePath, manifestPath: manifestPath, manifest: m, file: f, size: st.Size()}, nil
}

func (s *Sender) doStatus(req *http.Request) (BatchStatus, error) {
	resp, err := s.client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return BatchStatus{}, req.Context().Err()
		}
		return BatchStatus{}, fmt.Errorf("%w: relay unavailable", ErrRetryable)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return BatchStatus{}, classifyHTTP(resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNoContent {
		return BatchStatus{Status: "accepted"}, nil
	}
	var status BatchStatus
	if err := common.DecodeJson(resp.Body, &status); err != nil {
		return BatchStatus{}, fmt.Errorf("%w: invalid relay response", ErrRetryable)
	}
	return status, nil
}

func (s *Sender) fetchStatus(ctx context.Context, batchID string) (BatchStatus, error) {
	path := strings.TrimRight(s.cfg.RelayURL, "/") + "/v1/packages/" + url.PathEscape(batchID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return BatchStatus{}, err
	}
	return s.doStatus(req)
}

func (s *Sender) validateStatus(status BatchStatus, m interactionpackage.PackageManifest, requireAll bool) error {
	if status.SourceID != "" && status.SourceID != s.cfg.SourceID {
		return errors.New("relay source mismatch")
	}
	if status.BatchID != "" && status.BatchID != m.BatchID {
		return errors.New("relay batch mismatch")
	}
	if status.SHA256 != "" && !strings.EqualFold(status.SHA256, m.ArchiveSHA256) {
		return errors.New("relay hash mismatch")
	}
	if status.Size != 0 && status.Size != m.ArchiveSize {
		return errors.New("relay size mismatch")
	}
	if requireAll && (status.SourceID == "" || status.BatchID == "" || status.SHA256 == "" || status.Size == 0) {
		return errors.New("relay response missing package binding")
	}
	return nil
}

func (s *Sender) writeReceipt(m interactionpackage.PackageManifest, status BatchStatus) error {
	if status.Status == "" {
		status.Status = status.State
	}
	b, err := common.Marshal(receipt{BatchID: m.BatchID, Status: status.Status, SHA256: m.ArchiveSHA256, Size: m.ArchiveSize, At: time.Now().UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return err
	}
	path := filepath.Join(s.cfg.PackageDir, m.BatchID+".receipt.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	logData, err := common.Marshal(struct {
		BatchID string `json:"batch_id"`
		Status  string `json:"status"`
		At      string `json:"at"`
	}{BatchID: m.BatchID, Status: status.Status, At: time.Now().UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.cfg.PackageDir, m.BatchID+".transfer.log"), logData, 0600)
}
