package operation_setting

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

type PromptRoutingRule struct {
	ID            string         `json:"id,omitempty"`
	LimitEnabled  bool           `json:"limit_enabled,omitempty"`
	MaxRequests   int            `json:"max_requests,omitempty"`
	Name          string         `json:"name"`
	Enabled       bool           `json:"enabled"`
	Priority      int            `json:"priority"`
	Groups        []string       `json:"groups"`
	Models        []string       `json:"models"`
	MatchType     string         `json:"match_type"`
	Pattern       string         `json:"pattern"`
	CaseSensitive bool           `json:"case_sensitive"`
	ChannelIDs    []int          `json:"channel_ids"`
	Regex         *regexp.Regexp `json:"-"`
}

var promptRoutingSetting = struct {
	Enabled bool   `json:"enabled"`
	Rules   string `json:"rules"`
}{Rules: "[]"}

func init() {
	config.GlobalConfig.Register("prompt_routing_setting", &promptRoutingSetting)
}

func IsPromptRoutingEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return promptRoutingSetting.Enabled
}

func GetPromptRoutingRulesJSON() string {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return promptRoutingSetting.Rules
}

func ParsePromptRoutingRules(raw string) ([]PromptRoutingRule, error) {
	if len(raw) > 256*1024 || !strings.HasPrefix(strings.TrimSpace(raw), "[") {
		return nil, fmt.Errorf("Prompt routing requires a JSON array up to 256 KiB")
	}
	var rules []PromptRoutingRule
	if err := common.UnmarshalJsonStr(raw, &rules); err != nil {
		return nil, fmt.Errorf("Invalid prompt routing rules: %w", err)
	}
	if len(rules) > 100 {
		return nil, fmt.Errorf("Prompt routing supports up to 100 rules")
	}
	names := make(map[string]bool, len(rules))
	ids := make(map[string]bool, len(rules))
	for i := range rules {
		rule := &rules[i]
		if rule.ID != "" {
			if len(rule.ID) > 64 || strings.ContainsFunc(rule.ID, func(r rune) bool {
				return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_')
			}) || ids[rule.ID] {
				return nil, fmt.Errorf("Rule %d requires a unique ID up to 64 lowercase ASCII letters, digits, underscores or hyphens", i+1)
			}
			ids[rule.ID] = true
		}
		if rule.MaxRequests < 0 || rule.MaxRequests > 1000000 || rule.LimitEnabled && (rule.ID == "" || rule.MaxRequests < 1) {
			return nil, fmt.Errorf("Rule %d requires a stable ID and a customer limit between 1 and 1000000", i+1)
		}
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" || len(rule.Name) > 128 || names[rule.Name] {
			return nil, fmt.Errorf("Rule %d requires a unique name up to 128 bytes", i+1)
		}
		names[rule.Name] = true
		if rule.Priority < -1000000 || rule.Priority > 1000000 || len(rule.Groups) == 0 || len(rule.Groups) > 128 || len(rule.Models) == 0 || len(rule.Models) > 128 {
			return nil, fmt.Errorf("Rule %d requires explicit groups/models and a priority between -1000000 and 1000000", i+1)
		}
		for _, scope := range [][]string{rule.Groups, rule.Models} {
			for _, value := range scope {
				if strings.TrimSpace(value) == "" || len(value) > 256 || value != strings.TrimSpace(value) {
					return nil, fmt.Errorf("Rule %d contains an invalid group or model", i+1)
				}
			}
		}
		if len(rule.ChannelIDs) == 0 || len(rule.ChannelIDs) > 32 {
			return nil, fmt.Errorf("Rule %d requires 1 to 32 target channels", i+1)
		}
		seen := make(map[int]bool, len(rule.ChannelIDs))
		for _, id := range rule.ChannelIDs {
			if id <= 0 || seen[id] {
				return nil, fmt.Errorf("Rule %d contains an invalid or duplicate channel ID", i+1)
			}
			seen[id] = true
		}
		if strings.TrimSpace(rule.Pattern) == "" || len(rule.Pattern) > 4096 {
			return nil, fmt.Errorf("Rule %d requires a pattern up to 4096 bytes", i+1)
		}
		switch rule.MatchType {
		case "contains":
		case "regex":
			pattern := rule.Pattern
			if !rule.CaseSensitive {
				pattern = "(?i)" + pattern
			}
			compiled, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("Rule %d has an invalid regular expression: %w", i+1, err)
			}
			rule.Regex = compiled
		default:
			return nil, fmt.Errorf("Rule %d must use contains or regex matching", i+1)
		}
	}
	return rules, nil
}
