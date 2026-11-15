package interactionrelay

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// B2Config is relay-only runtime configuration. It must never be passed to a
// business-side sender or serialized into a package.
type B2Config struct {
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	TestOnlyHTTP    bool   `json:"-"`
}

// LoadB2ConfigFromEnv loads destination settings and a relay-only root-owned
// JSON secret file. Credentials are never accepted from business configuration.
func LoadB2ConfigFromEnv() (B2Config, error) {
	cfg := B2Config{Endpoint: os.Getenv("INTERACTION_PACKAGE_RELAY_B2_ENDPOINT"), Region: os.Getenv("INTERACTION_PACKAGE_RELAY_B2_REGION"), Bucket: os.Getenv("INTERACTION_PACKAGE_RELAY_B2_BUCKET"), Prefix: os.Getenv("INTERACTION_PACKAGE_RELAY_B2_PREFIX")}
	if path := os.Getenv("INTERACTION_PACKAGE_RELAY_B2_SECRET_FILE"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return B2Config{}, err
		}
		if err := common.Unmarshal(b, &cfg); err != nil {
			return B2Config{}, err
		}
	}
	if cfg.Endpoint == "" || cfg.Region == "" || cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return B2Config{}, errors.New("relay B2 configuration incomplete")
	}
	return cfg, nil
}

type B2Uploader struct {
	client *s3.Client
	cfg    B2Config
}

var ErrB2ChecksumUnsupported = errors.New("B2 provider did not return SHA-256 checksum")

func NewB2Uploader(cfg B2Config) (*B2Uploader, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Region) == "" || strings.TrimSpace(cfg.Bucket) == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return nil, errors.New("relay B2 configuration incomplete")
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "https" && !(cfg.TestOnlyHTTP && u.Scheme == "http")) || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid relay B2 endpoint")
	}
	awsCfg := aws.Config{Region: cfg.Region, Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, "")}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(strings.TrimRight(cfg.Endpoint, "/"))
		o.EndpointResolver = s3.EndpointResolverFromURL(strings.TrimRight(cfg.Endpoint, "/"))
		o.UsePathStyle = true
	})
	return &B2Uploader{client: client, cfg: cfg}, nil
}

func (b *B2Uploader) Put(ctx context.Context, objectKey string, r io.Reader, size int64, sha256Hex string) error {
	if b == nil || b.client == nil || r == nil || size < 0 {
		return errors.New("invalid B2 upload")
	}
	digest, err := hex.DecodeString(strings.TrimSpace(sha256Hex))
	if err != nil || len(digest) != 32 {
		return errors.New("invalid SHA-256 digest")
	}
	key := strings.Trim(strings.TrimSpace(b.cfg.Prefix), "/")
	if key != "" && !strings.HasPrefix(strings.TrimLeft(objectKey, "/"), key+"/") && strings.TrimLeft(objectKey, "/") != key {
		key += "/"
	}
	key += strings.TrimLeft(objectKey, "/")
	checksum := base64.StdEncoding.EncodeToString(digest)
	out, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(b.cfg.Bucket), Key: aws.String(key), Body: r, ContentLength: aws.Int64(size), ChecksumSHA256: aws.String(checksum)})
	if err != nil {
		return err
	}
	if out.ChecksumSHA256 == nil {
		return ErrB2ChecksumUnsupported
	}
	if *out.ChecksumSHA256 != checksum {
		return errors.New("B2 checksum response mismatch")
	}
	return nil
}
