package dto

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"math"
	"net/url"
	"slices"
	"strings"
)

type ChannelSettings struct {
	ForceFormat                      bool     `json:"force_format,omitempty"`
	ThinkingToContent                bool     `json:"thinking_to_content,omitempty"`
	Proxy                            string   `json:"proxy"`
	PassThroughBodyEnabled           bool     `json:"pass_through_body_enabled,omitempty"`
	ResponsesWebSocketEnabled        *bool    `json:"responses_websocket_enabled,omitempty"`
	SystemPrompt                     string   `json:"system_prompt,omitempty"`
	SystemPromptOverride             bool     `json:"system_prompt_override,omitempty"`
	ClaudeCacheTokenMultiplier       *float64 `json:"claude_cache_token_multiplier,omitempty"`
	ClaudeInputOutputTokenMultiplier *float64 `json:"claude_input_output_token_multiplier,omitempty"`
}

func (s ChannelSettings) ValidateClaudeCacheTokenMultiplier() error {
	if s.ClaudeCacheTokenMultiplier == nil {
		return nil
	}
	multiplier := *s.ClaudeCacheTokenMultiplier
	if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) || multiplier <= 0 || multiplier > 100 {
		return fmt.Errorf("claude_cache_token_multiplier must be a finite number greater than 0 and at most 100")
	}
	return nil
}

func (s ChannelSettings) GetClaudeCacheTokenMultiplier() float64 {
	if s.ClaudeCacheTokenMultiplier == nil || s.ValidateClaudeCacheTokenMultiplier() != nil {
		return 1
	}
	return *s.ClaudeCacheTokenMultiplier
}

func (s ChannelSettings) ValidateClaudeInputOutputTokenMultiplier() error {
	if s.ClaudeInputOutputTokenMultiplier == nil {
		return nil
	}
	multiplier := *s.ClaudeInputOutputTokenMultiplier
	if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) || multiplier <= 0 || multiplier > 100 {
		return fmt.Errorf("claude_input_output_token_multiplier must be a finite number greater than 0 and at most 100")
	}
	return nil
}

func (s ChannelSettings) GetClaudeInputOutputTokenMultiplier() float64 {
	if s.ClaudeInputOutputTokenMultiplier == nil || s.ValidateClaudeInputOutputTokenMultiplier() != nil {
		return 1
	}
	return *s.ClaudeInputOutputTokenMultiplier
}

type VertexKeyType string

const (
	VertexKeyTypeJSON   VertexKeyType = "json"
	VertexKeyTypeAPIKey VertexKeyType = "api_key"
)

type AwsKeyType string

const (
	AwsKeyTypeAKSK   AwsKeyType = "ak_sk" // 默认
	AwsKeyTypeApiKey AwsKeyType = "api_key"
)

