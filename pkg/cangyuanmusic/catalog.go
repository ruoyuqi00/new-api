package cangyuanmusic

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
)

const (
	Group          = "MUSIC"
	SellMultiplier = 1.2
)

//go:embed catalog.json
var catalogJSON []byte

var catalog map[string]*Spec

func init() {
	if err := common.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(err)
	}
}

type Parameter struct {
	Type      string   `json:"type"`
	Required  bool     `json:"required,omitempty"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	MinLength int      `json:"minLength,omitempty"`
	MaxLength int      `json:"maxLength,omitempty"`
	Default   any      `json:"default,omitempty"`
	Options   []string `json:"options,omitempty"`
}

type Tier struct {
	Seconds string  `json:"seconds"`
	Format  string  `json:"format,omitempty"`
	Amount  float64 `json:"amount"`
	Base    string  `json:"base,omitempty"`
}

type Spec struct {
	Description string               `json:"description"`
	Unit        string               `json:"unit"`
	Base        string               `json:"base,omitempty"`
	Amount      float64              `json:"amount"`
	Tiers       []Tier               `json:"tiers,omitempty"`
	Parameters  map[string]Parameter `json:"parameters"`
	Example     map[string]any       `json:"example"`
}

func Supports(model string) bool { return catalog[model] != nil }

func IsChannel(channelType int, baseURL string) bool {
	parsed, err := url.Parse(baseURL)
	if channelType != constant.ChannelTypeOpenAI || err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "direct-api.cangyuansuanli.cn", "ai.cangyuansuanli.cn":
		return true
	}
	return false
}

func sell(base string) float64 {
	value, err := strconv.ParseFloat(base, 64)
	if err != nil || value <= 0 {
		return 0
	}
	return math.Round(value*SellMultiplier*1e8) / 1e8
}

func Metadata(model string) (*Spec, bool) {
	spec := catalog[model]
	if spec == nil {
		return nil, false
	}
	output := *spec
	output.Base = ""
	output.Amount = sell(spec.Base)
	output.Tiers = make([]Tier, 0, len(spec.Tiers))
	for _, tier := range spec.Tiers {
		tier.Amount = sell(tier.Base)
		tier.Base = ""
		output.Tiers = append(output.Tiers, tier)
	}
	return &output, true
}

type Quote struct {
	Unit      string                     `json:"unit"`
	UnitPrice float64                    `json:"unit_price"`
	Quantity  float64                    `json:"quantity"`
	Amount    float64                    `json:"amount"`
	Params    map[string]json.RawMessage `json:"-"`
	Wait      bool                       `json:"-"`
}

func Prepare(model string, body []byte) (Quote, error) {
	spec := catalog[model]
	if spec == nil {
		return Quote{}, fmt.Errorf("music model is unavailable")
	}
	var fields map[string]json.RawMessage
	if err := common.Unmarshal(body, &fields); err != nil || fields == nil {
		return Quote{}, fmt.Errorf("expected a JSON object")
	}
	q := Quote{Unit: spec.Unit, UnitPrice: sell(spec.Base), Quantity: 1, Params: fields}
	for key, field := range fields {
		if key == "model" {
			continue
		}
		if key == "async" {
			var async *bool
			if common.Unmarshal(field, &async) != nil || async == nil {
				return Quote{}, fmt.Errorf("async must be a boolean")
			}
			q.Wait = !*async
			continue
		}
		if _, ok := spec.Parameters[key]; !ok {
			return Quote{}, fmt.Errorf("unsupported music parameter: %s", key)
		}
	}
	for key, rule := range spec.Parameters {
		raw, exists := fields[key]
		if !exists {
			if rule.Required {
				return Quote{}, fmt.Errorf("%s is required", key)
			}
			continue
		}
		if string(raw) == "null" {
			return Quote{}, fmt.Errorf("%s may not be null", key)
		}
		switch rule.Type {
		case "boolean":
			var value bool
			if common.Unmarshal(raw, &value) != nil {
				return Quote{}, fmt.Errorf("%s must be a boolean", key)
			}
		case "audio":
			if _, err := audioReferences(raw); err != nil {
				return Quote{}, err
			}
		case "number":
			var n float64
			if key == "sample_rate" {
				n, _ = strconv.ParseFloat(rawText(raw), 64)
			} else if common.Unmarshal(raw, &n) != nil {
				return Quote{}, fmt.Errorf("%s must be a number", key)
			}
			if math.IsNaN(n) || math.IsInf(n, 0) || (rule.Min != nil && n < *rule.Min) || (rule.Max != nil && n > *rule.Max) || ((key == "n" || key == "seed" || key == "bpm") && math.Trunc(n) != n) {
				return Quote{}, fmt.Errorf("%s is outside the supported range", key)
			}
			if key == "duration_minutes" {
				q.Quantity = n
			}
		case "choice":
			duration, err := strconv.ParseFloat(rawText(raw), 64)
			if err != nil || math.IsInf(duration, 0) || math.IsNaN(duration) {
				return Quote{}, fmt.Errorf("invalid duration")
			}
			fields[key], _ = common.Marshal(strconv.FormatFloat(duration, 'f', -1, 64))
		default:
			var text string
			if common.Unmarshal(raw, &text) != nil {
				return Quote{}, fmt.Errorf("%s must be a string", key)
			}
			length := utf8.RuneCountInString(text)
			if (rule.Required && strings.TrimSpace(text) == "") || length < rule.MinLength || (rule.MaxLength > 0 && length > rule.MaxLength) {
				return Quote{}, fmt.Errorf("%s is outside the supported length", key)
			}
		}
		if len(rule.Options) != 0 {
			value := rawText(fields[key])
			found := false
			for _, option := range rule.Options {
				if value == option {
					found = true
					break
				}
			}
			if !found {
				return Quote{}, fmt.Errorf("%s is not a supported option", key)
			}
		}
	}
	if strings.HasPrefix(model, "suno-v6") {
		if err := validateSuno(model, fields); err != nil {
			return Quote{}, err
		}
	} else if spec.Unit == "input_minute" {
		refs, _ := audioReferences(fields["audio_url"])
		if len(refs) != 1 || !validReferenceURL(refs[0], false) {
			return Quote{}, fmt.Errorf("audio_url must contain one public HTTP(S) URL")
		}
		fields["audio_url"], _ = common.Marshal(refs[0])
	}
	if spec.Unit == "duration_tier" {
		duration := rawText(fields["duration"])
		if duration == "" {
			duration, _ = spec.Parameters["duration"].Default.(string)
		}
		format := rawText(fields["output_format"])
		if format == "" {
			format = "mp3"
		}
		for _, tier := range spec.Tiers {
			if tier.Seconds == duration && (tier.Format == "" || tier.Format == format) {
				q.UnitPrice = sell(tier.Base)
				break
			}
		}
		fields["duration"], _ = common.Marshal(duration)
		fields["output_format"], _ = common.Marshal(format)
	}
	q.Amount = q.UnitPrice * q.Quantity
	if q.Amount <= 0 || math.IsInf(q.Amount, 0) {
		return Quote{}, fmt.Errorf("music price is unavailable")
	}
	fields["model"], _ = common.Marshal(model)
	// Resolve the upstream identity quickly and perform any synchronous wait locally.
	fields["async"] = json.RawMessage("true")
	return q, nil
}

func rawText(raw json.RawMessage) string {
	var s string
	if common.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func audioReferences(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var single string
	if common.Unmarshal(raw, &single) == nil && single != "" {
		return []string{single}, nil
	}
	var list []string
	if common.Unmarshal(raw, &list) == nil && len(list) > 0 {
		return list, nil
	}
	return nil, fmt.Errorf("audio_url must contain an audio URL or a list of audio URLs")
}

func validReferenceURL(value string, allowData bool) bool {
	if allowData {
		if header, payload, ok := strings.Cut(value, ","); ok {
			switch header {
			case "data:audio/mp3;base64", "data:audio/mpeg;base64", "data:audio/wav;base64", "data:audio/x-wav;base64":
				return len(payload) > 0 && len(payload) <= (10<<20+2)/3*4
			}
		}
	}
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" && parsed.User == nil
}

func validateSuno(model string, fields map[string]json.RawMessage) error {
	mode := rawText(fields["task_type"])
	lyrics := strings.TrimSpace(rawText(fields["lyrics"])) != ""
	instrumental := string(fields["instrumental"]) == "true"
	preview := string(fields["suno_preview"]) == "true"
	refs, _ := audioReferences(fields["audio_url"])
	expectedMin, expectedMax := 0, 0
	switch mode {
	case "upload_cover", "upload_extend":
		expectedMin, expectedMax = 1, 1
	case "reference_to_music":
		expectedMin, expectedMax = 1, 4
	case "lyrics_to_music":
		if !lyrics || instrumental {
			return fmt.Errorf("lyrics_to_music requires lyrics and instrumental=false")
		}
	}
	if len(refs) < expectedMin || len(refs) > expectedMax {
		return fmt.Errorf("audio_url count does not match task_type")
	}
	for _, reference := range refs {
		if !validReferenceURL(reference, true) {
			return fmt.Errorf("invalid audio_url reference")
		}
	}
	if mode == "upload_extend" && (len(fields["continue_at"]) == 0 || (model == "suno-v6-wild" && !preview)) {
		return fmt.Errorf("upload_extend requires continue_at and Suno Wild also requires suno_preview=true")
	}
	if len(fields["negative_tags"]) > 0 && (!lyrics || instrumental) {
		return fmt.Errorf("negative_tags requires custom lyrics and instrumental=false")
	}
	if preview && !lyrics && !instrumental {
		return fmt.Errorf("suno_preview requires lyrics or instrumental=true")
	}
	for _, field := range []string{"duration", "vocal_gender", "style_weight", "weirdness_constraint", "variety"} {
		if len(fields[field]) > 0 && !preview {
			return fmt.Errorf("%s requires suno_preview=true", field)
		}
	}
	if len(fields["vocal_gender"]) > 0 && !lyrics {
		return fmt.Errorf("vocal_gender requires custom lyrics")
	}
	return nil
}
