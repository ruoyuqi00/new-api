package claude

import (
	"fmt"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const billableTokenMultiplierHeader = "X-Billable-Token-Multiplier"

type channel2695CacheUsage struct {
	total      int64
	totalKnown bool
	buckets    [2]int64
}

// Adjust usage once, at the upstream response boundary. The resulting counts
// feed both the client response and settlement. Never apply this to cumulative
// local usage or converted totals: that would multiply the same count twice.
func adjustChannel2695Usage(c *gin.Context, info *relaycommon.RelayInfo, cache *channel2695CacheUsage, data string) (string, error) {
	if info == nil || info.ChannelMeta == nil || info.ChannelId != 2695 || !gjson.Valid(data) {
		return data, nil
	}
	var audit map[string]any
	if value, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment); ok {
		audit = value
	} else {
		audit = map[string]any{"channel_id": 2695, "multiplier": 1.2,
			"upstream": map[string]any{}, "adjusted": map[string]any{}}
	}
	for _, root := range []string{"usage", "message.usage"} {
		usage := gjson.Get(data, root)
		if !usage.IsObject() {
			continue
		}
		original, adjusted := map[string]int64{}, map[string]int64{}
		for _, path := range []string{
			"input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens",
			"cache_creation.ephemeral_5m_input_tokens", "cache_creation.ephemeral_1h_input_tokens",
			"claude_cache_creation_5_m_tokens", "claude_cache_creation_1_h_tokens",
			"output_tokens_details.thinking_tokens",
		} {
			value := usage.Get(path)
			if !value.Exists() || value.Type == gjson.Null {
				continue
			}
			count, err := strconv.ParseInt(value.Raw, 10, 64)
			if err != nil || count < 0 {
				return "", fmt.Errorf("invalid upstream token count")
			}
			scaled, err := channel2695TokenCount(count)
			if err != nil {
				return "", err
			}
			original[path], adjusted[path] = count, scaled
		}
		if len(original) == 0 {
			continue
		}
		cumulative := root == "usage" && gjson.Get(data, "type").String() == "message_delta"
		if err := cache.reconcile(original, adjusted, cumulative); err != nil {
			return "", err
		}
		for path, count := range adjusted {
			var err error
			data, err = sjson.Set(data, root+"."+path, count)
			if err != nil {
				return "", err
			}
		}
		auditRoot := "usage"
		if root == "message.usage" {
			auditRoot = "message_start_usage"
		}
		audit["upstream"].(map[string]any)[auditRoot] = original
		audit["adjusted"].(map[string]any)[auditRoot] = adjusted
		common.SetContextKey(c, constant.ContextKeyClaudeUsageAdjustment, audit)
	}
	return data, nil
}

// Reconcile the aggregate with the individually rounded TTL buckets, even if
// a cumulative delta repeats the aggregate but omits some or all buckets.
func (cache *channel2695CacheUsage) reconcile(original, adjusted map[string]int64, cumulative bool) error {
	if !cumulative {
		*cache = channel2695CacheUsage{}
	}
	wasComplete := !cache.totalKnown || cache.total == cache.buckets[0]+cache.buckets[1]
	updatedBucket := false
	for i, fields := range [][2]string{
		{"cache_creation.ephemeral_5m_input_tokens", "claude_cache_creation_5_m_tokens"},
		{"cache_creation.ephemeral_1h_input_tokens", "claude_cache_creation_1_h_tokens"},
	} {
		count, exists := original[fields[0]]
		if !exists {
			count, exists = original[fields[1]]
			if exists {
				adjusted[fields[0]] = adjusted[fields[1]]
			}
		}
		// The adapter retains earlier positive usage when a delta omits it or
		// reports zero. Keep the raw buckets under the same accumulation rules.
		if exists && (!cumulative || count > 0) {
			cache.buckets[i] = count
			updatedBucket = true
		}
	}
	a, b := cache.buckets[0], cache.buckets[1]
	if a > math.MaxInt64-b {
		return fmt.Errorf("upstream token count exceeds supported range")
	}
	const totalField = "cache_creation_input_tokens"
	total, updatedTotal := original[totalField]
	updatedTotal = updatedTotal && (!cumulative || total > 0)
	if updatedTotal {
		cache.total, cache.totalKnown = total, true
	} else if updatedBucket && wasComplete {
		cache.total, cache.totalKnown = a+b, true
	}
	if a+b == 0 || a+b != cache.total || (!updatedBucket && !updatedTotal) {
		return nil
	}
	scaledA, errA := channel2695TokenCount(a)
	scaledB, errB := channel2695TokenCount(b)
	if errA != nil || errB != nil || scaledA > math.MaxInt64-scaledB {
		return fmt.Errorf("upstream token count exceeds supported range")
	}
	adjusted[totalField] = scaledA + scaledB
	return nil
}

func channel2695TokenCount(count int64) (int64, error) {
	// ceil(count * 6 / 5), without floating-point rounding or multiplication
	// overflow. Zero remains zero; fractional tokens round up to an integer.
	increase := count / 5
	if count%5 != 0 {
		increase++
	}
	if count < 0 || count > math.MaxInt64-increase {
		return 0, fmt.Errorf("upstream token count exceeds supported range")
	}
	return count + increase, nil
}
