package interactionrelay

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"strings"
)

var ErrUnauthenticated = errors.New("relay authentication failed")

type Authenticator struct {
	byFingerprint map[string]SourceConfig
	byID          map[string]SourceConfig
}

func NewAuthenticator(sources []SourceConfig) (*Authenticator, error) {
	a := &Authenticator{byFingerprint: map[string]SourceConfig{}, byID: map[string]SourceConfig{}}
	for _, source := range sources {
		if source.Fingerprint == "" {
			source.Fingerprint = source.CertificateFingerprint
		}
		if source.MaxBytes <= 0 {
			source.MaxBytes = source.DiskLimitBytes
		}
		if source.MaxConcurrent <= 0 {
			source.MaxConcurrent = source.ConcurrentUploads
		}
		source.Fingerprint = normalizeFingerprint(source.Fingerprint)
		if !validStoreID(source.ID) || source.Fingerprint == "" || a.byFingerprint[source.Fingerprint].ID != "" || a.byID[source.ID].ID != "" {
			return nil, errors.New("invalid source authentication mapping")
		}
		if addr, err := netip.ParseAddr(source.ID); err == nil && addr.IsValid() {
			return nil, errors.New("invalid source authentication mapping")
		}
		a.byFingerprint[source.Fingerprint], a.byID[source.ID] = source, source
	}
	return a, nil
}

func normalizeFingerprint(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
}

func CertificateFingerprint(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

func (a *Authenticator) LookupFingerprint(fingerprint string) (SourceConfig, bool) {
	source, ok := a.byFingerprint[normalizeFingerprint(fingerprint)]
	return source, ok
}

func (a *Authenticator) SourceFromRequest(r *http.Request) (SourceConfig, error) {
	if r == nil || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return SourceConfig{}, ErrUnauthenticated
	}
	if source, ok := a.LookupFingerprint(CertificateFingerprint(r.TLS.PeerCertificates[0])); ok {
		return source, nil
	}
	return SourceConfig{}, ErrUnauthenticated
}
