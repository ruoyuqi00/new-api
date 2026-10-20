package operation_setting

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPromptRoutingRejectsInvalidRules(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `[{"name":"x"}]`,
		`[{"name":"x","enabled":true,"groups":["paid"],"models":["gpt-test"],"match_type":"regex","pattern":"[","channel_ids":[1]}]`,
		`[{"name":"x","groups":[],"models":["gpt-test"],"match_type":"contains","pattern":"hi","channel_ids":[1]}]`,
		`[{"name":"x","groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":" ","channel_ids":[1]}]`,
		`[{"name":"x","groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":"hi","channel_ids":[0]}]`,
	} {
		_, err := ParsePromptRoutingRules(raw)
		assert.Error(t, err, raw)
	}
	rules, err := ParsePromptRoutingRules(`[]`)
	require.NoError(t, err)
	assert.Empty(t, rules)
}

func TestPromptRoutingLimitedRuleRequiresStableIdentityAndPositiveCap(t *testing.T) {
	for _, test := range []struct {
		id      string
		maximum int
		valid   bool
	}{
		{"rule_abc-123", 3, true}, {"RuleA", 3, false}, {"", 3, false}, {"bad id", 3, false}, {"rule-a", 0, false}, {"rule-a", -1, false}, {"rule-a", 1000001, false},
	} {
		raw, err := common.Marshal([]map[string]interface{}{{"name": "drawing", "groups": []string{"paid"}, "models": []string{"gpt-test"}, "match_type": "contains", "pattern": "svg", "channel_ids": []int{1}, "id": test.id, "limit_enabled": true, "max_requests": test.maximum}})
		require.NoError(t, err)
		_, err = ParsePromptRoutingRules(string(raw))
		assert.Equal(t, test.valid, err == nil, string(raw))
	}
}
