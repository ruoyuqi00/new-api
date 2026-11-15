package interactionpackage

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/QuantumNous/new-api/common"
	"net"
	"net/netip"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrMalformedManifest = errors.New("malformed package manifest")
var forbiddenKeys = []string{"request_text", "response_text", "event_id", "authorization", "cookie", "client_ip", "source_to_machine", "user_id", "hostname", "path", "body", "credential", "secret", "password", "identity", "network"}
var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var archiveNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+\.tar\.zst\.age$`)
var partNamePattern = regexp.MustCompile(`^part-[0-9]{6}\.jsonl\.zst\.age$`)

func ParseManifest(data []byte, m *PackageManifest) error {
	if m == nil || common.Unmarshal(data, m) != nil {
		return ErrMalformedManifest
	}
	var raw map[string]json.RawMessage
	if common.Unmarshal(data, &raw) != nil {
		return ErrMalformedManifest
	}
	allowed := map[string]bool{"schema_version": true, "source_id": true, "batch_id": true, "window_start": true, "window_end": true, "archive_name": true, "archive_size": true, "archive_sha256": true, "parts": true, "summaries": true}
	for key := range raw {
		if !allowed[key] {
			return ErrMalformedManifest
		}
	}
	archiveHashOK := len(m.ArchiveSHA256) == 64
	if archiveHashOK {
		_, err := hex.DecodeString(m.ArchiveSHA256)
		archiveHashOK = err == nil
	}
	if m.SchemaVersion != 1 || !safeID.MatchString(m.SourceID) || !safeID.MatchString(m.BatchID) || m.WindowStart.IsZero() || !m.WindowEnd.After(m.WindowStart) || m.ArchiveSize <= 0 || !archiveNamePattern.MatchString(m.ArchiveName) || m.ArchiveName != m.BatchID+".tar.zst.age" || !archiveHashOK || len(m.Parts) == 0 || len(m.Summaries) == 0 {
		return ErrMalformedManifest
	}
	if err := scanForbidden(raw); err != nil {
		return ErrMalformedManifest
	}
	seenDates := map[string]bool{}
	seenSeq := map[string]map[int]bool{}
	for _, p := range m.Parts {
		parts := strings.Split(p.Name, "/")
		if len(parts) != 2 || filepath.IsAbs(p.Name) || path.Clean(p.Name) != p.Name || !partNamePattern.MatchString(parts[1]) || p.Date != parts[0] || p.Size <= 0 || p.Sequence <= 0 || len(p.SHA256) != 64 {
			return ErrMalformedManifest
		}
		pathSequence, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(parts[1], "part-"), ".jsonl.zst.age"))
		if p.Sequence != pathSequence {
			return ErrMalformedManifest
		}
		if _, err := time.Parse("2006-01-02", p.Date); err != nil {
			return ErrMalformedManifest
		}
		if !dateOverlapsWindow(p.Date, m.WindowStart, m.WindowEnd) {
			return ErrMalformedManifest
		}
		if _, err := hex.DecodeString(p.SHA256); err != nil {
			return ErrMalformedManifest
		}
		seenDates[p.Date] = true
		if seenSeq[p.Date] == nil {
			seenSeq[p.Date] = map[int]bool{}
		}
		if seenSeq[p.Date][p.Sequence] {
			return ErrMalformedManifest
		}
		seenSeq[p.Date][p.Sequence] = true
	}
	for _, seqs := range seenSeq {
		first := int(^uint(0) >> 1)
		for sequence := range seqs {
			if sequence < first {
				first = sequence
			}
		}
		for i := first; i < first+len(seqs); i++ {
			if !seqs[i] {
				return ErrMalformedManifest
			}
		}
	}
	seenSummaries := map[string]bool{}
	for _, name := range m.Summaries {
		parts := strings.Split(name, "/")
		if len(parts) != 2 || parts[1] != "summary.json" || !safeID.MatchString(parts[0]) || !seenDates[parts[0]] || seenSummaries[name] {
			return ErrMalformedManifest
		}
		seenSummaries[name] = true
	}
	if len(seenSummaries) != len(seenDates) {
		return ErrMalformedManifest
	}
	for _, id := range []string{m.SourceID, m.BatchID} {
		if a, err := netip.ParseAddr(id); err == nil && a.IsValid() {
			return ErrMalformedManifest
		}
	}
	return nil
}

func scanForbidden(v any) error {
	switch value := v.(type) {
	case map[string]json.RawMessage:
		for key, raw := range value {
			lower := strings.ToLower(key)
			for _, forbidden := range forbiddenKeys {
				if lower == forbidden {
					return ErrMalformedManifest
				}
			}
			var nested any
			if common.Unmarshal(raw, &nested) != nil {
				return ErrMalformedManifest
			}
			if err := scanForbidden(nested); err != nil {
				return err
			}
		}
	case map[string]interface{}:
		for key, nested := range value {
			lower := strings.ToLower(key)
			for _, forbidden := range forbiddenKeys {
				if lower == forbidden {
					return ErrMalformedManifest
				}
			}
			if err := scanForbidden(nested); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range value {
			if err := scanForbidden(item); err != nil {
				return err
			}
		}
	case string:
		if forbiddenValue(value) {
			return ErrMalformedManifest
		}
	}
	return nil
}

func forbiddenValue(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	if _, err := netip.ParseAddr(trimmed); err == nil {
		return true
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "bearer ") || strings.HasPrefix(strings.ToLower(trimmed), "sk-") || strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") {
		return true
	}
	if ip := net.ParseIP(trimmed); ip != nil {
		return true
	}
	lower := strings.ToLower(trimmed)
	for _, marker := range []string{"request", "response", "body", "credential", "secret", "password", "authorization", "cookie", "client_ip", "source_to_machine", "identity", "network", "hostname", "user_id"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func validateSummary(data []byte, date string, c SealConfig) error {
	var summary struct {
		UnsealedParts        int                        `json:"unsealed_parts"`
		Date                 string                     `json:"date"`
		Timezone             string                     `json:"timezone"`
		WindowStart          time.Time                  `json:"window_start"`
		WindowEnd            time.Time                  `json:"window_end"`
		RawTextPersisted     bool                       `json:"raw_text_persisted"`
		TotalRequests        int64                      `json:"total_requests"`
		InputBytes           int64                      `json:"input_bytes"`
		OutputBytes          int64                      `json:"output_bytes"`
		JSONLBytes           int64                      `json:"jsonl_bytes"`
		CompressedBytes      int64                      `json:"compressed_bytes"`
		EncryptedBytes       int64                      `json:"encrypted_bytes"`
		Models               map[string]json.RawMessage `json:"models"`
		Dropped              map[string]json.RawMessage `json:"collector_rejections"`
		GatewayStatsRequired bool                       `json:"gateway_stats_required"`
	}
	if common.Unmarshal(data, &summary) != nil {
		return errors.New("invalid summary")
	}
	var raw map[string]json.RawMessage
	if common.Unmarshal(data, &raw) != nil {
		return errors.New("invalid summary")
	}
	allowed := map[string]bool{"unsealed_parts": true, "date": true, "timezone": true, "window_start": true, "window_end": true, "raw_text_persisted": true, "total_requests": true, "input_bytes": true, "output_bytes": true, "jsonl_bytes": true, "compressed_bytes": true, "encrypted_bytes": true, "models": true, "collector_rejections": true, "gateway_stats_required": true}
	if len(raw) != len(allowed) {
		return errors.New("invalid summary schema")
	}
	for key := range raw {
		if !allowed[key] {
			return errors.New("invalid summary schema")
		}
	}
	if err := scanForbidden(raw); err != nil {
		return errors.New("forbidden summary metadata")
	}
	timezone := "UTC"
	if c.Timezone != nil {
		timezone = c.Timezone.String()
	}
	if summary.Date != date || summary.Timezone != timezone || summary.WindowStart.IsZero() || summary.WindowEnd.IsZero() || summary.WindowEnd.Before(summary.WindowStart) || summary.WindowStart.Before(c.WindowStart) || !summary.WindowEnd.Before(c.WindowEnd) || summary.WindowStart.In(c.WindowStart.Location()).Format("2006-01-02") != date || summary.WindowEnd.In(c.WindowStart.Location()).Format("2006-01-02") != date || summary.Models == nil || summary.Dropped == nil {
		return errors.New("summary outside window")
	}
	if summary.UnsealedParts <= 0 || summary.TotalRequests <= 0 || summary.InputBytes < 0 || summary.OutputBytes < 0 || summary.JSONLBytes <= 0 || summary.CompressedBytes <= 0 || summary.EncryptedBytes <= 0 {
		return errors.New("invalid summary values")
	}
	var modelRequests, modelInputBytes, modelOutputBytes int64
	for model, data := range summary.Models {
		if forbiddenValue(model) {
			return errors.New("forbidden summary metadata")
		}
		var modelRaw map[string]json.RawMessage
		if common.Unmarshal(data, &modelRaw) != nil || len(modelRaw) != 5 {
			return errors.New("invalid model summary")
		}
		for key := range modelRaw {
			if key != "requests" && key != "input_bytes" && key != "output_bytes" && key != "prompt_tokens" && key != "completion_tokens" {
				return errors.New("invalid model summary")
			}
		}
		var counts struct {
			Requests         int64 `json:"requests"`
			InputBytes       int64 `json:"input_bytes"`
			OutputBytes      int64 `json:"output_bytes"`
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		}
		if common.Unmarshal(data, &counts) != nil || counts.Requests < 0 || counts.InputBytes < 0 || counts.OutputBytes < 0 || counts.PromptTokens < 0 || counts.CompletionTokens < 0 {
			return errors.New("invalid model summary")
		}
		modelRequests += counts.Requests
		modelInputBytes += counts.InputBytes
		modelOutputBytes += counts.OutputBytes
	}
	if modelRequests != summary.TotalRequests || modelInputBytes != summary.InputBytes || modelOutputBytes != summary.OutputBytes {
		return errors.New("inconsistent model summary")
	}
	for reason, data := range summary.Dropped {
		if forbiddenValue(reason) {
			return errors.New("forbidden summary metadata")
		}
		var count int64
		if common.Unmarshal(data, &count) != nil || count < 0 {
			return errors.New("invalid dropped summary")
		}
	}
	return nil
}
