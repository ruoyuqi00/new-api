package main

import (
	"context"
	"errors"
	"filippo.io/age"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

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
	server := &http.Server{Addr: listenAddress(), Handler: store, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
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
	_ = server.Shutdown(ctx)
	return sealWindow(w, recipient)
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
	root := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_ROOT_DIR"))
	sourceID := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_SOURCE_ID"))
	if root == "" || sourceID == "" {
		return nil, nil, errors.New("capture root and source ID required")
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, nil, err
	}
	store, err := interactioncapture.NewStore(interactioncapture.StoreConfig{RootDir: root, SourceID: sourceID, Recipient: recipient, Timezone: loc, Window: w})
	if err != nil {
		return nil, nil, err
	}
	return store, recipient, nil
}

func sealWindow(w interactioncapture.Window, recipient age.Recipient) error {
	output := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_DIR"))
	sourceID := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_SOURCE_ID"))
	batchID := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_BATCH_ID"))
	root := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_ROOT_DIR"))
	if output == "" || sourceID == "" || batchID == "" || root == "" {
		return errors.New("capture package output and batch ID required")
	}
	maxArchive := int64(1 << 30)
	if value := strings.TrimSpace(os.Getenv("INTERACTION_PACKAGE_MAX_ARCHIVE_BYTES")); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed <= 0 {
			return errors.New("invalid package archive limit")
		}
		maxArchive = parsed
	}
	_, err := interactionpackage.Seal(interactionpackage.SealConfig{RootDir: root, OutputDir: output, SourceID: sourceID, BatchID: batchID, WindowStart: w.Start, WindowEnd: w.End, Recipient: recipient, MaxArchiveBytes: maxArchive})
	if err != nil && strings.Contains(err.Error(), "no completed parts") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("capture sealing failed: %w", err)
	}
	return nil
}

func listenAddress() string {
	if address := strings.TrimSpace(os.Getenv("INTERACTION_CAPTURE_LISTEN")); address != "" {
		return address
	}
	return ":9443"
}
