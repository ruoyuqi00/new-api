package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
)

const (
	YucoreMediaKindImage = "image"
	YucoreMediaKindVideo = "video"
)

type YucoreMediaCatalog struct {
	DefaultGroup string                    `json:"default_group"`
	Groups       []YucoreMediaCatalogGroup `json:"groups"`
}

type YucoreMediaCatalogGroup struct {
	Id          string                    `json:"id"`
	Description string                    `json:"description"`
	Ratio       float64                   `json:"ratio"`
	Models      []YucoreMediaCatalogModel `json:"models"`
}

type YucoreMediaCatalogPricing struct {
	Unit     string  `json:"unit,omitempty"`
	Amount   float64 `json:"amount,omitempty"`
	Currency string  `json:"currency,omitempty"`
	Display  string  `json:"display,omitempty"`
}

type YucoreMediaCatalogInputLimits struct {
	MaxPromptChars                   int `json:"max_prompt_chars,omitempty"`
	MaxReferenceImages               int `json:"max_reference_images,omitempty"`
	MaxReferenceVideos               int `json:"max_reference_videos,omitempty"`
	MaxReferenceAudios               int `json:"max_reference_audios,omitempty"`
	MaxReferences                    int `json:"max_references,omitempty"`
	MinReferenceVideoDurationMS      int `json:"min_reference_video_duration_ms,omitempty"`
	MaxReferenceVideoDurationMS      int `json:"max_reference_video_duration_ms,omitempty"`
	MaxTotalReferenceVideoDurationMS int `json:"max_total_reference_video_duration_ms,omitempty"`
	MaxReferenceAudioDurationMS      int `json:"max_reference_audio_duration_ms,omitempty"`
	MaxTotalReferenceAudioDurationMS int `json:"max_total_reference_audio_duration_ms,omitempty"`
	MaxImagesWithVideo               int `json:"max_images_with_video,omitempty"`
	MaxFileSizeMB                    int `json:"max_file_size_mb,omitempty"`
}

type YucoreMediaCatalogModel struct {
	Id                               string                        `json:"id"`
	Name                             string                        `json:"name"`
	Description                      string                        `json:"description,omitempty"`
	Kind                             string                        `json:"kind"`
	Modes                            []string                      `json:"modes"`
	Sizes                            []string                      `json:"sizes,omitempty"`
	AspectRatios                     []string                      `json:"aspect_ratios,omitempty"`
	Qualities                        []string                      `json:"qualities,omitempty"`
	Formats                          []string                      `json:"formats,omitempty"`
	Counts                           []int                         `json:"counts,omitempty"`
	MaxCount                         int                           `json:"max_count,omitempty"`
	Durations                        []int                         `json:"durations,omitempty"`
	Resolutions                      []string                      `json:"resolutions,omitempty"`
	ReferenceModes                   []string                      `json:"reference_modes,omitempty"`
	RequiredReferenceKinds           []string                      `json:"required_reference_kinds,omitempty"`
	DisallowGeneratedAudioWithFrames bool                          `json:"disallow_generated_audio_with_frames,omitempty"`
	RequirePrimaryImageForMedia      bool                          `json:"require_primary_image_for_media,omitempty"`
	SupportsAudio                    bool                          `json:"supports_audio"`
	SupportsSeed                     bool                          `json:"supports_seed"`
	SupportsCustomDimensions         bool                          `json:"supports_custom_dimensions,omitempty"`
	InputLimits                      YucoreMediaCatalogInputLimits `json:"input_limits"`
	Pricing                          YucoreMediaCatalogPricing     `json:"pricing"`
	Async                            bool                          `json:"async"`
	capability                       *model.YucoreMediaModelCapability
}

func cloneYucoreMediaCapability(capability model.YucoreMediaModelCapability) model.YucoreMediaModelCapability {
	capability.Durations = append([]int(nil), capability.Durations...)
	capability.Resolutions = append([]string(nil), capability.Resolutions...)
	capability.AspectRatios = append([]string(nil), capability.AspectRatios...)
	capability.ReferenceModes = append([]string(nil), capability.ReferenceModes...)
	capability.RequiredReferenceKinds = append([]string(nil), capability.RequiredReferenceKinds...)
	capability.AllowedParameters = append([]string(nil), capability.AllowedParameters...)
	capability.TerminalSuccessStates = append([]string(nil), capability.TerminalSuccessStates...)
	capability.TerminalFailureStates = append([]string(nil), capability.TerminalFailureStates...)
	capability.Notes = append([]string(nil), capability.Notes...)
	return capability
}

