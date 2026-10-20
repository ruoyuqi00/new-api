package operation_setting

import (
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
