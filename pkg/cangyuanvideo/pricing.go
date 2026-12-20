package cangyuanvideo

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
	"github.com/tidwall/gjson"
)

// Snapshot of the direct VIDEO catalog verified on 2026-12-18. The pricing
// expressions return a total amount for one video task in catalog units.
//
//go:embed cangyuan_prices.json
var cangyuanPriceData []byte

const SellMultiplier = 1.20
const UpstreamQuotaPerUnit = 500_000

type cangyuanTariff struct {
	Expr                    string              `json:"expr"`
	Resolutions             []string            `json:"resolutions"`
	DefaultResolution       string              `json:"default_resolution"`
	DurationMin             int                 `json:"duration_min"`
	DurationMax             int                 `json:"duration_max"`
	DefaultDuration         int                 `json:"default_duration"`
	DurationRequired        bool                `json:"duration_required"`
	PromptMaxLength         int                 `json:"prompt_max_length"`
	MaxImages               int                 `json:"max_images"`
	MaxVideos               int                 `json:"max_videos"`
	MaxAudios               int                 `json:"max_audios"`
	StrictReferenceLimits   bool                `json:"strict_reference_limits"`
	MaxCombinedImages       int                 `json:"max_combined_images"`
	AspectRatios            []string            `json:"aspect_ratios"`
	NativeResolution        bool                `json:"native_resolution"`
	SupportsContinuation    bool                `json:"supports_continuation"`
	LastFrameRequiresFirst  bool                `json:"last_frame_requires_first"`
	FrameInputs             string              `json:"frame_inputs"`
	FrameReferenceExclusive bool                `json:"frame_reference_exclusive"`
	FrameAspectExclusive    bool                `json:"frame_aspect_exclusive"`
	RequiredAspectRatio     bool                `json:"required_aspect_ratio"`
	AspectRatioByResolution map[string][]string `json:"aspect_ratio_by_resolution"`
	OutOfStock              bool                `json:"out_of_stock"`
	RequiresUsage           bool                `json:"requires_usage"`
	InputSeconds            bool                `json:"input_seconds"`
	ReferenceTier           bool                `json:"reference_tier"`
	PerSecond               bool                `json:"per_second"`
	DisplayTier             string              `json:"display_tier"`
	program                 *vm.Program
}

var cangyuanTariffs, cangyuanCatalogError = loadCangyuanTariffs()

type cangyuanFacts struct {
	Count           float64                       `expr:"n"`
	Seconds         float64                       `expr:"vs"`
	InputSeconds    float64                       `expr:"ivs"`
	ReferenceVideos float64                       `expr:"vref"`
	Param           func(string) string           `expr:"param"`
	Tier            func(string, float64) float64 `expr:"tier"`
	Has             func(string, string) bool     `expr:"has"`
}

func loadCangyuanTariffs() (map[string]cangyuanTariff, error) {
	var tariffs map[string]cangyuanTariff
	if err := common.Unmarshal(cangyuanPriceData, &tariffs); err != nil {
		return nil, err
	}
	for name, tariff := range tariffs {
		if tariff.RequiresUsage {
			continue
		}
		program, err := expr.Compile(tariff.Expr, expr.Env(cangyuanFacts{}), expr.AsFloat64())
		if err != nil {
			return nil, fmt.Errorf("invalid tariff for %s: %w", name, err)
		}
		tariff.program = program
		tariffs[name] = tariff
	}
	return tariffs, nil
}

type VideoQuote struct {
	Amount                        float64
	UnitPrice                     float64
	Rate                          dto.VideoTaskRate
	Resolution                    string
	HasReferenceVideo             bool
	IncludesReferenceVideoSeconds bool
	Estimate                      bool
}

func Quote(modelName string, body []byte) (float64, error) {
	quote, err := QuoteDetails(modelName, body)
	return quote.Amount, err
}

// QuoteWithRate returns the local estimate and its unit from the same tariff.
func QuoteWithRate(modelName string, body []byte) (float64, dto.VideoTaskRate, error) {
	quote, err := QuoteDetails(modelName, body)
	return quote.Amount, quote.Rate, err
}