func yucoreMediaCapabilityForModel(capabilities map[string]model.YucoreMediaModelCapability, modelID string) (model.YucoreMediaModelCapability, bool) {
	modelID = strings.TrimSpace(modelID)
	if capability, ok := capabilities[modelID]; ok {
		return capability, true
	}
	for configuredModel, capability := range capabilities {
		if strings.EqualFold(strings.TrimSpace(configuredModel), modelID) {
			return capability, true
		}
	}
	return model.YucoreMediaModelCapability{}, false
}

func yucoreMediaCapabilityAllows(capability model.YucoreMediaModelCapability, parameter string) bool {
	for _, allowed := range capability.AllowedParameters {
		if strings.EqualFold(strings.TrimSpace(allowed), parameter) {
			return true
		}
	}
	return false
}

func yucoreMediaKindsForAbility(ability model.AbilityWithChannel, capability model.YucoreMediaModelCapability, configured bool) []string {
	kinds := make([]string, 0, 2)
	for _, endpointType := range common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model) {
		switch endpointType {
		case constant.EndpointTypeImageGeneration:
			kinds = append(kinds, YucoreMediaKindImage)
		case constant.EndpointTypeOpenAIVideo:
			kinds = append(kinds, YucoreMediaKindVideo)
		}
	}

	transport := strings.ToLower(strings.TrimSpace(capability.Transport))
	if configured && (transport == "sync-image" || strings.Contains(strings.ToLower(capability.CreatePath), "/images")) {
		kinds = append(kinds, YucoreMediaKindImage)
	}
	if configured && (strings.Contains(transport, "video") || strings.Contains(strings.ToLower(capability.CreatePath), "/videos")) {
		kinds = append(kinds, YucoreMediaKindVideo)
	}

	lowerModelID := strings.ToLower(strings.TrimSpace(ability.Model))
	if len(kinds) == 0 && (strings.Contains(lowerModelID, "image") || strings.Contains(lowerModelID, "imagen") || strings.Contains(lowerModelID, "banana") || strings.Contains(lowerModelID, "firefly")) {
		kinds = append(kinds, YucoreMediaKindImage)
	}
	if len(kinds) == 0 && (strings.Contains(lowerModelID, "video") || strings.HasPrefix(lowerModelID, "veo-") || strings.Contains(lowerModelID, "seedance") || strings.HasPrefix(lowerModelID, "sora-")) {
		kinds = append(kinds, YucoreMediaKindVideo)
	}

	seen := make(map[string]struct{}, len(kinds))
	unique := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		if _, ok := seen[kind]; ok {
			continue
		}
		seen[kind] = struct{}{}
		unique = append(unique, kind)
	}
	return unique
}