type ChannelOtherSettings struct {
	NativeTokenCountEnabled               *bool                           `json:"native_token_count_enabled,omitempty"`
	GeminiResponsesStrictTools            *bool                           `json:"gemini_responses_strict_tools,omitempty"`
	GeminiInteractionsEnabled             *bool                           `json:"gemini_interactions_enabled,omitempty"`
	GeminiGoogleSearch                    bool                            `json:"gemini_google_search,omitempty"`
	GeminiGoogleMaps                      bool                            `json:"gemini_google_maps,omitempty"`
	GeminiFileSearchStores                []string                        `json:"gemini_file_search_stores,omitempty"`
	ClaudeHostedTools                     []string                        `json:"claude_hosted_tools,omitempty"`
	ResponsesHostedTools                  []string                        `json:"responses_hosted_tools,omitempty"`
	ResponsesHostedToolModels             map[string][]string             `json:"responses_hosted_tool_models,omitempty"`
	ResponsesFileSearchStoreIDs           []string                        `json:"responses_file_search_store_ids,omitempty"`
	AzureResponsesVersion                 string                          `json:"azure_responses_version,omitempty"`
	VertexKeyType                         VertexKeyType                   `json:"vertex_key_type,omitempty"` // "json" or "api_key"
	OpenRouterEnterprise                  *bool                           `json:"openrouter_enterprise,omitempty"`
	ClaudeBetaQuery                       bool                            `json:"claude_beta_query,omitempty"`               // Claude 渠道是否强制追加 ?beta=true
	AllowServiceTier                      bool                            `json:"allow_service_tier,omitempty"`              // 是否允许 service_tier 透传（默认过滤以避免额外计费）
	AllowInferenceGeo                     bool                            `json:"allow_inference_geo,omitempty"`             // 是否允许 inference_geo 透传（仅 Claude，默认过滤以满足数据驻留合规
	AllowSpeed                            bool                            `json:"allow_speed,omitempty"`                     // 是否允许 speed 透传（仅 Claude，默认过滤以避免意外切换推理速度模式）
	AllowSafetyIdentifier                 bool                            `json:"allow_safety_identifier,omitempty"`         // 是否允许 safety_identifier 透传（默认过滤以保护用户隐私）
	DisableStore                          bool                            `json:"disable_store,omitempty"`                   // 是否禁用 store 透传（默认允许透传，禁用后可能导致 Codex 无法使用）
	AllowIncludeObfuscation               bool                            `json:"allow_include_obfuscation,omitempty"`       // 是否允许 stream_options.include_obfuscation 透传（默认过滤以避免关闭流混淆保护）
	IgnoreClientMaxOutputTokens           bool                            `json:"ignore_client_max_output_tokens,omitempty"` // 是否忽略客户端 max_output_tokens，避免推理预算过早耗尽
	DisableTaskPollingSleep               bool                            `json:"disable_task_polling_sleep,omitempty"`      // 是否跳过异步任务轮询间隔
	AwsKeyType                            AwsKeyType                      `json:"aws_key_type,omitempty"`
	UpstreamModelUpdateCheckEnabled       bool                            `json:"upstream_model_update_check_enabled,omitempty"`        // 是否检测上游模型更新
	UpstreamModelUpdateAutoSyncEnabled    bool                            `json:"upstream_model_update_auto_sync_enabled,omitempty"`    // 是否自动同步上游模型更新
	UpstreamModelUpdateLastCheckTime      int64                           `json:"upstream_model_update_last_check_time,omitempty"`      // 上次检测时间
	UpstreamModelUpdateLastDetectedModels []string                        `json:"upstream_model_update_last_detected_models,omitempty"` // 上次检测到的可加入模型
	UpstreamModelUpdateLastRemovedModels  []string                        `json:"upstream_model_update_last_removed_models,omitempty"`  // 上次检测到的可删除模型
	UpstreamModelUpdateIgnoredModels      []string                        `json:"upstream_model_update_ignored_models,omitempty"`       // 手动忽略的模型
	AdvancedCustom                        *AdvancedCustomConfig           `json:"advanced_custom,omitempty"`
	ChannelPoolConcurrencyLimit           int                             `json:"channel_pool_concurrency_limit,omitempty"`
	ChannelPoolCooldownSeconds            int                             `json:"channel_pool_cooldown_seconds,omitempty"`
	ImageDimensionSupport                 string                          `json:"image_dimension_support,omitempty"` // auto, any, ratio, square, pending
	ImageModelCapabilities                map[string]ImageModelCapability `json:"image_model_capabilities,omitempty"`
}

type ImageCapabilityShape string

func (s ChannelSettings) AllowsResponsesWebSocket(model string) bool {
	if s.ResponsesWebSocketEnabled != nil {
		return *s.ResponsesWebSocketEnabled
	}
	return common.IsGPTTextModel(model)
}

// Missing flags inherit the native protocol defaults.
// Explicit capability exclusions are retained for limited upstreams.
func (s ChannelOtherSettings) AllowsNativeTokenCount() bool {
	return s.NativeTokenCountEnabled == nil || *s.NativeTokenCountEnabled
}

func (s ChannelOtherSettings) AllowsGeminiInteractions() bool {
	return s.GeminiInteractionsEnabled == nil || *s.GeminiInteractionsEnabled
}

func (s ChannelOtherSettings) StrictGeminiTools() bool {
	return s.GeminiResponsesStrictTools == nil || *s.GeminiResponsesStrictTools
}

type GeminiToolRequirements struct {
	GoogleSearch     bool
	GoogleMaps       bool
	FileSearchStores []string
}

