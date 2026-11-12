package operation_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolPricesReplaceOverridesAndPreserveExplicitZero(t *testing.T) {
	previous, err := common.Marshal(GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, LoadToolPricesFromJSONString(string(previous))) })

	require.NoError(t, LoadToolPricesFromJSONString(`{"web_search":4,"web_search:claude-*":7,"web_search:claude-opus*":0,"tool_search":2}`))
	assert.Equal(t, 4.0, GetToolPriceForModel("web_search", "gpt-test"))
	assert.Equal(t, 7.0, GetToolPriceForModel("web_search", "claude-sonnet-test"))
	assert.Zero(t, GetToolPriceForModel("web_search", "claude-opus-test"))
	assert.Equal(t, 2.0, GetToolPrice("tool_search"))

	require.NoError(t, LoadToolPricesFromJSONString(`{"web_search":0}`))
	assert.Zero(t, GetToolPriceForModel("web_search", "claude-sonnet-test"))
	assert.Zero(t, GetToolPrice("tool_search"))
	assert.NotContains(t, GetToolPriceConfiguration().Overrides, "web_search:claude-*")

	require.NoError(t, LoadToolPricesFromJSONString(`{}`))
	assert.Equal(t, 10.0, GetToolPrice("web_search"))
	assert.Equal(t, 25.0, GetToolPriceForModel("web_search_preview", "gpt-4o-test"))
	assert.Empty(t, GetToolPriceConfiguration().Overrides)
}

func TestToolPricesRejectInvalidMapsWithoutApplyingThem(t *testing.T) {
	previous, err := common.Marshal(GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, LoadToolPricesFromJSONString(`{"web_search":3}`))

	for _, raw := range []string{
		`null`, `[]`, `"free"`, `{"web_search":`, `{"web_search":null}`,
		`{"web_search":"3"}`, `{"web_search":-1}`, `{"web_search":true}`,
		`{"web_search":1e309}`, `{"web_search":3,"web_search":4}`,
		`{"":3}`, `{" web_search":3}`, `{"web_search:":3}`,
		`{"web_search:*":3}`, `{"web_search:gpt*mini":3}`, `{"web_search:gpt:test":3}`,
		`{"image_generation":3}`, `{"image_generation:gpt-*":3}`,
	} {
		t.Run(raw, func(t *testing.T) {
			assert.Error(t, ValidateToolPricesJSON(raw))
			assert.Error(t, LoadToolPricesFromJSONString(raw))
			assert.Equal(t, 3.0, GetToolPrice("web_search"))
		})
	}
}

func TestToolPriceConfigurationSnapshotsCannotMutateBilling(t *testing.T) {
	previous, err := common.Marshal(GetToolPriceConfiguration().Overrides)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, LoadToolPricesFromJSONString(string(previous))) })
	require.NoError(t, LoadToolPricesFromJSONString(`{"web_search":2}`))

	view := GetToolPriceConfiguration()
	assert.Equal(t, "USD/1K billable units", view.Unit)
	assert.Equal(t, 10.0, view.Defaults["web_search"])
	assert.Equal(t, 2.0, view.Overrides["web_search"])
	assert.Equal(t, 2.0, view.Effective["web_search"])
	for _, name := range []string{"tool_search", "web_fetch", "code_execution"} {
		assert.Contains(t, view.Defaults, name)
		assert.Zero(t, view.Defaults[name])
		assert.True(t, IsBuiltInToolPriceKey(name))
	}
	assert.False(t, IsBuiltInToolPriceKey("apply_patch"))

	view.Defaults["web_search"] = 999
	view.Overrides["web_search"] = 999
	view.Effective["web_search"] = 999
	assert.Equal(t, 2.0, GetToolPrice("web_search"))
	assert.Equal(t, 10.0, GetToolPriceConfiguration().Defaults["web_search"])
}
