package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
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
	return &http.Server{Addr: ":8443", Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, WriteTimeout: 10 * time.Minute, IdleTimeout: 60 * time.Second}, nil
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