func buildYucoreMediaCatalogModel(modelID string, kind string, capability model.YucoreMediaModelCapability, configured bool, groupRatio float64) YucoreMediaCatalogModel {
	capabilitySnapshot := cloneYucoreMediaCapability(capability)
	item := YucoreMediaCatalogModel{
		Id:         modelID,
		Name:       modelID,
		Kind:       kind,
		capability: &capabilitySnapshot,
		InputLimits: YucoreMediaCatalogInputLimits{
			MaxPromptChars: 4000,
			MaxFileSizeMB:  25,
		},
	}
	item.MaxCount = model.YucoreMediaConfiguredCount(kind)
	if configured {
		item.Durations = append([]int(nil), capability.Durations...)
		item.Resolutions = append([]string(nil), capability.Resolutions...)
		if kind == YucoreMediaKindImage {
			item.Resolutions = yucoreMediaImageResolutionOptions(item.Resolutions)
		}
		item.AspectRatios = append([]string(nil), capability.AspectRatios...)
		item.ReferenceModes = append([]string(nil), capability.ReferenceModes...)
		item.RequiredReferenceKinds = append([]string(nil), capability.RequiredReferenceKinds...)
		item.DisallowGeneratedAudioWithFrames = capability.DisallowGeneratedAudioWithFrames
		item.RequirePrimaryImageForMedia = capability.RequirePrimaryImageForMedia
		item.SupportsAudio = capability.SupportsAudio
		item.SupportsSeed = capability.SupportsSeed
		item.SupportsCustomDimensions = kind == YucoreMediaKindImage && capability.SupportsCustomDimensions
		item.InputLimits.MaxReferenceImages = capability.ReferenceLimits.Images
		item.InputLimits.MaxReferenceVideos = capability.ReferenceLimits.Videos
		item.InputLimits.MaxReferenceAudios = capability.ReferenceLimits.Audios
		item.InputLimits.MaxReferences = capability.ReferenceLimits.Total
		item.InputLimits.MaxReferenceVideoDurationMS = capability.ReferenceLimits.MaxVideoDurationMS
		item.InputLimits.MinReferenceVideoDurationMS = capability.ReferenceLimits.MinVideoDurationMS
		item.InputLimits.MaxTotalReferenceVideoDurationMS = capability.ReferenceLimits.MaxTotalVideoDurationMS
		item.InputLimits.MaxReferenceAudioDurationMS = capability.ReferenceLimits.MaxAudioDurationMS
		item.InputLimits.MaxTotalReferenceAudioDurationMS = capability.ReferenceLimits.MaxTotalAudioDurationMS
		item.InputLimits.MaxImagesWithVideo = capability.ReferenceLimits.MaxImagesWithVideo
	}
	if kind == YucoreMediaKindVideo {
		item.Sizes = append([]string(nil), capability.Resolutions...)
		item.Modes = []string{"text-to-video"}
		item.Async = true
		item.InputLimits.MaxPromptChars = 2000
		if configured && (yucoreMediaCapabilityAllows(capability, "image") || yucoreMediaCapabilityAllows(capability, "image_url") || yucoreMediaCapabilityAllows(capability, "image_urls") || yucoreMediaCapabilityAllows(capability, "images")) {
			item.Modes = append(item.Modes, "image-to-video")
			if item.InputLimits.MaxReferenceImages <= 0 {
				item.InputLimits.MaxReferenceImages = capability.MaxReferenceImages
				if item.InputLimits.MaxReferenceImages <= 0 {
					item.InputLimits.MaxReferenceImages = 1
				}
			}
		}
		if configured && len(item.Durations) == 0 && capability.FixedDurationSeconds > 0 {
			item.Durations = []int{capability.FixedDurationSeconds}
		}
	} else {
		item.Modes = []string{"text-to-image"}
		if configured {
			item.Sizes = append([]string(nil), item.Resolutions...)
		}
		item.Counts = []int{1, 2, 4, 8, 10}
		if configured && strings.TrimSpace(capability.EditPath) != "" {
			item.Modes = append(item.Modes, "image-to-image")
			if item.InputLimits.MaxReferenceImages <= 0 {
				item.InputLimits.MaxReferenceImages = capability.MaxReferenceImages
				if item.InputLimits.MaxReferenceImages <= 0 {
					item.InputLimits.MaxReferenceImages = 16
				}
			}
		}
	}

	pricingUnit := strings.ToLower(strings.TrimSpace(capability.PricingUnit))
	explicitPricingUnit := pricingUnit != ""
	isGrokImagine := strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelID)), "grok-imagine-")
	if !explicitPricingUnit {
		pricingUnit = "per_call"
		if kind == YucoreMediaKindVideo && !constant.TaskPricePatchApplies(modelID) {
			pricingUnit = "per_second"
		}
	}
	if isGrokImagine && kind == YucoreMediaKindImage && pricingUnit == model.YucoreMediaPricingPerCall {
		pricingUnit = "per_asset"
	}
	if price, ok := ratio_setting.GetModelPrice(modelID, false); ok {
		if !isGrokImagine {
			price *= groupRatio
			item.Pricing = YucoreMediaCatalogPricing{
				Unit:     pricingUnit,
				Amount:   price,
				Currency: "CNY",
				Display:  fmt.Sprintf("CNY %g", price),
			}
			return item
		}
		priceDecimal := decimal.NewFromFloat(price).Mul(decimal.NewFromFloat(groupRatio))
		price, _ = priceDecimal.Float64()
		unitLabel := "/request"
		switch pricingUnit {
		case "per_asset":
			unitLabel = "/image"
		case "per_second", "per_base_seconds":
			unitLabel = "/second"
		}
		item.Pricing = YucoreMediaCatalogPricing{
			Unit:     pricingUnit,
			Amount:   price,
			Currency: "USD",
			Display:  fmt.Sprintf("$%s%s", priceDecimal.String(), unitLabel),
		}
	} else if configured && explicitPricingUnit {
		item.Pricing.Unit = pricingUnit
	}
	return item
}

func yucoreMediaCatalogGroupOrder(usableGroups map[string]string, preferredGroup string) []string {
	ordered := make([]string, 0, len(usableGroups))
	seen := make(map[string]struct{}, len(usableGroups))
	appendGroup := func(group string) {
		group = strings.TrimSpace(group)
		if group == "" {
			return
		}
		if _, usable := usableGroups[group]; !usable {
			return
		}
		if _, exists := seen[group]; exists {
			return
		}
		seen[group] = struct{}{}
		ordered = append(ordered, group)
	}
	appendGroup(preferredGroup)
	appendGroup("auto")
	rest := make([]string, 0, len(usableGroups))
	for group := range usableGroups {
		if _, exists := seen[group]; !exists {
			rest = append(rest, group)
		}
	}
	sort.Strings(rest)
	for _, group := range rest {
		appendGroup(group)
	}
	return ordered
}

