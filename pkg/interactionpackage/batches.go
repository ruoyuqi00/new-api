package interactionpackage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/interactioncapture"
)

type batchPlan struct {
	BatchID string `json:"batch_id"`
	First   int    `json:"first"`
	Count   int    `json:"count"`
}

type packagingJournal struct {
	SchemaVersion   int         `json:"schema_version"`
	SourceID        string      `json:"source_id"`
	WindowStart     time.Time   `json:"window_start"`
	WindowEnd       time.Time   `json:"window_end"`
	Timezone        string      `json:"timezone"`
	ArchiveLimit    int64       `json:"archive_limit"`
	CiphertextLimit int64       `json:"ciphertext_limit"`
	SourceDigest    string      `json:"source_digest"`
	RecipientDigest string      `json:"recipient_digest"`
	Batches         []batchPlan `json:"batches"`
}

// SealBatches snapshots all completed parts after collection has stopped. Its
// local journal assigns every part exactly once to an opaque immutable batch.
// Only encrypted parts are read; no recipient identity or decryption is used.
func SealBatches(c SealConfig) ([]PackageManifest, error) {
	parts, daily, err := collectSealParts(&c)
	if err != nil {
		return nil, err
	}
	// Version 2 requires retained local publication certificates. Older journals
	// cannot distinguish unsealed assignments from published artifacts cleaned
	// by the sender, so they must fail closed instead of being replayed.
	journal := packagingJournal{SchemaVersion: 2, SourceID: c.SourceID, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd, Timezone: c.Timezone.String(), ArchiveLimit: c.MaxArchiveBytes, CiphertextLimit: c.MaxCiphertextBytes}
	h := sha256.New()
	for _, part := range parts {
		_, _ = fmt.Fprintf(h, "%s/%s %d %s %s\n", part.date, filepath.Base(part.path), part.size, part.hash, part.metadataHash)
	}
	dates := make([]string, 0, len(daily))
	for date := range daily {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		sum := sha256.Sum256(daily[date])
		_, _ = fmt.Fprintf(h, "%s %x\n", date, sum)
	}
	journal.SourceDigest = hex.EncodeToString(h.Sum(nil))
	recipientDigest := sha256.Sum256([]byte(fmt.Sprint(c.Recipient)))
	journal.RecipientDigest = hex.EncodeToString(recipientDigest[:])
	// The source owns one collection snapshot in this output directory. A run
	// label or window change must not create a second delivery of the same parts.
	journalPath := filepath.Join(c.OutputDir, "."+c.SourceID+".packaging.json")
	if _, err := os.Lstat(journalPath); os.IsNotExist(err) {
		// Missing local state must not silently create duplicate deliveries of
		// already sealed parts, including packages made by the single-batch API.
		entries, err := os.ReadDir(c.OutputDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".manifest.json") && !strings.HasSuffix(entry.Name(), ".manifest.json.pending") {
				continue
			}
			data, err := readLocalMetadata(filepath.Join(c.OutputDir, entry.Name()))
			var existing PackageManifest
			if err != nil || ParseManifest(data, &existing) != nil {
				return nil, errors.New("unreconciled package metadata exists")
			}
			if existing.SourceID != c.SourceID {
				continue
			}
			for _, part := range existing.Parts {
				if daily[part.Date] != nil {
					return nil, errors.New("source packages exist without their packaging journal")
				}
			}
		}
		journal.Batches, err = planBatches(c, parts, daily)
		if err != nil {
			return nil, err
		}
		// Validate all subset summaries before any archive is published.
		for _, batch := range journal.Batches {
			if _, err := batchSummaries(c, parts[batch.First:batch.First+batch.Count], daily); err != nil {
				return nil, err
			}
		}
		data, err := common.Marshal(journal)
		if err != nil {
			return nil, err
		}
		if err := writeExclusive(journalPath, data); err != nil {
			return nil, err
		}
	} else {
		data, err := readLocalMetadata(journalPath)
		if err != nil {
			return nil, err
		}
		var saved packagingJournal
		if common.Unmarshal(data, &saved) != nil || saved.SchemaVersion != journal.SchemaVersion || saved.SourceID != journal.SourceID || !saved.WindowStart.Equal(journal.WindowStart) || !saved.WindowEnd.Equal(journal.WindowEnd) || saved.Timezone != journal.Timezone || saved.ArchiveLimit != journal.ArchiveLimit || saved.CiphertextLimit != journal.CiphertextLimit || saved.SourceDigest != journal.SourceDigest || saved.RecipientDigest != journal.RecipientDigest || len(saved.Batches) == 0 {
			return nil, errors.New("packaging journal conflicts with source snapshot")
		}
		journal = saved
	}
	seen := map[string]bool{}
	next := 0
	for _, batch := range journal.Batches {
		if !safeID.MatchString(batch.BatchID) || forbiddenValue(batch.BatchID) || seen[batch.BatchID] || batch.First != next || batch.Count <= 0 || batch.Count > len(parts)-next {
			return nil, errors.New("invalid packaging journal assignments")
		}
		seen[batch.BatchID] = true
		next += batch.Count
	}
	if next != len(parts) {
		return nil, errors.New("incomplete packaging journal assignments")
	}
	manifests := make([]PackageManifest, 0, len(journal.Batches))
	for _, batch := range journal.Batches {
		selected := parts[batch.First : batch.First+batch.Count]
		summaries, err := batchSummaries(c, selected, daily)
		if err != nil {
			return manifests, err
		}
		config := c
		config.BatchID = batch.BatchID
		manifest, err := sealParts(config, selected, summaries)
		if err != nil {
			return manifests, err
		}
		manifests = append(manifests, manifest)
	}
	return manifests, nil
}