func QuoteDetails(modelName string, body []byte) (VideoQuote, error) {
	if cangyuanCatalogError != nil {
		return VideoQuote{}, errors.New("video pricing is unavailable")
	}
	tariff, ok := cangyuanTariffs[modelName]
	if !ok || tariff.OutOfStock {
		return VideoQuote{}, errors.New("video model is currently unavailable")
	}
	if tariff.PromptMaxLength > 0 {
		prompt := gjson.GetBytes(body, "prompt")
		if prompt.Type != gjson.String || strings.TrimSpace(prompt.Str) == "" || utf8.RuneCountInString(prompt.Str) > tariff.PromptMaxLength {
			return VideoQuote{}, fmt.Errorf("prompt is required and must be at most %d characters", tariff.PromptMaxLength)
		}
	}
	if tariff.StrictReferenceLimits || tariff.MaxImages > 0 || tariff.MaxVideos > 0 || tariff.MaxAudios > 0 {
		if prompt := gjson.GetBytes(body, "prompt"); prompt.Type != gjson.String || strings.TrimSpace(prompt.Str) == "" {
			return VideoQuote{}, errors.New("prompt is required")
		}
		for _, media := range []struct {
			field string
			limit int
		}{
			{"reference_image_urls", tariff.MaxImages},
			{"reference_videos", tariff.MaxVideos},
			{"reference_audios", tariff.MaxAudios},
		} {
			value := gjson.GetBytes(body, media.field)
			if !value.Exists() {
				continue
			}
			if !value.IsArray() || len(value.Array()) > media.limit {
				return VideoQuote{}, fmt.Errorf("%s must be an array of at most %d public HTTPS URLs", media.field, media.limit)
			}
			for _, item := range value.Array() {
				u, err := url.Parse(item.Str)
				if item.Type != gjson.String || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
					return VideoQuote{}, fmt.Errorf("%s must contain public HTTPS URLs", media.field)
				}
			}
		}
	}
	if tariff.MaxCombinedImages > 0 {
		count := len(gjson.GetBytes(body, "reference_image_urls").Array())
		for _, field := range []string{"first_image_url", "last_image_url"} {
			if gjson.GetBytes(body, field).Exists() {
				count++
			}
		}
		if count > tariff.MaxCombinedImages {
			return VideoQuote{}, fmt.Errorf("at most %d reference images and frames in total are supported", tariff.MaxCombinedImages)
		}
	}
	aspect := gjson.GetBytes(body, "aspect_ratio")
	if tariff.RequiredAspectRatio && (!aspect.Exists() || aspect.Type != gjson.String || strings.TrimSpace(aspect.Str) == "") {
		return VideoQuote{}, errors.New("aspect_ratio is required for this video model")
	}
	if aspect.Exists() && len(tariff.AspectRatios) > 0 {
		if aspect.Type != gjson.String || !slices.Contains(tariff.AspectRatios, aspect.Str) {
			return VideoQuote{}, errors.New("unsupported aspect_ratio for this video model")
		}
	}
	if previous := gjson.GetBytes(body, "previous_video"); previous.Exists() && tariff.StrictReferenceLimits {
		if !tariff.SupportsContinuation {
			return VideoQuote{}, errors.New("video continuation is unavailable for this model")
		}
		u, err := url.Parse(previous.Str)
		if previous.Type != gjson.String || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return VideoQuote{}, errors.New("previous_video must be a public HTTPS URL")
		}
	}
	if tariff.LastFrameRequiresFirst || tariff.FrameInputs != "" {
		first := gjson.GetBytes(body, "first_image_url")
		last := gjson.GetBytes(body, "last_image_url")
		if tariff.FrameInputs == "none" && (first.Exists() || last.Exists()) {
			return VideoQuote{}, errors.New("frame inputs are unavailable for this video model")
		}
		if tariff.FrameInputs == "first" && last.Exists() {
			return VideoQuote{}, errors.New("the last frame is unavailable for this video model")
		}
		for _, frame := range []gjson.Result{first, last} {
			if !frame.Exists() {
				continue
			}
			u, err := url.Parse(frame.Str)
			if frame.Type != gjson.String || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				return VideoQuote{}, errors.New("frame inputs must be public HTTPS URLs")
			}
		}
		if !first.Exists() && last.Exists() {
			return VideoQuote{}, errors.New("the last frame requires a first frame")
		}
		if first.Exists() && tariff.FrameAspectExclusive && gjson.GetBytes(body, "aspect_ratio").Exists() {
			return VideoQuote{}, errors.New("omit aspect_ratio when providing a first frame")
		}
		if first.Exists() && tariff.FrameReferenceExclusive && (len(gjson.GetBytes(body, "reference_image_urls").Array()) > 0 ||
			len(gjson.GetBytes(body, "reference_videos").Array()) > 0 ||
			len(gjson.GetBytes(body, "reference_audios").Array()) > 0) {
			return VideoQuote{}, errors.New("omit reference media when providing frames")
		}
	}
	if n := gjson.GetBytes(body, "n"); n.Exists() && (n.Type != gjson.Number || n.Num != 1) {
		return VideoQuote{}, errors.New("only one video per request is supported")
	}
	if gjson.GetBytes(body, "seconds").Exists() {
		return VideoQuote{}, errors.New("use duration for video length")
	}
	resolution := tariff.DefaultResolution
	if value := gjson.GetBytes(body, "resolution"); value.Exists() && len(tariff.Resolutions) > 0 {
		if tariff.NativeResolution {
			return VideoQuote{}, errors.New("omit resolution for this native-resolution video model")
		}
		resolution = value.String()
		if value.Type != gjson.String || !slices.Contains(tariff.Resolutions, strings.ToLower(resolution)) {
			return VideoQuote{}, errors.New("unsupported resolution for this video model")
		}
	}
	if aspect.Exists() {
		if allowed, ok := tariff.AspectRatioByResolution[strings.ToLower(resolution)]; ok &&
			!slices.Contains(allowed, aspect.Str) {
			return VideoQuote{}, errors.New("unsupported aspect_ratio for this resolution")
		}
	}
	seconds := tariff.DefaultDuration
	if tariff.DurationRequired && !gjson.GetBytes(body, "duration").Exists() {
		return VideoQuote{}, errors.New("duration is required")
	}
	if tariff.DurationMin > 0 {
		if value := gjson.GetBytes(body, "duration"); value.Exists() {
			valueInt, err := strconv.Atoi(value.Raw)
			if value.Type != gjson.Number || err != nil || valueInt < tariff.DurationMin || (tariff.DurationMax > 0 && valueInt > tariff.DurationMax) {
				return VideoQuote{}, errors.New("duration is outside the supported range")
			}
			seconds = valueInt
		}
	}
	referenceVideos := 0
	if tariff.ReferenceTier || tariff.InputSeconds {
		value := gjson.GetBytes(body, "reference_videos")
		if value.Exists() && !value.IsArray() {
			return VideoQuote{}, errors.New("reference_videos must be an array")
		}
		for _, ref := range value.Array() {
			if ref.Type != gjson.String || strings.TrimSpace(ref.Str) == "" {
				return VideoQuote{}, errors.New("reference_videos must contain video URLs")
			}
			referenceVideos++
		}
	}
	if tariff.ReferenceTier && gjson.GetBytes(body, "video_url").Exists() {
		return VideoQuote{}, errors.New("use reference_videos for video references")
	}
	result := VideoQuote{
		Resolution:                    resolution,
		HasReferenceVideo:             referenceVideos > 0,
		IncludesReferenceVideoSeconds: tariff.InputSeconds,
		Rate:                          dto.VideoTaskRate{Seconds: float64(seconds)},
	}
	if result.Resolution == "" && tariff.DisplayTier != "default" {
		result.Resolution = tariff.DisplayTier
	}
	if tariff.RequiresUsage {
		result.Estimate = true
		result.Rate.Unit = "recorded_usage"
		switch modelName {
		case "topaz-video-upscale":
			if video := gjson.GetBytes(body, "video_url"); video.Type != gjson.String || strings.TrimSpace(video.Str) == "" {
				return VideoQuote{}, errors.New("video_url is required")
			}
			result.Amount = 0.15 * SellMultiplier
			return result, nil
		case "mu1-muse-director":
			images := len(gjson.GetBytes(body, "reference_image_urls").Array())
			result.Amount = (float64(images)*0.06 + float64(max(seconds, 1))*0.04) * SellMultiplier
			return result, nil
		}
		return VideoQuote{}, errors.New("video price is unavailable")
	}
	amount, err := tariff.evaluate(resolution, float64(seconds), float64(referenceVideos))
	if err != nil {
		return VideoQuote{}, err
	}
	result.Amount = amount
	result.Rate.Unit = string(operation_setting.VideoBillingUnitPerSuccessfulTask)
	result.UnitPrice = amount
	if tariff.PerSecond {
		result.Rate.Unit = string(operation_setting.VideoBillingUnitPerSecond)
		result.UnitPrice, err = tariff.evaluate(resolution, 1, float64(referenceVideos))
	}
	// A URL alone does not establish the source duration. Reserve the output
	// portion and settle from measured usage for these requests.
	result.Estimate = tariff.InputSeconds && result.HasReferenceVideo
	return result, err
}

