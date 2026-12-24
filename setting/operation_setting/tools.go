package operation_setting

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// ---------------------------------------------------------------------------
// Tool call prices ($/1K calls, admin-configurable)
// DB key: tool_price_setting.prices
//
// Key format:
//   - "tool_name"              → default price for all models
//   - "tool_name:model_prefix*" → override for models matching the prefix
//
// Lookup order: longest prefix match → default → hardcoded fallback → 0
// ---------------------------------------------------------------------------

const ToolPriceOptionKey = "tool_price_setting.prices"

var defaultToolPrices = map[string]float64{
	"web_search":         10.0, // OpenAI web search (all models) / Claude web search
	"web_search_preview": 10.0, // OpenAI web search preview (default: reasoning models)
	"file_search":        2.5,  // OpenAI file search (Responses API)
	"google_search":      14.0, // Gemini Grounding with Google Search
	"bing_web_search":    14.0, // Azure-reported Bing search transactions
	"x_search_posts":     5.0,
	"x_search_profiles":  10.0,
	"tool_search":        0,
	"web_fetch":          0,
	"code_execution":     0,
	"code_interpreter":   0, // OpenAI, priced per 1,000 automatic 1 GB containers when configured.
}

var defaultToolPriceOverrides = map[string]float64{
	"web_search_preview:gpt-4o*":       25.0, // non-reasoning models
	"web_search_preview:gpt-4.1*":      25.0,
	"web_search_preview:gpt-4o-mini*":  25.0,
	"web_search_preview:gpt-4.1-mini*": 25.0,
	"web_search:grok*":                 5.0,
}

// ToolPriceSetting is managed by config.GlobalConfig.Register.
type ToolPriceSetting struct {
	Prices map[string]float64 `json:"prices"`
}

var toolPriceSetting = ToolPriceSetting{
	Prices: make(map[string]float64),
}

func init() {
	config.GlobalConfig.Register("tool_price_setting", &toolPriceSetting)
	RebuildToolPriceIndex()
}

// ---------------------------------------------------------------------------
// Precomputed price index (atomic, lock-free on read path)
// ---------------------------------------------------------------------------

type prefixEntry struct {
	prefix   string
	price    float64
	key      string
	override bool
}

type toolPriceIndex struct {
	defaults      map[string]float64
	prefixes      map[string][]prefixEntry
	configuration ToolPriceConfiguration
}

var currentIndex atomic.Pointer[toolPriceIndex]
var toolPriceMutex sync.Mutex

// ToolPriceConfiguration separates operator overrides from inherited prices.
// Prices use USD per thousand calls; the normal quota and group conversion is
// performed at settlement. A zero price disables only the matching rule.
type ToolPriceConfiguration struct {
	Defaults  map[string]float64 `json:"defaults"`
	Overrides map[string]float64 `json:"overrides"`
	Effective map[string]float64 `json:"effective"`
	Unit      string             `json:"unit"`
}

func validToolPriceKey(key string) bool {
	if key == "" || strings.IndexFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return false
	}
	name, model, hasModel := strings.Cut(key, ":")
	if name == "" || strings.Contains(name, "*") {
		return false
	}
	for _, char := range name {
		if char != '_' && char != '-' && char != '.' && (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') {
			return false
		}
	}
	if !hasModel {
		return true
	}
	return strings.TrimSuffix(model, "*") != "" && !strings.ContainsAny(strings.TrimSuffix(model, "*"), ":*")
}

