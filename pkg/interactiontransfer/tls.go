package interactiontransfer

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
)

func LoadTLS(caFile, certFile, keyFile string) (*tls.Config, error) {
	if caFile == "" || certFile == "" || keyFile == "" {
		return nil, errors.New("sender mTLS files required")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, errors.New("sender client certificate unavailable")
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, errors.New("sender relay CA unavailable")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid sender relay CA")
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{cert}}, nil
}
