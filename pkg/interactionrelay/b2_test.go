package interactionrelay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestB2UploaderPutUsesEndpointBucketPrefixLengthAndChecksum(t *testing.T) {
	var gotPath, gotLength, gotChecksum string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotLength = r.Header.Get("Content-Length")
		gotChecksum = r.Header.Get("X-Amz-Checksum-Sha256")
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("X-Amz-Checksum-Sha256", gotChecksum)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	b, err := NewB2Uploader(B2Config{Endpoint: srv.URL, Region: "us-east-1", Bucket: "bucket", Prefix: "ins", AccessKeyID: "fake", SecretAccessKey: "fake", TestOnlyHTTP: true})
	require.NoError(t, err)
	require.NoError(t, b.Put(context.Background(), "object", strings.NewReader("hello"), 5, strings.Repeat("ab", 32)))
	require.Equal(t, "/bucket/ins/object", gotPath)
	require.Equal(t, "5", gotLength)
	require.NotEmpty(t, gotChecksum)
}

func TestB2UploaderPutDoesNotReadBackOrDelete(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("X-Amz-Checksum-Sha256", r.Header.Get("X-Amz-Checksum-Sha256"))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	b, err := NewB2Uploader(B2Config{Endpoint: srv.URL, Region: "us-east-1", Bucket: "bucket", Prefix: "ins", AccessKeyID: "fake", SecretAccessKey: "fake", TestOnlyHTTP: true})
	require.NoError(t, err)
	require.NoError(t, b.Put(context.Background(), "object", strings.NewReader("x"), 1, strings.Repeat("a", 64)))
	require.Equal(t, []string{"PUT"}, methods)
}

func TestB2UploaderPutRejectsMissingChecksumResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	b, err := NewB2Uploader(B2Config{Endpoint: srv.URL, Region: "us-east-1", Bucket: "bucket", Prefix: "ins", AccessKeyID: "fake", SecretAccessKey: "fake", TestOnlyHTTP: true})
	require.NoError(t, err)
	require.ErrorIs(t, b.Put(context.Background(), "object", strings.NewReader("x"), 1, strings.Repeat("a", 64)), ErrB2ChecksumUnsupported)
}

func TestB2UploaderRejectsPlainHTTPWithoutTestOptIn(t *testing.T) {
	_, err := NewB2Uploader(B2Config{Endpoint: "http://object.invalid", Region: "us-east-1", Bucket: "bucket", AccessKeyID: "fake", SecretAccessKey: "fake"})
	require.Error(t, err)
}