func decodeToolPricesJSON(value string) (map[string]float64, error) {
	raw := json.RawMessage(strings.TrimSpace(value))
	if common.GetJsonType(raw) != "object" {
		return nil, fmt.Errorf("tool prices must be a JSON object")
	}
	if err := common.ValidateJSONTopLevelObjectUniqueKeys(raw); err != nil {
		return nil, err
	}
	var entries map[string]json.RawMessage
	if err := common.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("invalid tool prices: %w", err)
	}
	prices := make(map[string]float64, len(entries))
	for key, rawPrice := range entries {
		if !validToolPriceKey(key) {
			return nil, fmt.Errorf("invalid tool price key %q; use tool_name or tool_name:model_prefix*", key)
		}
		if name, _, _ := strings.Cut(key, ":"); name == "image_generation" {
			return nil, fmt.Errorf("image generation uses model resolution pricing, not a per-tool price")
		}
		var price float64
		if common.GetJsonType(rawPrice) != "number" {
			return nil, fmt.Errorf("tool price %q must be a finite non-negative number", key)
		}
		if err := common.Unmarshal(rawPrice, &price); err != nil || price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			return nil, fmt.Errorf("tool price %q must be a finite non-negative number", key)
		}
		prices[key] = price
	}
	return prices, nil
}

func ValidateToolPricesJSON(value string) error {
	_, err := decodeToolPricesJSON(value)
	return err
}

// LoadToolPricesFromJSONString replaces the entire operator configuration.
// Parsing completes before publication, so rejected values leave billing intact.
func LoadToolPricesFromJSONString(value string) error {
	prices, err := decodeToolPricesJSON(value)
	if err != nil {
		return err
	}
	toolPriceMutex.Lock()
	defer toolPriceMutex.Unlock()
	toolPriceSetting.Prices = prices
	currentIndex.Store(buildToolPriceIndex(prices))
	return nil
}

func copyToolPrices(prices map[string]float64) map[string]float64 {
	copy := make(map[string]float64, len(prices))
	for key, price := range prices {
		copy[key] = price
	}
	return copy
}

func GetToolPriceConfiguration() ToolPriceConfiguration {
	configuration := currentIndex.Load().configuration
	configuration.Defaults = copyToolPrices(configuration.Defaults)
	configuration.Overrides = copyToolPrices(configuration.Overrides)
	configuration.Effective = copyToolPrices(configuration.Effective)
	return configuration
}

func IsBuiltInToolPriceKey(name string) bool {
	_, builtIn := defaultToolPrices[name]
	return builtIn || name == "image_generation"
}

// RebuildToolPriceIndex rebuilds the lookup index from the current config.
// Called on init and after config updates. Not on the billing hot path.
func RebuildToolPriceIndex() {
	toolPriceMutex.Lock()
	defer toolPriceMutex.Unlock()
	currentIndex.Store(buildToolPriceIndex(toolPriceSetting.Prices))
}

func buildToolPriceIndex(prices map[string]float64) *toolPriceIndex {
	defaults := make(map[string]float64, len(defaultToolPrices)+len(defaultToolPriceOverrides))
	for k, v := range defaultToolPrices {
		defaults[k] = v
	}
	for k, v := range defaultToolPriceOverrides {
		defaults[k] = v
	}
	merged := copyToolPrices(defaults)
	overrides := make(map[string]float64, len(prices))
	for k, v := range prices {
		if !validToolPriceKey(k) || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		overrides[k] = v
		merged[k] = v
	}

	idx := &toolPriceIndex{
		defaults:      make(map[string]float64),
		prefixes:      make(map[string][]prefixEntry),
		configuration: ToolPriceConfiguration{Defaults: defaults, Overrides: overrides, Effective: merged, Unit: "USD/1K billable units"},
	}

	for key, price := range merged {
		colonIdx := strings.IndexByte(key, ':')
		if colonIdx < 0 {
			idx.defaults[key] = price
			continue
		}
		toolName := key[:colonIdx]
		modelPart := key[colonIdx+1:]
		prefix := strings.TrimSuffix(modelPart, "*")
		_, override := overrides[key]
		idx.prefixes[toolName] = append(idx.prefixes[toolName], prefixEntry{prefix: prefix, price: price, key: key, override: override})
	}

	for tool := range idx.prefixes {
		entries := idx.prefixes[tool]
		sort.Slice(entries, func(i, j int) bool {
			if len(entries[i].prefix) == len(entries[j].prefix) {
				if entries[i].override != entries[j].override {
					return entries[i].override
				}
				return entries[i].key < entries[j].key
			}
			return len(entries[i].prefix) > len(entries[j].prefix)
		})
		idx.prefixes[tool] = entries
	}

	return idx
}

