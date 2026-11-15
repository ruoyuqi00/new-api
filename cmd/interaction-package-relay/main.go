package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/pkg/interactionrelay"
)

const relayConfigEnvName = "INTERACTION_PACKAGE_RELAY_CONFIG"

func loadRelayServer() (*http.Server, error) {
	path := os.Getenv(relayConfigEnvName)
	if path == "" {
		return nil, errors.New("relay configuration required")
	}
	cfg, err := interactionrelay.LoadConfig(path)
	if err != nil {
		return nil, err
	}
	srv, err := interactionrelay.NewServer(cfg)
	if err != nil {
		return nil, err
	}
	return &http.Server{Addr: ":8443", Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, WriteTimeout: 10 * time.Minute, IdleTimeout: 60 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}, nil
}

func loadTLSConfig(certFile, keyFile, clientCA string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	caBytes, err := os.ReadFile(clientCA)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caBytes) {
		return nil, errors.New("invalid client ca")
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS13}, nil
}

func main() {
	var err error
	if len(os.Args) > 1 && strings.EqualFold(os.Args[1], "upload") {
		err = runUpload(os.Args[2:])
		if err != nil {
			panic(err)
		}
		return
	}
	srv, err := loadRelayServer()
	if err != nil {
		panic(err)
	}
	cert := os.Getenv("INTERACTION_PACKAGE_RELAY_CERT_FILE")
	key := os.Getenv("INTERACTION_PACKAGE_RELAY_KEY_FILE")
	ca := os.Getenv("INTERACTION_PACKAGE_RELAY_CLIENT_CA_FILE")
	if cert == "" || key == "" || ca == "" {
		panic("relay TLS files required")
	}
	cfg, err := loadTLSConfig(cert, key, ca)
	if err != nil {
		panic(err)
	}
	srv.TLSConfig = cfg
	if err := srv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}

func runUpload(args []string) error {
	selection, err := interactionrelay.ParseUploadSelection(args)
	if err != nil {
		return err
	}
	path := os.Getenv(relayConfigEnvName)
	if path == "" {
		return fmt.Errorf("relay configuration required")
	}
	cfg, err := interactionrelay.LoadConfig(path)
	if err != nil {
		return err
	}
	store, err := interactionrelay.NewStore(cfg.RootDir)
	if err != nil {
		return err
	}
	b2cfg, err := interactionrelay.LoadB2ConfigFromEnv()
	if err != nil {
		return err
	}
	b2, err := interactionrelay.NewB2Uploader(b2cfg)
	if err != nil {
		return err
	}
	report := interactionrelay.NewUploader(store, b2).Upload(context.Background(), selection)
	if report.Failed > 0 {
		return fmt.Errorf("%d selected batch uploads failed", report.Failed)
	}
	return nil
}
