package cangyuanmusic

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestMusicQuoteMatchesPublishedPrice(t *testing.T) {
	tests := []struct {
		model, request string
		amount         float64
	}{
		{"suno-v6", `{"prompt":"Jazz", "n":1}`, 0.84},
		{"elevenlabs-sound-effects-v2", `{"prompt":"click"}`, 0.4479888},
		{"elevenlabs-sound-effects-v3", `{"prompt":"click", "duration":0.5,"output_format":"mp3_hq"}`, 0.0447888},
		{"elevenlabs-music", `{"prompt":"music","duration":"60","output_format":"mp3_hq"}`, 26.88},
		{"elevenlabs-audio-isolation", `{"audio_url":"https://example.com/a.wav","duration_minutes":0.25}`, 1.008},
	}
	for _, tc := range tests {
		t.Run(tc.model, func(t *testing.T) {
			got, err := Prepare(tc.model, []byte(tc.request))
			require.NoError(t, err)
			require.InDelta(t, tc.amount, got.Amount, 1e-9)
			meta, ok := Metadata(tc.model)
			require.True(t, ok)
			raw, err := common.Marshal(meta)
			require.NoError(t, err)
			require.NotContains(t, string(raw), `"base"`)
		})
	}
}

func TestMusicRejectsInvalidBillableInputs(t *testing.T) {
	tests := []struct{ model, body, message string }{
		{"elevenlabs-music", `{"prompt":"song","duration":15}`, "duration"},
		{"elevenlabs-sound-effects-v2", `{"prompt":"click","duration":23}`, "duration"},
		{"suno-v6", `{"prompt":"song","n":2}`, "n is outside"},
		{"suno-v6", `{"prompt":"song","duration":60}`, "suno_preview"},
		{"suno-v6-wild", `{"prompt":"song","task_type":"upload_extend","audio_url":"https://example.com/a.mp3","continue_at":0}`, "suno_preview"},
		{"elevenlabs-audio-isolation", `{"audio_url":"https://example.com/a.wav","duration_minutes":0}`, "duration_minutes"},
	}
	for _, tc := range tests {
		t.Run(tc.model+tc.message, func(t *testing.T) {
			_, err := Prepare(tc.model, []byte(tc.body))
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestMusicVoiceIDCannotBeReusedByAnotherUserOrChannel(t *testing.T) {
	public, err := VoiceID(1, 2758, "provider-id")
	require.NoError(t, err)
	raw, err := ResolveVoiceID(1, 2758, public)
	require.NoError(t, err)
	require.Equal(t, "provider-id", raw)
	_, err = ResolveVoiceID(2, 2758, public)
	require.Error(t, err)
	_, err = ResolveVoiceID(1, 2759, public)
	require.Error(t, err)
}