func ValidGeminiFileSearchStore(name string) bool {
	id, ok := strings.CutPrefix(name, "fileSearchStores/")
	if !ok || id == "" {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (r GeminiToolRequirements) Restricted() bool {
	return r.GoogleSearch || r.GoogleMaps || len(r.FileSearchStores) > 0
}

func (s ChannelOtherSettings) AllowsGeminiTools(r GeminiToolRequirements) bool {
	if (r.GoogleSearch && !s.GeminiGoogleSearch) || (r.GoogleMaps && !s.GeminiGoogleMaps) {
		return false
	}
	for _, store := range r.FileSearchStores {
		if !slices.Contains(s.GeminiFileSearchStores, store) {
			return false
		}
	}
	return true
}

func (s ChannelOtherSettings) AllowsClaudeHostedTools(required []string) bool {
	for _, tool := range required {
		if !slices.Contains(s.ClaudeHostedTools, tool) {
			return false
		}
	}
	return true
}

func (s ChannelOtherSettings) SupportsResponsesHostedTool(model, tool string) bool {
	if !slices.Contains(s.ResponsesHostedTools, tool) {
		return false
	}
	if models := s.ResponsesHostedToolModels[tool]; len(models) > 0 && !slices.Contains(models, model) {
		return false
	}
	switch tool {
	case BuildInToolFileSearch:
		return !s.DisableStore && len(s.ResponsesFileSearchStoreIDs) > 0
	case BuildInToolCodeInterpreter:
		return !s.DisableStore
	default:
		return true
	}
}

func (s ChannelOtherSettings) SupportsResponsesHostedTools(model string, required, stores []string) bool {
	for _, tool := range required {
		if !s.SupportsResponsesHostedTool(model, tool) {
			return false
		}
	}
	if slices.Contains(required, BuildInToolFileSearch) && len(stores) == 0 {
		return false
	}
	for _, store := range stores {
		if !slices.Contains(s.ResponsesFileSearchStoreIDs, store) {
			return false
		}
	}
	return true
}

const (
	ImageCapabilityShapeExact ImageCapabilityShape = "exact"
	ImageCapabilityShapeRatio ImageCapabilityShape = "ratio"
)

type ImageModelCapability struct {
	MaxTier string               `json:"max_tier,omitempty"`
	Shape   ImageCapabilityShape `json:"shape,omitempty"`
}

func (s *ChannelOtherSettings) IsOpenRouterEnterprise() bool {
	if s == nil || s.OpenRouterEnterprise == nil {
		return false
	}
	return *s.OpenRouterEnterprise
}

const (
	AdvancedCustomConverterNone                                         = "none"
	AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions     = "anthropic_messages_to_openai_chat_completions"
	AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages     = "openai_chat_completions_to_anthropic_messages"
	AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses       = "openai_chat_completions_to_openai_responses"
	AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions       = "openai_responses_to_openai_chat_completions"
	AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions = "gemini_generate_content_to_openai_chat_completions"
	AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent = "openai_chat_completions_to_gemini_generate_content"
)

const (
	AdvancedCustomAuthTypeNone   = "none"
	AdvancedCustomAuthTypeHeader = "header"
	AdvancedCustomAuthTypeQuery  = "query"
)

type AdvancedCustomConfig struct {
	Routes []AdvancedCustomRoute `json:"advanced_routes,omitempty"`
}

type AdvancedCustomRoute struct {
	IncomingPath string                   `json:"incoming_path,omitempty"`
	UpstreamPath string                   `json:"upstream_path,omitempty"`
	Converter    string                   `json:"converter,omitempty"`
	Auth         *AdvancedCustomRouteAuth `json:"auth,omitempty"`
}

type AdvancedCustomRouteAuth struct {
	Type  string `json:"type,omitempty"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

const advancedCustomModelPlaceholder = "{model}"

// AdvancedCustomModelListPath is the optional OpenAI-compatible upstream
// discovery route. It is used only by channel administration and scheduled
// model checks, never by customer relay selection.
const AdvancedCustomModelListPath = "/v1/models"

// MatchPath returns the first route whose IncomingPath matches requestPath.
// Matching mirrors the relay adaptor: exact match, {model} placeholder, and
// :generateContent <-> :streamGenerateContent equivalence.
func (c *AdvancedCustomConfig) MatchPath(requestPath string) (AdvancedCustomRoute, bool) {
	if c == nil {
		return AdvancedCustomRoute{}, false
	}
	for _, route := range c.Routes {
		if matchAdvancedCustomIncomingPath(strings.TrimSpace(route.IncomingPath), requestPath) {
			return route, true
		}
	}
	return AdvancedCustomRoute{}, false
}

// ModelListRoute returns only an explicitly configured discovery route. A
// template that can happen to match this path is not a model discovery route.
func (c *AdvancedCustomConfig) ModelListRoute() (AdvancedCustomRoute, bool) {
	if c == nil {
		return AdvancedCustomRoute{}, false
	}
	for _, route := range c.Routes {
		if strings.TrimSpace(route.IncomingPath) == AdvancedCustomModelListPath {
			return route, true
		}
	}
	return AdvancedCustomRoute{}, false
}

// SupportsPath reports whether any route matches requestPath.
func (c *AdvancedCustomConfig) SupportsPath(requestPath string) bool {
	_, ok := c.MatchPath(requestPath)
	return ok
}

func matchAdvancedCustomIncomingPath(configuredPath string, requestPath string) bool {
	if matchAdvancedCustomIncomingPathTemplate(configuredPath, requestPath) {
		return true
	}
	if strings.Contains(configuredPath, ":generateContent") {
		streamPath := strings.Replace(configuredPath, ":generateContent", ":streamGenerateContent", 1)
		return matchAdvancedCustomIncomingPathTemplate(streamPath, requestPath)
	}
	return false
}

func matchAdvancedCustomIncomingPathTemplate(configuredPath string, requestPath string) bool {
	if !strings.Contains(configuredPath, advancedCustomModelPlaceholder) {
		return configuredPath == requestPath
	}

	parts := strings.Split(configuredPath, advancedCustomModelPlaceholder)
	if len(parts) != 2 {
		return false
	}
	if !strings.HasPrefix(requestPath, parts[0]) || !strings.HasSuffix(requestPath, parts[1]) {
		return false
	}

	model := strings.TrimSuffix(strings.TrimPrefix(requestPath, parts[0]), parts[1])
	return model != "" && !strings.Contains(model, "/")
}

func IsAdvancedCustomConverterAllowed(converter string) bool {
	switch converter {
	case AdvancedCustomConverterNone,
		AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions,
		AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages,
		AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses,
		AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions,
		AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions,
		AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent:
		return true
	default:
		return false
	}
}

func (c *AdvancedCustomConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("advanced_custom is required")
	}
	if len(c.Routes) == 0 {
		return fmt.Errorf("advanced_custom requires at least one route")
	}

	seenPaths := make(map[string]struct{}, len(c.Routes))
	for i := range c.Routes {
		route := c.Routes[i]
		route.IncomingPath = strings.TrimSpace(route.IncomingPath)
		upstreamPath := strings.TrimSpace(route.UpstreamPath)
		route.Converter = strings.TrimSpace(route.Converter)
		if route.Converter == "" {
			route.Converter = AdvancedCustomConverterNone
		}

		if route.IncomingPath == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path is required", i)
		}
		if !strings.HasPrefix(route.IncomingPath, "/") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must start with /", i)
		}
		if strings.Contains(route.IncomingPath, "?") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must not include query", i)
		}
		if route.IncomingPath == AdvancedCustomModelListPath {
			if route.Converter != AdvancedCustomConverterNone {
				return fmt.Errorf("advanced_custom.advanced_routes[%d].converter must be none for /v1/models", i)
			}
			if strings.Contains(upstreamPath, advancedCustomModelPlaceholder) {
				return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must not contain {model} for /v1/models", i)
			}
		}
		if _, exists := seenPaths[route.IncomingPath]; exists {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must be unique: %s", i, route.IncomingPath)
		}
		seenPaths[route.IncomingPath] = struct{}{}

		if upstreamPath == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path is required", i)
		}
		if err := validateAdvancedCustomUpstreamTarget(i, upstreamPath); err != nil {
			return err
		}

		if !IsAdvancedCustomConverterAllowed(route.Converter) {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].converter is not registered: %s", i, route.Converter)
		}
		if err := validateAdvancedCustomConverterPath(i, route.IncomingPath, route.Converter); err != nil {
			return err
		}
		if err := validateAdvancedCustomRouteAuth(i, route.Auth); err != nil {
			return err
		}
	}

	return nil
}

func validateAdvancedCustomUpstreamTarget(index int, upstreamPath string) error {
	if strings.HasPrefix(upstreamPath, "/") {
		if strings.HasPrefix(upstreamPath, "//") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must be a full URL or a path starting with /", index)
		}
		return nil
	}

	parsedURL, err := url.Parse(upstreamPath)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must be a full URL or a path starting with /", index)
	}
	if !strings.EqualFold(parsedURL.Scheme, "http") && !strings.EqualFold(parsedURL.Scheme, "https") {
		return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must use http or https", index)
	}
	return nil
}

func validateAdvancedCustomConverterPath(index int, incomingPath string, converter string) error {
	switch converter {
	case AdvancedCustomConverterNone:
		return nil
	case AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions:
		if incomingPath == "/v1/messages" {
			return nil
		}
	case AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages,
		AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses,
		AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent:
		if incomingPath == "/v1/chat/completions" {
			return nil
		}
	case AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions:
		if incomingPath == "/v1/responses" {
			return nil
		}
	case AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions:
		if strings.Contains(incomingPath, ":generateContent") || strings.Contains(incomingPath, ":streamGenerateContent") {
			return nil
		}
	}
	return fmt.Errorf("advanced_custom.advanced_routes[%d].converter does not match incoming_path: %s", index, converter)
}

func validateAdvancedCustomRouteAuth(index int, auth *AdvancedCustomRouteAuth) error {
	if auth == nil {
		return nil
	}
	authType := strings.TrimSpace(auth.Type)
	switch authType {
	case AdvancedCustomAuthTypeNone:
		return nil
	case AdvancedCustomAuthTypeHeader, AdvancedCustomAuthTypeQuery:
		if strings.TrimSpace(auth.Name) == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.name is required", index)
		}
		if strings.TrimSpace(auth.Value) == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.value is required", index)
		}
		return nil
	default:
		return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.type is invalid: %s", index, auth.Type)
	}
}