func planBatches(c SealConfig, parts []sealPart, daily map[string][]byte) ([]batchPlan, error) {
	limit := c.MaxCiphertextBytes
	if limit > 512<<20 {
		limit = 512 << 20
	}
	var plans []batchPlan
	for first := 0; first < len(parts); {
		var ciphertext, tarBytes int64
		// Tar framing, zstd framing, and age framing are included conservatively.
		// The streaming writer independently enforces the exact final byte limit.
		tarBytes = 1024
		seenDates := map[string]bool{}
		next := first
		for next < len(parts) && next-first < 5000 {
			part := parts[next]
			partTar := int64(512) + ((part.size+511)/512)*512
			if !seenDates[part.date] {
				partTar += 512 + ((int64(len(daily[part.date]))+511)/512)*512
			}
			total := tarBytes + partTar
			if part.size > limit-ciphertext || total > c.MaxArchiveBytes || total+total/64+8192 > c.MaxArchiveBytes {
				break
			}
			ciphertext += part.size
			tarBytes = total
			seenDates[part.date] = true
			next++
		}
		if next == first {
			return nil, errors.New("single encrypted part exceeds package budget")
		}
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return nil, errors.New("package randomness unavailable")
		}
		plans = append(plans, batchPlan{BatchID: hex.EncodeToString(nonce), First: first, Count: next - first})
		first = next
	}
	return plans, nil
}

func batchSummaries(c SealConfig, parts []sealPart, daily map[string][]byte) (map[string][]byte, error) {
	byDate := map[string][]sealPart{}
	for _, part := range parts {
		byDate[part.date] = append(byDate[part.date], part)
	}
	result := make(map[string][]byte, len(byDate))
	for date, selected := range byDate {
		var full interactioncapture.Summary
		if common.Unmarshal(daily[date], &full) != nil {
			return nil, errors.New("invalid daily summary")
		}
		if len(selected) == full.UnsealedParts {
			result[date] = daily[date]
			continue
		}
		summary := interactioncapture.Summary{Date: date, Timezone: c.Timezone.String(), RawTextPersisted: true, Models: map[string]interactioncapture.ModelSummary{}, Dropped: map[string]int64{}}
		for _, part := range selected {
			data, err := readLocalMetadata(filepath.Join(filepath.Dir(part.path), fmt.Sprintf("part-%06d.json", part.manifest.Sequence)))
			digest := sha256.Sum256(data)
			var manifest sealPartManifest
			if err != nil || hex.EncodeToString(digest[:]) != part.metadataHash || common.Unmarshal(data, &manifest) != nil || manifest.Summary == nil {
				return nil, errors.New("split delivery requires complete per-part summary metadata")
			}
			mergePackageSummary(&summary, *manifest.Summary)
		}
		// Daily rejection counters belong to exactly one package for the date.
		if selected[len(selected)-1].manifest.Sequence == full.UnsealedParts {
			summary.Dropped = full.Dropped
			summary.GatewayStatsRequired = full.GatewayStatsRequired
		}
		data, err := common.Marshal(summary)
		if err != nil || validateSummary(data, date, c) != nil {
			return nil, errors.New("invalid package subset summary")
		}
		result[date] = data
	}
	return result, nil
}

func mergePackageSummary(dst *interactioncapture.Summary, src interactioncapture.Summary) {
	dst.UnsealedParts += src.UnsealedParts
	dst.TotalRequests += src.TotalRequests
	dst.InputBytes += src.InputBytes
	dst.OutputBytes += src.OutputBytes
	dst.JSONLBytes += src.JSONLBytes
	dst.CompressedBytes += src.CompressedBytes
	dst.EncryptedBytes += src.EncryptedBytes
	if dst.WindowStart.IsZero() || src.WindowStart.Before(dst.WindowStart) {
		dst.WindowStart = src.WindowStart
	}
	if src.WindowEnd.After(dst.WindowEnd) {
		dst.WindowEnd = src.WindowEnd
	}
	for model, counts := range src.Models {
		current := dst.Models[model]
		current.Requests += counts.Requests
		current.InputBytes += counts.InputBytes
		current.OutputBytes += counts.OutputBytes
		current.PromptTokens += counts.PromptTokens
		current.CompletionTokens += counts.CompletionTokens
		dst.Models[model] = current
	}
}
