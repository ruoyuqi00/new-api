package service

import (
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const promptRoutingContextKey = "prompt_routing_match"

type PromptRouteMatch struct {
	Rule               operation_setting.PromptRoutingRule
	Groups             []string
	SelectedChannelID  int
	SkippedChannelIDs  map[int]struct{}
	CandidateChannelID int
	IdentitySource     string
	LimitBypassReason  string
	usageReserved      bool
	usageOwnerID       int
	subjectHash        string
}

var promptRoutingCache struct {
	sync.Mutex
	raw   string
	rules []operation_setting.PromptRoutingRule
}

func MatchPromptRouting(c *gin.Context, modelName string, groups []string) *PromptRouteMatch {
	if !operation_setting.IsPromptRoutingEnabled() {
		return nil
	}
	raw := operation_setting.GetPromptRoutingRulesJSON()
	promptRoutingCache.Lock()
	if raw != promptRoutingCache.raw {
		promptRoutingCache.rules, _ = operation_setting.ParsePromptRoutingRules(raw)
		promptRoutingCache.raw = raw
	}
	rules := promptRoutingCache.rules
	promptRoutingCache.Unlock()
	applicable := false
	for _, rule := range rules {
		if rule.Enabled && slices.Contains(rule.Models, modelName) && slices.ContainsFunc(groups, func(group string) bool { return slices.Contains(rule.Groups, group) }) {
			applicable = true
			break
		}
	}
	if !applicable {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil || storage.Size() > 32*1024*1024 {
		return nil
	}
	body, err := storage.Bytes()
	if err != nil {
		return nil
	}
	return MatchPromptRoutingRules(rules, c.Request.URL.Path, body, modelName, groups)
}

// MatchPromptRoutingRules is shared by live routing and the administrator's
// draft tester. It never changes request content or performs an upstream call.
func MatchPromptRoutingRules(rules []operation_setting.PromptRoutingRule, path string, body []byte, modelName string, groups []string) *PromptRouteMatch {
	text := latestPromptRoutingText(path, body)
	if text == "" || len(text) > 1024*1024 {
		return nil
	}
	var selected *PromptRouteMatch
	for _, rule := range rules {
		if !rule.Enabled || !slices.Contains(rule.Models, modelName) || selected != nil && rule.Priority <= selected.Rule.Priority {
			continue
		}
		var matchedGroups []string
		for _, group := range groups {
			if slices.Contains(rule.Groups, group) {
				matchedGroups = append(matchedGroups, group)
			}
		}
		if len(matchedGroups) == 0 {
			continue
		}
		matched := false
		if rule.MatchType == "regex" && rule.Regex != nil {
			matched = rule.Regex.MatchString(text)
		} else if rule.MatchType == "contains" {
			if rule.CaseSensitive {
				matched = strings.Contains(text, rule.Pattern)
			} else {
				matched = strings.Contains(strings.ToLower(text), strings.ToLower(rule.Pattern))
			}
		}
		if matched {
			selected = &PromptRouteMatch{Rule: rule, Groups: matchedGroups}
		}
	}
	return selected
}

func latestPromptRoutingText(path string, body []byte) string {
	if !gjson.ValidBytes(body) {
		return ""
	}
	path = strings.TrimSuffix(path, "/")
	var messages gjson.Result
	gemini := false
	switch {
	case path == "/v1/responses":
		if gjson.GetBytes(body, "previous_response_id").String() != "" || gjson.GetBytes(body, "background").Bool() {
			return ""
		}
		conversation := gjson.GetBytes(body, "conversation")
		if conversation.Exists() && conversation.Type != gjson.Null {
			return ""
		}
		messages = gjson.GetBytes(body, "input")
		if messages.Type == gjson.String {
			return messages.String()
		}
	case path == "/v1/chat/completions" || path == "/v1/messages" || path == "/pg/chat/completions":
		messages = gjson.GetBytes(body, "messages")
	case strings.Contains(path, "/models/") && (strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent")):
		messages = gjson.GetBytes(body, "contents")
		gemini = true
	default:
		return ""
	}
	items := messages.Array()
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		role, itemType := item.Get("role").String(), item.Get("type").String()
		if role != "user" && !(role == "" && (gemini || path == "/v1/responses") && (itemType == "" || itemType == "message")) {
			continue
		}
		content := item.Get("content")
		if gemini {
			content = item.Get("parts")
		}
		if content.Type == gjson.String {
			return content.String()
		}
		var builder strings.Builder
		for _, part := range content.Array() {
			partType := part.Get("type").String()
			if !gemini && partType != "text" && partType != "input_text" {
				continue
			}
			value := part.Get("text")
			if value.Type != gjson.String {
				continue
			}
			if builder.Len() > 0 {
				builder.WriteByte('\n')
			}
			builder.WriteString(value.String())
		}
		return builder.String()
	}
	return ""
}

func SetPromptRoutingMatch(c *gin.Context, match *PromptRouteMatch) {
	c.Set(promptRoutingContextKey, match)
}

func GetPromptRoutingMatch(c *gin.Context) *PromptRouteMatch {
	if c == nil {
		return nil
	}
	value, _ := c.Get(promptRoutingContextKey)
	match, _ := value.(*PromptRouteMatch)
	return match
}

func HasPromptRoutedChannel(c *gin.Context) bool {
	match := GetPromptRoutingMatch(c)
	return match != nil && match.SelectedChannelID > 0
}

// MarkPromptRoutingChannelSelected records a rule target only after both setup
// and lease acquisition succeed, including targets that recover during fallback.
func MarkPromptRoutingChannelSelected(c *gin.Context, channelID int) {
	if match := GetPromptRoutingMatch(c); match != nil && match.SelectedChannelID == 0 && match.CandidateChannelID == channelID && match.LimitBypassReason == "" && slices.Contains(match.Rule.ChannelIDs, channelID) {
		match.SelectedChannelID = channelID
	}
}

func AppendPromptRoutingAdminInfo(c *gin.Context, adminInfo map[string]interface{}) {
	match := GetPromptRoutingMatch(c)
	if match == nil {
		return
	}
	actual := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	adminInfo["prompt_routing"] = map[string]interface{}{"rule_name": match.Rule.Name, "channel_id": actual, "preferred_channel_id": match.SelectedChannelID, "matched": true,
		"applied": HasPromptRoutedChannel(c), "fallback": !HasPromptRoutedChannel(c) || !slices.Contains(match.Rule.ChannelIDs, actual),
		"limit_enabled": match.Rule.LimitEnabled, "max_requests": match.Rule.MaxRequests, "identity_source": match.IdentitySource, "limit_bypass_reason": match.LimitBypassReason}
}

// NextPromptRoutingChannel applies the same scope/protocol/cooldown checks on
// the first attempt and on retries. Lease acquisition stays with the callers.
func NextPromptRoutingChannel(param *RetryParam) (*model.Channel, string) {
	match := GetPromptRoutingMatch(param.Ctx)
	if match == nil {
		return nil, ""
	}
	match.CandidateChannelID = 0
	if match.LimitBypassReason != "" {
		return nil, ""
	}
	requiredTools := common.GetContextKeyStringSlice(param.Ctx, constant.ContextKeyResponsesHostedTools)
	geminiTools, _ := common.GetContextKeyType[dto.GeminiToolRequirements](param.Ctx, constant.ContextKeyGeminiToolRequirements)
	fileSearchStores := common.GetContextKeyStringSlice(param.Ctx, constant.ContextKeyResponsesFileSearchStores)
	for _, id := range match.Rule.ChannelIDs {
		if _, skipped := match.SkippedChannelIDs[id]; skipped {
			continue
		}
		if _, skipped := param.skippedChannelIDs[id]; skipped {
			continue
		}
		channel, err := model.CacheGetChannel(id)
		if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled {
			continue
		}
		if RequiresNativeClaudeFiles(param.Ctx) && channel.Type != constant.ChannelTypeAnthropic {
			continue
		}
		if !channel.SupportsClaudeHostedTools(common.GetContextKeyStringSlice(param.Ctx, constant.ContextKeyClaudeHostedTools)) || !channel.SupportsGeminiTools(geminiTools) || !channel.SupportsResponsesHostedTools(param.ModelName, requiredTools, fileSearchStores) {
			continue
		}
		if param.ImageRequirements != nil && !model.ChannelSupportsImageRequest(channel, param.ModelName, *param.ImageRequirements) {
			continue
		}
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			advanced := channel.GetOtherSettings().AdvancedCustom
			if advanced == nil || !advanced.SupportsPath(param.RequestPath) {
				continue
			}
		}
		for _, group := range match.Groups {
			if param.TokenGroup != "auto" && group != param.TokenGroup {
				continue
			}
			if !model.IsChannelEnabledForGroupModel(group, param.ModelName, id) || !model.ChannelProtocolAffinityAllowed(channel, group, param.ModelName, param.RequestPath) || IsChannelPoolTemporarilyUnavailableWithContext(param.Ctx, channel, group, param.ModelName) {
				continue
			}
			if !reservePromptRoutingUsage(param.Ctx, match) {
				return nil, ""
			}
			if param.TokenGroup == "auto" {
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, group)
			}
			match.CandidateChannelID = id
			return channel, group
		}
	}
	return nil, ""
}
