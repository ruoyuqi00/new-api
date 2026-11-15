package main

import (
	"context"
	"errors"
	"filippo.io/age"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/QuantumNous/new-api/pkg/interactioncapture"
	"github.com/QuantumNous/new-api/pkg/interactionpackage"
)

func main() {
	if err := run(); err != nil {
		log.Print("interaction capture stopped")
		os.Exit(1)
	}
}

func run() error {
	w, err := interactioncapture.LoadWindow()
	if err != nil {
		return err
	}
	store, recipient, err := loadStore(w)
	if err != nil {
		if time.Now().After(w.End.Add(interactioncapture.DrainGrace)) && os.Getenv("INTERACTION_CAPTURE_ROOT_DIR") == "" {
			return nil
		}
		return err
	}
	if time.Now().After(w.End.Add(interactioncapture.DrainGrace)) {
		return sealWindow(w, recipient)
	}
	server := newCollectorServer(store)
	if time.Now().Before(w.End.Add(interactioncapture.DrainGrace)) {
		tlsConfig, err := interactioncapture.LoadTLS(os.Getenv("INTERACTION_CAPTURE_CLIENT_CA_FILE"), os.Getenv("INTERACTION_CAPTURE_SERVER_CERT_FILE"), os.Getenv("INTERACTION_CAPTURE_SERVER_KEY_FILE"), true)
		if err != nil {
			return err
		}
		server.TLSConfig = tlsConfig
		serveErr := make(chan error, 1)
		go func() { serveErr <- server.ListenAndServeTLS("", "") }()
		wait := time.NewTimer(time.Until(w.End.Add(interactioncapture.DrainGrace)))
		defer wait.Stop()
		select {
		case err := <-serveErr:
			if !errors.Is(err, http.ErrServerClosed) {
				return err
			}
		case <-wait.C:
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		return errors.New("collector shutdown incomplete")
	}
	return sealWindow(w, recipient)
}

func newCollectorServer(store *interactioncapture.Store) *http.Server {
	return &http.Server{Addr: listenAddress(), Handler: store, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
}

func loadStore(w interactioncapture.Window) (*interactioncapture.Store, age.Recipient, error) {
	recipientText := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_RECIPIENT"))
	if recipientText == "" {
		return nil, nil, errors.New("capture recipient required")
	}
	recipient, err := age.ParseX25519Recipient(recipientText)
	if err != nil {
		return nil, nil, errors.New("invalid capture recipient")
	}
	packaging, err := loadSealConfig(w, recipient)
	if err != nil {
		return nil, nil, err
	}
	cfg := interactioncapture.StoreConfig{RootDir: packaging.RootDir, SourceID: packaging.SourceID, Recipient: recipient, Timezone: packaging.Timezone, Window: w, PackageDir: packaging.OutputDir}
	for _, limit := range []struct {
		name        string
		destination *int64
	}{{"INTERACTION_CAPTURE_MAX_DISK_BYTES", &cfg.MaxDiskBytes}, {"INTERACTION_CAPTURE_MIN_FREE_BYTES", &cfg.MinFreeBytes}} {
		value := strings.TrimSpace(os.Getenv(limit.name))
		if value == "" {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, nil, errors.New("invalid capture disk limit")
		}
		*limit.destination = parsed
	}
	store, err := interactioncapture.NewStore(cfg)
	if err != nil {
		return nil, nil, err
	}
	return store, recipient, nil
}

func sealWindow(w interactioncapture.Window, recipient age.Recipient) error {
	cfg, err := loadSealConfig(w, recipient)
	if err != nil {
		return err
	}
	_, err = interactionpackage.SealBatches(cfg)
	if err != nil && strings.Contains(err.Error(), "no completed parts") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("capture sealing failed: %w", err)
	}
	return nil
}

func loadSealConfig(w interactioncapture.Window, recipient age.Recipient) (interactionpackage.SealConfig, error) {
	output := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_DIR"))
	sourceID := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_SOURCE_ID"))
	batchID := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_BATCH_ID"))
	root := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_ROOT_DIR"))
	if output == "" || sourceID == "" || batchID == "" || root == "" {
		return interactionpackage.SealConfig{}, errors.New("capture package output and batch ID required")
	}
	maxArchive := int64(1 << 30)
	maxCiphertext := int64(512 << 20)
	for _, limit := range []struct {
		name        string
		destination *int64
	}{{"INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES", &maxArchive}, {"INTERACTION_PACKAGE_MAX_CIPHERTEXT_BYTES", &maxCiphertext}} {
		value := strings.TrimSpace(os.Getenv(limit.name))
		if value == "" {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed <= 0 {
			return interactionpackage.SealConfig{}, errors.New("invalid package archive limit")
		}
		*limit.destination = parsed
	}
	loc, err := captureTimezone()
	if err != nil {
		return interactionpackage.SealConfig{}, err
	}
	return interactionpackage.SealConfig{RootDir: root, OutputDir: output, SourceID: sourceID, BatchID: batchID, WindowStart: w.Start, WindowEnd: w.End, Timezone: loc, Recipient: recipient, MaxArchiveBytes: maxArchive, MaxCiphertextBytes: maxCiphertext}, nil
}

func captureTimezone() (*time.Location, error) {
	name := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_TIMEZONE"))
	if name == "" {
		name = "Asia/Shanghai"
	}
	if name != "UTC" && name != "Asia/Shanghai" {
		return nil, errors.New("unsupported capture timezone")
	}
	return time.LoadLocation(name)
}

func listenAddress() string {
	if address := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_LISTEN")); address != "" {
		return address
	}
	return ":9443"
}
