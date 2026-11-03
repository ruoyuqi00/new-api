package model_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGeminiSafetySettingFallsBackForEmptyConfiguration(t *testing.T) {
	previous := geminiSettings.SafetySettings
	t.Cleanup(func() { geminiSettings.SafetySettings = previous })
	for _, test := range []struct {
		name     string
		settings map[string]string
		want     string
	}{
		{name: "category override", settings: map[string]string{"default": "OFF", "HARM_CATEGORY_HATE_SPEECH": "BLOCK_ONLY_HIGH"}, want: "BLOCK_ONLY_HIGH"},
		{name: "configured default", settings: map[string]string{"default": "BLOCK_MEDIUM_AND_ABOVE"}, want: "BLOCK_MEDIUM_AND_ABOVE"},
		{name: "empty category uses configured default", settings: map[string]string{"default": "BLOCK_LOW_AND_ABOVE", "HARM_CATEGORY_HATE_SPEECH": ""}, want: "BLOCK_LOW_AND_ABOVE"},
		{name: "empty default uses built in default", settings: map[string]string{"default": ""}, want: "OFF"},
		{name: "empty map uses built in default", settings: map[string]string{}, want: "OFF"},
		{name: "nil map uses built in default", want: "OFF"},
	} {
		t.Run(test.name, func(t *testing.T) {
			geminiSettings.SafetySettings = test.settings
			assert.Equal(t, test.want, GetGeminiSafetySetting("HARM_CATEGORY_HATE_SPEECH"))
		})
	}
}