func (tariff cangyuanTariff) evaluate(resolution string, seconds, references float64) (float64, error) {
	facts := cangyuanFacts{
		Count:           1,
		Seconds:         seconds,
		ReferenceVideos: references,
		Param: func(key string) string {
			if key == "resolution" {
				return resolution
			}
			return ""
		},
		Tier: func(_ string, amount float64) float64 { return amount },
		Has:  strings.Contains,
	}
	value, err := expr.Run(tariff.program, facts)
	if err != nil {
		return 0, errors.New("video price could not be calculated")
	}
	amount, ok := value.(float64)
	if !ok || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, errors.New("duration is required to price this video")
	}
	return amount * SellMultiplier, nil
}

// PricingMetadata is the public price breakdown for models routed to this adapter.
func PricingMetadata(model string) (operation_setting.VideoTierPricingMetadata, float64, bool) {
	if model == "wan3.0-video-dynamic" {
		model = "wan3.0-video"
	}
	tariff, ok := cangyuanTariffs[model]
	if !ok || tariff.program == nil || tariff.OutOfStock {
		return operation_setting.VideoTierPricingMetadata{}, 0, false
	}
	tiers := tariff.Resolutions
	if len(tiers) == 0 {
		tiers = []string{tariff.DisplayTier}
	}
	metadata := operation_setting.VideoTierPricingMetadata{
		BillingUnit:                   operation_setting.VideoBillingUnitPerSuccessfulTask,
		Tiers:                         append([]string(nil), tiers...),
		IncludesReferenceVideoSeconds: tariff.InputSeconds,
		Prices:                        make(map[string]operation_setting.VideoTierPricePoint, len(tiers)),
	}
	if tariff.PerSecond {
		metadata.BillingUnit = operation_setting.VideoBillingUnitPerSecond
	}
	lowest := math.Inf(1)
	for _, tier := range tiers {
		price, err := tariff.evaluate(tier, 1, 0)
		if err != nil {
			return operation_setting.VideoTierPricingMetadata{}, 0, false
		}
		point := operation_setting.VideoTierPricePoint{Standard: price}
		if tariff.ReferenceTier {
			referencePrice, err := tariff.evaluate(tier, 1, 1)
			if err != nil {
				return operation_setting.VideoTierPricingMetadata{}, 0, false
			}
			point.WithReferenceVideo = &referencePrice
		}
		metadata.Prices[tier] = point
		lowest = math.Min(lowest, price)
	}
	return metadata, lowest, true
}