func BuildYucoreMediaCatalog(userID int) (*YucoreMediaCatalog, error) {
	user, err := model.GetUserCache(userID)
	if err != nil {
		return nil, err
	}
	usableGroups := GetUserUsableGroups(user.Group)
	preferredGroup, capabilities := model.GetYucoreMediaCatalogSettings()
	catalog := &YucoreMediaCatalog{Groups: make([]YucoreMediaCatalogGroup, 0)}

	for _, groupID := range yucoreMediaCatalogGroupOrder(usableGroups, preferredGroup) {
		routeGroups := []string{groupID}
		if groupID == "auto" {
			routeGroups = GetUserAutoGroup(user.Group)
		}
		abilities, err := model.GetActiveAbilitiesForGroups(routeGroups)
		if err != nil {
			return nil, err
		}
		groupRatio := GetUserGroupRatioForUser(user.Id, user.Group, groupID)
		models := make([]YucoreMediaCatalogModel, 0)
		seenModels := make(map[string]struct{})
		for _, ability := range abilities {
			modelID := strings.TrimSpace(ability.Model)
			if modelID == "" {
				continue
			}
			ability.Model = modelID
			capability, configured := yucoreMediaCapabilityForModel(capabilities, modelID)
			if configured && strings.EqualFold(strings.TrimSpace(capability.Availability), model.YucoreMediaAvailabilityProbe) {
				continue
			}
			for _, kind := range yucoreMediaKindsForAbility(ability, capability, configured) {
				key := strings.ToLower(modelID) + "\x00" + kind
				if _, exists := seenModels[key]; exists {
					continue
				}
				seenModels[key] = struct{}{}
				models = append(models, buildYucoreMediaCatalogModel(modelID, kind, capability, configured, groupRatio))
			}
		}
		if len(models) == 0 {
			continue
		}
		sort.SliceStable(models, func(i, j int) bool {
			if models[i].Id == models[j].Id {
				return models[i].Kind < models[j].Kind
			}
			return models[i].Id < models[j].Id
		})
		catalog.Groups = append(catalog.Groups, YucoreMediaCatalogGroup{
			Id:          groupID,
			Description: usableGroups[groupID],
			Ratio:       groupRatio,
			Models:      models,
		})
	}
	if len(catalog.Groups) > 0 {
		catalog.DefaultGroup = catalog.Groups[0].Id
	}
	return catalog, nil
}

func ResolveYucoreMediaSelection(userID int, group string, modelID string, kind string) (string, YucoreMediaCatalogModel, error) {
	catalog, err := BuildYucoreMediaCatalog(userID)
	if err != nil {
		return "", YucoreMediaCatalogModel{}, err
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = catalog.DefaultGroup
	}
	modelID = strings.TrimSpace(modelID)
	kind = strings.ToLower(strings.TrimSpace(kind))
	for _, catalogGroup := range catalog.Groups {
		if catalogGroup.Id != group {
			continue
		}
		for _, catalogModel := range catalogGroup.Models {
			if (modelID == "" || catalogModel.Id == modelID) && catalogModel.Kind == kind {
				return group, catalogModel, nil
			}
		}
		return "", YucoreMediaCatalogModel{}, fmt.Errorf("model %s is not available for %s generation in group %s", modelID, kind, group)
	}
	if group == "" {
		return "", YucoreMediaCatalogModel{}, errors.New("no image or video models are available")
	}
	return "", YucoreMediaCatalogModel{}, fmt.Errorf("group %s is not available for media generation", group)
}

func ValidateYucoreMediaRequest(selected YucoreMediaCatalogModel, mode string, count int, referenceCount int) (string, int, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" && len(selected.Modes) > 0 {
		mode = selected.Modes[0]
	}
	modeAllowed := false
	for _, allowedMode := range selected.Modes {
		if mode == allowedMode {
			modeAllowed = true
			break
		}
	}
	if !modeAllowed {
		return "", 0, fmt.Errorf("model %s does not support mode %s", selected.Id, mode)
	}

	if count <= 0 {
		count = 1
	}
	countAllowed := len(selected.Counts) == 0 && count == 1
	if selected.Kind == YucoreMediaKindImage && selected.MaxCount != 0 {
		countAllowed = selected.MaxCount < 0 || count <= selected.MaxCount
	}
	if selected.Kind == YucoreMediaKindVideo && selected.MaxCount != 0 {
		countAllowed = selected.MaxCount < 0 || count <= selected.MaxCount
	}
	for _, allowedCount := range selected.Counts {
		if count == allowedCount {
			countAllowed = true
			break
		}
	}
	if !countAllowed {
		return "", 0, fmt.Errorf("model %s does not support count %d", selected.Id, count)
	}

	if referenceCount > selected.InputLimits.MaxReferenceImages {
		return "", 0, fmt.Errorf("model %s supports at most %d reference image(s)", selected.Id, selected.InputLimits.MaxReferenceImages)
	}
	return mode, count, nil
}
