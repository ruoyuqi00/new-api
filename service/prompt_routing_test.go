package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptRoutingMatchesOnlyLatestUserText(t *testing.T) {
	for _, test := range []struct {
		name, path, body string
		want             bool
	}{
		{"chat latest", "/v1/chat/completions", `{"messages":[{"role":"user","content":"hello"},{"role":"user","content":"DRAW svg"}]}`, true},
		{"chat history ignored", "/v1/chat/completions", `{"messages":[{"role":"user","content":"draw svg"},{"role":"user","content":"hello"}]}`, false},
		{"system ignored", "/v1/chat/completions", `{"messages":[{"role":"system","content":"draw svg"},{"role":"user","content":"hello"}]}`, false},
		{"image URL ignored", "/v1/chat/completions", `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://draw-svg"}},{"type":"text","text":"hello"}]}]}`, false},
		{"responses string", "/v1/responses", `{"input":"draw svg"}`, true},
		{"responses parts", "/v1/responses", `{"input":[{"role":"user","content":[{"type":"input_text","text":"draw svg"}]},{"type":"function_call_output","output":"hello"}]}`, true},
		{"responses chain", "/v1/responses", `{"previous_response_id":"resp_1","input":"draw svg"}`, false},
		{"responses conversation", "/v1/responses", `{"conversation":"conv_1","input":"draw svg"}`, false},
		{"claude text", "/v1/messages", `{"system":"hello","messages":[{"role":"user","content":[{"type":"text","text":"draw svg"}]}]}`, true},
		{"claude tool result ignored", "/v1/messages", `{"messages":[{"role":"user","content":[{"type":"tool_result","content":"draw svg"}]}]}`, false},
		{"gemini latest", "/v1beta/models/gemini-test:generateContent", `{"contents":[{"role":"user","parts":[{"text":"draw svg"}]}]}`, true},
		{"gemini model ignored", "/v1beta/models/gemini-test:streamGenerateContent", `{"contents":[{"role":"user","parts":[{"text":"hello"}]},{"role":"model","parts":[{"text":"draw svg"}]}]}`, false},
		{"empty latest user", "/v1/responses", `{"input":[{"role":"user","content":"draw svg"},{"role":"user","content":[]}]}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			c.Request.Header.Set("Content-Type", "application/json")
			storage, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			t.Cleanup(func() { _ = storage.Close() })
			rules, err := operation_setting.ParsePromptRoutingRules(`[{"name":"draw","enabled":true,"priority":10,"groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":"draw svg","channel_ids":[12]}]`)
			require.NoError(t, err)
			match := MatchPromptRoutingRules(rules, test.path, []byte(test.body), "gpt-test", []string{"paid"})
			assert.Equal(t, test.want, match != nil)
			bytes, err := storage.Bytes()
			require.NoError(t, err)
			assert.Equal(t, test.body, string(bytes))
			_, err = storage.Seek(0, io.SeekStart)
			require.NoError(t, err)
			if test.want {
				assert.Equal(t, "draw", match.Rule.Name)
			}
		})
	}
}

func TestPromptRoutingPriorityScopeAndRegex(t *testing.T) {
	rules, err := operation_setting.ParsePromptRoutingRules(`[
		{"name":"low","enabled":true,"priority":1,"groups":["paid"],"models":["gpt-test"],"match_type":"contains","pattern":"svg","channel_ids":[10]},
		{"name":"high","enabled":true,"priority":9,"groups":["paid"],"models":["gpt-test"],"match_type":"regex","pattern":"(?i)^draw.*svg$","channel_ids":[11]}
	]`)
	require.NoError(t, err)
	body := []byte(`{"input":"Draw an SVG"}`)
	match := MatchPromptRoutingRules(rules, "/v1/responses", body, "gpt-test", []string{"paid"})
	require.NotNil(t, match)
	assert.Equal(t, "high", match.Rule.Name)
	assert.Nil(t, MatchPromptRoutingRules(rules, "/v1/responses", body, "gpt-other", []string{"paid"}))
	assert.Nil(t, MatchPromptRoutingRules(rules, "/v1/responses", body, "gpt-test", []string{"other"}))
	assert.Nil(t, MatchPromptRoutingRules(rules, "/v1/images/generations", []byte(`{"prompt":"svg"}`), "gpt-test", []string{"paid"}))
}

func TestPromptRoutingKeepsNormalAffinityAndRecordsResponseChain(t *testing.T) {
	setting := operation_setting.GetChannelAffinitySetting()
	old := *setting
	*setting = operation_setting.ChannelAffinitySetting{Enabled: true, SwitchOnSuccess: true, DefaultTTLSeconds: 60, MaxEntries: 100000,
		Rules: []operation_setting.ChannelAffinityRule{{Name: "prompt-routing-regression", ModelRegex: []string{"^gpt-5$"}, PathRegex: []string{"^/v1/responses$"},
			KeySources:      []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: operation_setting.ChannelAffinityResponseChainContextKey}, {Type: "request_header", Key: "Session_id"}},
			IncludeRuleName: true, IncludeUsingGroup: true, IncludeModelName: true, SkipRetryOnFailure: true}}}
	t.Cleanup(func() { *setting = old })
	first := newChannelAffinityRequestContext(t, `{"input":"hello"}`, 98501)
	first.Request.Header.Set("Session_id", "prompt-routing-affinity-session")
	_, found := GetPreferredChannelByAffinity(first, "gpt-5", "gptpro")
	require.False(t, found)
	MarkChannelAffinityRequestSucceeded(first)
	RecordChannelAffinity(first, 98510)
	t.Cleanup(func() { ClearCurrentChannelAffinityCache(first) })
	matched := newChannelAffinityRequestContext(t, `{"input":"draw svg"}`, 98501)
	matched.Request.Header.Set("Session_id", "prompt-routing-affinity-session")
	id, found := GetPreferredChannelByAffinity(matched, "gpt-5", "gptpro")
	require.True(t, found)
	assert.Equal(t, 98510, id)
	SetPromptRoutingMatch(matched, &PromptRouteMatch{Rule: operation_setting.PromptRoutingRule{ChannelIDs: []int{98511}}, CandidateChannelID: 98511})
	MarkPromptRoutingChannelSelected(matched, 98510)
	assert.False(t, HasPromptRoutedChannel(matched), "an ordinary fallback must retain its normal affinity behavior")
	MarkPromptRoutingChannelSelected(matched, 98511)
	assert.False(t, ShouldSkipRetryAfterChannelAffinityFailure(matched))
	common.SetContextKey(matched, constant.ContextKeyChannelId, 98511)
	MarkChannelAffinityRequestSucceeded(matched)
	SetChannelAffinityResponseID(matched, "resp_prompt_routing_regression")
	RecordChannelAffinity(matched, 98511)
	next := newChannelAffinityRequestContext(t, `{"input":"hello"}`, 98501)
	next.Request.Header.Set("Session_id", "prompt-routing-affinity-session")
	id, found = GetPreferredChannelByAffinity(next, "gpt-5", "gptpro")
	require.True(t, found)
	assert.Equal(t, 98510, id, "normal session affinity must survive the prompt-routed request")
	chain := newChannelAffinityRequestContext(t, `{"previous_response_id":"resp_prompt_routing_regression","input":"continue"}`, 98501)
	id, found = GetPreferredChannelByAffinity(chain, "gpt-5", "gptpro")
	require.True(t, found)
	assert.Equal(t, 98511, id, "the new response chain must retain the actual provider channel")
	t.Cleanup(func() { ClearCurrentChannelAffinityCache(chain) })
	RecordProvisionalResponseChainAffinity(matched, 98512, "resp_prompt_partial")
	id, found = GetPreferredChannelByAffinity(next, "gpt-5", "gptpro")
	require.True(t, found)
	assert.Equal(t, 98510, id, "an interrupted prompt-routed stream must not overwrite normal affinity")
	partial := newChannelAffinityRequestContext(t, `{"previous_response_id":"resp_prompt_partial","input":"continue"}`, 98501)
	id, found = GetPreferredChannelByAffinity(partial, "gpt-5", "gptpro")
	require.True(t, found)
	assert.Equal(t, 98512, id)
	t.Cleanup(func() { ClearCurrentChannelAffinityCache(partial) })
}
