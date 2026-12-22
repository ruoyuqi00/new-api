package service

import (
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cangyuanmusic"
)

const (
	groupProtocolOpenAI = "openai"
	groupProtocolClaude = "claude"
	groupProtocolGemini = "gemini"
	groupProtocolImage  = "image"
	groupProtocolVideo  = "video"
	groupProtocolOther  = "other"
)

var groupProtocolOrder = []string{
	groupProtocolOpenAI,
	groupProtocolClaude,
	groupProtocolGemini,
	groupProtocolImage,
	groupProtocolVideo,
}

type GroupProtocolMetadata struct {
	Protocols     []string `json:"protocols"`
	EndpointPaths []string `json:"endpoint_paths"`
	ModelFamilies []string `json:"model_families"`
}

var groupModelFamilyOrder = []string{"gpt", "claude", "gemini", "image", "video", "other"}

type groupProtocolAccumulator map[string]map[string]struct{}

func (a groupProtocolAccumulator) add(protocol string, endpointPath string) {
	if protocol == "" {
		return
	}
	if _, ok := a[protocol]; !ok {
		a[protocol] = make(map[string]struct{})
	}
	if endpointPath != "" {
		a[protocol][endpointPath] = struct{}{}
	}
}

func (a groupProtocolAccumulator) metadata() GroupProtocolMetadata {
	metadata := GroupProtocolMetadata{
		Protocols:     make([]string, 0, len(a)),
		EndpointPaths: make([]string, 0),
	}
	seenPaths := make(map[string]struct{})
	for _, protocol := range groupProtocolOrder {
		paths, ok := a[protocol]
		if !ok {
			continue
		}
		metadata.Protocols = append(metadata.Protocols, protocol)
		sortedPaths := make([]string, 0, len(paths))
		for path := range paths {
			sortedPaths = append(sortedPaths, path)
		}
		sort.Strings(sortedPaths)
		for _, path := range sortedPaths {
			if _, exists := seenPaths[path]; exists {
				continue
			}
			seenPaths[path] = struct{}{}
			metadata.EndpointPaths = append(metadata.EndpointPaths, path)
		}
	}
	if otherPaths, ok := a[groupProtocolOther]; ok {
		sortedPaths := make([]string, 0, len(otherPaths))
		for path := range otherPaths {
			sortedPaths = append(sortedPaths, path)
		}
		sort.Strings(sortedPaths)
		for _, path := range sortedPaths {
			if _, exists := seenPaths[path]; exists {
				continue
			}
			seenPaths[path] = struct{}{}
			metadata.EndpointPaths = append(metadata.EndpointPaths, path)
		}
	}
	return metadata
}

func BuildGroupProtocolMetadata(abilities []model.AbilityWithChannel) map[string]GroupProtocolMetadata {
	capabilitiesByGroup := make(map[string]groupProtocolAccumulator)
	familiesByGroup := make(map[string]map[string]bool)
	processedAdvancedChannels := make(map[string]map[int]struct{})
	for _, ability := range abilities {
		groupName := strings.TrimSpace(ability.Group)
		if groupName == "" {
			continue
		}
		if _, ok := capabilitiesByGroup[groupName]; !ok {
			capabilitiesByGroup[groupName] = make(groupProtocolAccumulator)
			familiesByGroup[groupName] = make(map[string]bool)
		}
		if groupName == cangyuanmusic.Group && cangyuanmusic.IsChannel(ability.ChannelType, ability.ChannelBaseURL) && cangyuanmusic.Supports(ability.Model) {
			familiesByGroup[groupName]["other"] = true
			capabilitiesByGroup[groupName].add(groupProtocolOther, "/v1/music")
			continue
		}
		familiesByGroup[groupName][groupModelFamily(ability.ChannelType, ability.Model)] = true
		if path := ability.NativeTokenCountPath(); path != "" {
			capabilitiesByGroup[groupName].add(groupProtocolForPath(path), path)
		}

		if ability.ChannelType == constant.ChannelTypeAdvancedCustom {
			if _, ok := processedAdvancedChannels[groupName]; !ok {
				processedAdvancedChannels[groupName] = make(map[int]struct{})
			}
			if _, processed := processedAdvancedChannels[groupName][ability.ChannelId]; processed {
				continue
			}
			processedAdvancedChannels[groupName][ability.ChannelId] = struct{}{}
			settings := dto.ChannelOtherSettings{}
			if common.UnmarshalJsonStr(ability.ChannelSettings, &settings) != nil || settings.AdvancedCustom == nil {
				continue
			}
			for _, route := range settings.AdvancedCustom.Routes {
				path := strings.TrimSpace(route.IncomingPath)
				protocol := groupProtocolForPath(path)
				if protocol == "" {
					protocol = groupProtocolOther
				}
				capabilitiesByGroup[groupName].add(protocol, path)
			}
			continue
		}
		if common.IsVideoGenerationModel(ability.ChannelType, ability.Model) {
			capabilitiesByGroup[groupName].add(groupProtocolVideo, "/v1/videos")
			continue
		}
		if isGroupProtocolImageModel(ability.Model) {
			capabilitiesByGroup[groupName].add(groupProtocolImage, "/v1/images/generations")
		}

		for _, endpointType := range common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model) {
			protocol := groupProtocolForEndpointType(endpointType)
			endpointPath := ""
			if info, ok := common.GetDefaultEndpointInfo(endpointType); ok {
				endpointPath = info.Path
			}
			capabilitiesByGroup[groupName].add(protocol, endpointPath)
		}
	}

	metadataByGroup := make(map[string]GroupProtocolMetadata, len(capabilitiesByGroup))
	for groupName, accumulator := range capabilitiesByGroup {
		metadata := accumulator.metadata()
		metadata.ModelFamilies = make([]string, 0)
		for _, family := range groupModelFamilyOrder {
			if familiesByGroup[groupName][family] {
				metadata.ModelFamilies = append(metadata.ModelFamilies, family)
			}
		}
		metadataByGroup[groupName] = metadata
	}
	return metadataByGroup
}