// GetToolPriceForModel returns the price ($/1K calls) for a tool given a model name.
// Lookup: longest prefix match → tool default → 0.
func GetToolPriceForModel(toolName, modelName string) float64 {
	idx := currentIndex.Load()
	if idx == nil {
		if v, ok := defaultToolPrices[toolName]; ok {
			return v
		}
		return 0
	}

	if entries, ok := idx.prefixes[toolName]; ok && modelName != "" {
		for _, e := range entries {
			if strings.HasPrefix(modelName, e.prefix) {
				return e.price
			}
		}
	}

	if p, ok := idx.defaults[toolName]; ok {
		return p
	}
	return 0
}

// GetToolPrice is a convenience wrapper when no model name is needed.
func GetToolPrice(toolName string) float64 {
	return GetToolPriceForModel(toolName, "")
}

// ---------------------------------------------------------------------------
// GPT Image 1 per-call pricing (special: depends on quality + size)
// ---------------------------------------------------------------------------

const (
	GPTImage1Low1024x1024    = 0.011
	GPTImage1Low1024x1536    = 0.016
	GPTImage1Low1536x1024    = 0.016
	GPTImage1Medium1024x1024 = 0.042
	GPTImage1Medium1024x1536 = 0.063
	GPTImage1Medium1536x1024 = 0.063
	GPTImage1High1024x1024   = 0.167
	GPTImage1High1024x1536   = 0.25
	GPTImage1High1536x1024   = 0.25
)

func GetGPTImage1PriceOnceCall(quality string, size string) float64 {
	prices := map[string]map[string]float64{
		"low": {
			"1024x1024": GPTImage1Low1024x1024,
			"1024x1536": GPTImage1Low1024x1536,
			"1536x1024": GPTImage1Low1536x1024,
		},
		"medium": {
			"1024x1024": GPTImage1Medium1024x1024,
			"1024x1536": GPTImage1Medium1024x1536,
			"1536x1024": GPTImage1Medium1536x1024,
		},
		"high": {
			"1024x1024": GPTImage1High1024x1024,
			"1024x1536": GPTImage1High1024x1536,
			"1536x1024": GPTImage1High1536x1024,
		},
	}

	if qualityMap, exists := prices[quality]; exists {
		if price, exists := qualityMap[size]; exists {
			return price
		}
	}

	return GPTImage1High1024x1024
}

// ---------------------------------------------------------------------------
// Gemini audio input pricing (per-million tokens, model-specific)
// ---------------------------------------------------------------------------

const (
	Gemini25FlashPreviewInputAudioPrice     = 1.00
	Gemini25FlashProductionInputAudioPrice  = 1.00
	Gemini25FlashLitePreviewInputAudioPrice = 0.50
	Gemini25FlashNativeAudioInputAudioPrice = 3.00
	Gemini20FlashInputAudioPrice            = 0.70
	GeminiRoboticsER15InputAudioPrice       = 1.00
)

func GetGeminiInputAudioPricePerMillionTokens(modelName string) float64 {
	if strings.HasPrefix(modelName, "gemini-2.5-flash-preview-native-audio") {
		return Gemini25FlashNativeAudioInputAudioPrice
	} else if strings.HasPrefix(modelName, "gemini-2.5-flash-preview-lite") {
		return Gemini25FlashLitePreviewInputAudioPrice
	} else if strings.HasPrefix(modelName, "gemini-2.5-flash-preview") {
		return Gemini25FlashPreviewInputAudioPrice
	} else if strings.HasPrefix(modelName, "gemini-2.5-flash") {
		return Gemini25FlashProductionInputAudioPrice
	} else if strings.HasPrefix(modelName, "gemini-2.0-flash") {
		return Gemini20FlashInputAudioPrice
	} else if strings.HasPrefix(modelName, "gemini-robotics-er-1.5") {
		return GeminiRoboticsER15InputAudioPrice
	}
	return 0
}
