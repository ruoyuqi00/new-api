package model_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeDefaultMaxTokensUsesNonnegativeFallback(t *testing.T) {
	for _, test := range []struct {
		name     string
		settings map[string]int
		want     int
	}{
		{name: "model override", settings: map[string]int{"default": 8192, "claude-test": 1024}, want: 1024},
		{name: "model zero", settings: map[string]int{"default": 8192, "claude-test": 0}, want: 0},
		{name: "default zero", settings: map[string]int{"default": 0}, want: 0},
		{name: "negative model uses configured default", settings: map[string]int{"default": 4096, "claude-test": -1}, want: 4096},
		{name: "negative default uses built in default", settings: map[string]int{"default": -1}, want: 8192},
		{name: "missing default", settings: map[string]int{}, want: 8192},
		{name: "nil map", want: 8192},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := ClaudeSettings{DefaultMaxTokens: test.settings}
			assert.Equal(t, test.want, settings.GetDefaultMaxTokens("claude-test"))
		})
	}
}

func TestClaudeLegacyNullTokenSettingsUseDefault(t *testing.T) {
	previous := claudeSettings.DefaultMaxTokens
	t.Cleanup(func() { claudeSettings.DefaultMaxTokens = previous })
	claudeSettings.DefaultMaxTokens = nil

	require.NotPanics(t, func() {
		assert.Equal(t, 8192, GetClaudeSettings().GetDefaultMaxTokens("claude-test"))
	})
}
