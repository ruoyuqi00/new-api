package interactioncapture

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"filippo.io/age"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type StoreConfig struct {
	RootDir      string
	SourceID     string
	Recipient    age.Recipient
	Timezone     *time.Location
	Window       Window
	MaxPartBytes int64
	MaxDiskBytes int64  // Includes existing files, atomic replacements, and a future sealed copy; default 20 GiB.
	MinFreeBytes int64  // Free space kept after capture and sealed-copy reservations; default 2 GiB.
	PackageDir   string // Package output/staging directory, including when outside RootDir.
}

var ErrCapacity = errors.New("interaction capture capacity exceeded")

func LoadTLS(caFile, certFile, keyFile string, server bool) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, errors.New("capture certificate unavailable")
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, errors.New("capture CA unavailable")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid capture CA")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}
	if server {
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else {
		cfg.RootCAs = pool
	}
	return cfg, nil
}

func LoadGatewayClient() (*Client, error) {
	if os.Getenv("INTERACTION_CAPTURE_ENABLED") != "true" {
		return nil, nil
	}
	if os.Getenv("DEBUG") == "true" {
		return nil, errors.New("capture requires DEBUG=false")
	}
	window, err := LoadWindow()
	if err != nil {
		return nil, err
	}
	if !time.Now().Before(window.End) {
		return nil, nil
	}
	tlsConfig, err := LoadTLS(os.Getenv("INTERACTION_CAPTURE_SERVER_CA_FILE"), os.Getenv("INTERACTION_CAPTURE_CLIENT_CERT_FILE"), os.Getenv("INTERACTION_CAPTURE_CLIENT_KEY_FILE"), false)
	if err != nil {
		return nil, err
	}
	queue := int64(64 << 20)
	if raw := os.Getenv("INTERACTION_CAPTURE_QUEUE_BYTES"); raw != "" {
		queue, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || queue < 1<<20 || queue > 256<<20 {
			return nil, errors.New("invalid capture queue limit")
		}
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig, Proxy: nil, DisableCompression: true, MaxIdleConnsPerHost: 2}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	statsPath := os.Getenv("INTERACTION_CAPTURE_STATS_FILE")
	if statsPath == "" {
		return nil, errors.New("capture stats path required")
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New("capture randomness unavailable")
	}
	statsPath = strings.TrimSuffix(statsPath, ".json") + "." + hex.EncodeToString(nonce) + ".json"
	capture, err := NewClient(ClientConfig{Endpoint: strings.TrimRight(os.Getenv("INTERACTION_CAPTURE_URL"), "/"), HTTPClient: client, Window: window, QueueBytes: queue, MaxEventBytes: 8 << 20, StatsPath: statsPath})
	if err != nil {
		return nil, err
	}
	time.AfterFunc(time.Until(window.End.Add(DrainGrace)), func() { _ = capture.Close() })
	return capture, nil
}
