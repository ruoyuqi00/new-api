package claude

import (
	"fmt"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type channelCacheUsage struct {
	total       int64
	totalKnown  bool
	buckets     [2]int64
	usageCounts [4]int64 // uncached input, output, adjusted cache read/write
}

// Adjust usage once, at the upstream response boundary. The resulting counts
// feed both the client response and settlement. Never apply this to cumulative
// local usage or converted totals: that would multiply the same count twice.
func adjustChannelCacheUsage(c *gin.Context, info *relaycommon.RelayInfo, cache *channelCacheUsage, data string) (string, error) {
	if info == nil || info.ChannelMeta == nil || !gjson.Valid(data) {
		return data, nil
	}
	cacheMultiplier := info.ChannelSetting.GetClaudeCacheTokenMultiplier()
	inputOutputMultiplier := info.ChannelSetting.GetClaudeInputOutputTokenMultiplier()
	if cacheMultiplier == 1 && inputOutputMultiplier == 1 {
		return data, nil
	}
	var audit map[string]any
	if value, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment); ok {
		audit = value
	} else {
		scope := "cache"
		if cacheMultiplier == 1 {
			scope = "input_output"
		} else if inputOutputMultiplier != 1 {
			scope = "cache,input_output"
		}
		audit = map[string]any{"channel_id": info.ChannelId, "scope": scope,
			"upstream": map[string]any{}, "adjusted": map[string]any{}}
		if cacheMultiplier != 1 {
			audit["multiplier"] = cacheMultiplier
		}
		if inputOutputMultiplier != 1 {
			audit["input_output_multiplier"] = inputOutputMultiplier
		}
	}
	for _, root := range []string{"usage", "message.usage"} {
		usage := gjson.Get(data, root)
		if !usage.IsObject() {
			continue
		}
		original, adjusted := map[string]int64{}, map[string]int64{}
		cacheOriginal, cacheAdjusted := map[string]int64{}, map[string]int64{}
		for _, path := range []string{
			"cache_read_input_tokens", "cache_creation_input_tokens",
			"cache_creation.ephemeral_5m_input_tokens", "cache_creation.ephemeral_1h_input_tokens",
			"claude_cache_creation_5_m_tokens", "claude_cache_creation_1_h_tokens",
		} {
			value := usage.Get(path)
			if !value.Exists() || value.Type == gjson.Null {
				continue
			}
			count, err := strconv.ParseInt(value.Raw, 10, 64)
			if err != nil || count < 0 {
				return "", fmt.Errorf("invalid upstream token count")
			}
			scaled, err := multiplyCacheTokenCount(count, cacheMultiplier)
			if err != nil {
				return "", err
			}
			cacheOriginal[path], cacheAdjusted[path] = count, scaled
			if cacheMultiplier != 1 {
				original[path], adjusted[path] = count, scaled
			}
		}
		for _, path := range []string{"input_tokens", "output_tokens"} {
			value := usage.Get(path)
			if !value.Exists() || value.Type == gjson.Null {
				continue
			}
			count, err := strconv.ParseInt(value.Raw, 10, 64)
			if err != nil || count < 0 {
				return "", fmt.Errorf("invalid upstream token count")
			}
			if inputOutputMultiplier != 1 {
				scaled, scaleErr := multiplyCacheTokenCount(count, inputOutputMultiplier)
				if scaleErr != nil {
					return "", scaleErr
				}
				original[path], adjusted[path] = count, scaled
			}
		}
		cumulative := root == "usage" && gjson.Get(data, "type").String() == "message_delta"
		if err := cache.reconcile(cacheOriginal, cacheAdjusted, cumulative, cacheMultiplier); err != nil {
			return "", err
		}
		if cacheMultiplier != 1 {
			for path, count := range cacheAdjusted {
				adjusted[path] = count
			}
		}
		effectiveAdjusted := make(map[string]int64, len(cacheAdjusted)+2)
		for path, count := range cacheAdjusted {
			effectiveAdjusted[path] = count
		}
		for _, path := range []string{"input_tokens", "output_tokens"} {
			if count, exists := adjusted[path]; exists {
				effectiveAdjusted[path] = count
			}
		}
		if err := cache.validateUsageTotal(usage, effectiveAdjusted, cumulative, cacheMultiplier); err != nil {
			return "", err
		}
		if len(original) == 0 {
			continue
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
func (cache *channelCacheUsage) reconcile(original, adjusted map[string]int64, cumulative bool, multiplier float64) error {
	if !cumulative {
		*cache = channelCacheUsage{}
	}
	if cache.buckets[0] > math.MaxInt64-cache.buckets[1] {
		return fmt.Errorf("upstream token count exceeds supported range")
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
	scaledA, errA := multiplyCacheTokenCount(a, multiplier)
	scaledB, errB := multiplyCacheTokenCount(b, multiplier)
	if errA != nil || errB != nil || scaledA > math.MaxInt64-scaledB {
		return fmt.Errorf("upstream token count exceeds supported range")
	}
	adjusted[totalField] = scaledA + scaledB
	return nil
}

func multiplyCacheTokenCount(count int64, multiplier float64) (int64, error) {
	if count < 0 || multiplier <= 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return 0, fmt.Errorf("upstream token count exceeds supported range")
	}
	// Decimal multiplication avoids spurious ceil(100 * 1.1) = 111 from
	// binary floating-point rounding, and preserves large integer counts.
	scaled := decimal.NewFromInt(count).Mul(decimal.NewFromFloat(multiplier)).Ceil()
	if scaled.GreaterThan(decimal.NewFromInt(math.MaxInt64)) {
		return 0, fmt.Errorf("upstream token count exceeds supported range")
	}
	return scaled.IntPart(), nil
}

// Validate the cumulative totals before compatibility conversion adds them.
// A later delta may supply only output usage, so prior cache counts matter.
func (cache *channelCacheUsage) validateUsageTotal(usage gjson.Result, adjusted map[string]int64, cumulative bool, multiplier float64) error {
	for index, field := range []string{"input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
		count, exists := adjusted[field]
		if index < 2 {
			if !exists {
				value := usage.Get(field)
				exists = value.Exists() && value.Type != gjson.Null
				if exists {
					var err error
					count, err = strconv.ParseInt(value.Raw, 10, 64)
					if err != nil || count < 0 {
						return fmt.Errorf("invalid upstream token count")
					}
				}
			}
		}
		if exists && (!cumulative || count > 0) {
			cache.usageCounts[index] = count
		}
	}
	a, errA := multiplyCacheTokenCount(cache.buckets[0], multiplier)
	b, errB := multiplyCacheTokenCount(cache.buckets[1], multiplier)
	if errA != nil || errB != nil || a > math.MaxInt64-b {
		return fmt.Errorf("upstream token count exceeds supported range")
	}
	counts := cache.usageCounts
	counts[3] = max(counts[3], a+b)
	var total int64
	for _, count := range counts {
		if count > math.MaxInt64-total {
			return fmt.Errorf("upstream token count exceeds supported range")
		}
		total += count
	}
	return nil
}
