package interactionrelay

import (
	"errors"
	"net/netip"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// SourceConfig binds one client certificate fingerprint to an opaque source ID.
type SourceConfig struct {
	ID                     string `json:"source_id"`
	Fingerprint            string `json:"certificate_sha256"`
	CertificateFingerprint string `json:"certificate_fingerprint,omitempty"`
	MaxBytes               int64  `json:"max_bytes"`
	DiskLimitBytes         int64  `json:"disk_limit_bytes,omitempty"`
	MaxConcurrent          int    `json:"max_concurrent"`
	ConcurrentUploads      int    `json:"concurrent_uploads,omitempty"`
}

type Config struct {
	RootDir             string         `json:"root_dir"`
	Sources             []SourceConfig `json:"sources"`
	MaxBytes            int64          `json:"max_bytes"`
	MaxConcurrent       int            `json:"max_concurrent"`
	MaxRequestBodyBytes int64          `json:"max_request_body_bytes"`
}

type ReceiverConfig = Config

func (c *Config) normalize() error {
	if strings.TrimSpace(c.RootDir) == "" {
		return errors.New("relay root directory required")
	}
	if c.MaxBytes <= 0 {
		c.MaxBytes = 10 << 30
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 8
	}
	if c.MaxRequestBodyBytes <= 0 {
		c.MaxRequestBodyBytes = c.MaxBytes
	}
	seenID, seenFP := map[string]bool{}, map[string]bool{}
	for i := range c.Sources {
		s := &c.Sources[i]
		s.ID = strings.TrimSpace(s.ID)
		if s.Fingerprint == "" {
			s.Fingerprint = s.CertificateFingerprint
		}
		if s.MaxBytes <= 0 {
			s.MaxBytes = s.DiskLimitBytes
		}
		if s.MaxConcurrent <= 0 {
			s.MaxConcurrent = s.ConcurrentUploads
		}
		s.Fingerprint = normalizeFingerprint(s.Fingerprint)
		if !validStoreID(s.ID) || s.Fingerprint == "" || seenID[s.ID] || seenFP[s.Fingerprint] {
			return errors.New("invalid source configuration")
		}
		if addr, err := netip.ParseAddr(s.ID); err == nil && addr.IsValid() {
			return errors.New("invalid source configuration")
		}
		if s.MaxBytes <= 0 || s.MaxBytes > c.MaxBytes {
			s.MaxBytes = c.MaxBytes
		}
		if s.MaxConcurrent <= 0 || s.MaxConcurrent > c.MaxConcurrent {
			s.MaxConcurrent = c.MaxConcurrent
		}
		seenID[s.ID], seenFP[s.Fingerprint] = true, true
	}
	return nil
}

func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := common.Unmarshal(b, &c); err != nil {
		return Config{}, err
	}
	if err := c.normalize(); err != nil {
		return Config{}, err
	}
	return c, nil
}