// Model families describe the offered models, independently of compatible API protocols.
func groupModelFamily(channelType int, modelName string) string {
	if common.IsVideoGenerationModel(channelType, modelName) {
		return groupProtocolVideo
	}
	if isGroupProtocolImageModel(modelName) {
		return groupProtocolImage
	}
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	// Provider-qualified names also occur in OpenRouter and custom channels.
	if pos := strings.LastIndex(modelName, "/"); pos >= 0 {
		modelName = modelName[pos+1:]
	}
	for _, prefix := range []string{"us.", "eu.", "apac.", "global."} {
		if strings.HasPrefix(modelName, prefix+"anthropic.claude") {
			modelName = strings.TrimPrefix(modelName, prefix)
			break
		}
	}
	switch {
	case strings.HasPrefix(modelName, "claude"), strings.HasPrefix(modelName, "anthropic.claude"):
		return groupProtocolClaude
	case strings.HasPrefix(modelName, "gemini-") && strings.Contains(modelName, "-image"):
		return groupProtocolImage
	case strings.HasPrefix(modelName, "gemini"):
		return groupProtocolGemini
	case strings.HasPrefix(modelName, "gpt-"), strings.HasPrefix(modelName, "chatgpt-"),
		strings.HasPrefix(modelName, "codex"), modelName == "o1", modelName == "o3", modelName == "o4",
		strings.HasPrefix(modelName, "o1-"), strings.HasPrefix(modelName, "o3-"), strings.HasPrefix(modelName, "o4-"):
		return "gpt"
	default:
		return groupProtocolOther
	}
}

func isGroupProtocolImageModel(modelName string) bool {
	if common.IsImageGenerationModel(modelName) {
		return true
	}

	modelName = strings.ToLower(strings.TrimSpace(modelName))
	return strings.Contains(modelName, "grok-imagine-image") ||
		strings.Contains(modelName, "jimeng_high_aes_general") ||
		strings.Contains(modelName, "seedream")
}

func MergeGroupProtocolMetadata(groupNames []string, metadataByGroup map[string]GroupProtocolMetadata) GroupProtocolMetadata {
	merged := make(groupProtocolAccumulator)
	families := make(map[string]bool)
	for _, groupName := range groupNames {
		metadata, ok := metadataByGroup[groupName]
		if !ok {
			continue
		}
		for _, path := range metadata.EndpointPaths {
			protocol := groupProtocolForPath(path)
			if protocol == "" {
				protocol = groupProtocolOther
			}
			merged.add(protocol, path)
		}
		for _, protocol := range metadata.Protocols {
			merged.add(protocol, "")
		}
		for _, family := range metadata.ModelFamilies {
			families[family] = true
		}
	}
	metadata := merged.metadata()
	metadata.ModelFamilies = make([]string, 0)
	for _, family := range groupModelFamilyOrder {
		if families[family] {
			metadata.ModelFamilies = append(metadata.ModelFamilies, family)
		}
	}
	return metadata
}

func groupProtocolForEndpointType(endpointType constant.EndpointType) string {
	switch endpointType {
	case constant.EndpointTypeAnthropic:
		return groupProtocolClaude
	case constant.EndpointTypeGemini:
		return groupProtocolGemini
	case constant.EndpointTypeImageGeneration:
		return groupProtocolImage
	case constant.EndpointTypeOpenAIVideo:
		return groupProtocolVideo
	case constant.EndpointTypeOpenAI,
		constant.EndpointTypeOpenAIResponse,
		constant.EndpointTypeOpenAIResponseCompact,
		constant.EndpointTypeJinaRerank,
		constant.EndpointTypeEmbeddings:
		return groupProtocolOpenAI
	default:
		return ""
	}
}

func groupProtocolForPath(path string) string {
	path = strings.ToLower(strings.TrimSpace(path))
	switch {
	case path == "/v1/messages", path == "/v1/messages/count_tokens":
		return groupProtocolClaude
	case isGeminiModelPath(path, ":generatecontent"),
		isGeminiModelPath(path, ":streamgeneratecontent"),
		isGeminiModelPath(path, ":embedcontent"),
		isGeminiModelPath(path, ":batchembedcontents"),
		isGeminiModelPath(path, ":counttokens"):
		return groupProtocolGemini
	case strings.HasPrefix(path, "/v1/images/"):
		return groupProtocolImage
	case path == "/v1/videos",
		path == "/v1/videos/generations",
		strings.HasPrefix(path, "/v1/videos/"):
		return groupProtocolVideo
	case path == "/v1/chat/completions",
		path == "/v1/completions",
		path == "/v1/responses",
		path == "/v1/responses/compact",
		path == "/v1/responses/input_tokens",
		path == "/v1/embeddings",
		path == "/v1/rerank",
		path == "/v1/audio/speech",
		path == "/v1/audio/transcriptions",
		path == "/v1/audio/translations",
		path == "/v1/realtime":
		return groupProtocolOpenAI
	default:
		return ""
	}
}

func isGeminiModelPath(path string, suffix string) bool {
	return (strings.HasPrefix(path, "/v1beta/models/") || strings.HasPrefix(path, "/v1/models/")) &&
		strings.HasSuffix(path, suffix)
}
