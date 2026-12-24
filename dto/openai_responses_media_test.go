package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesRecognizesNativeAudioAndClientVideoForTokenEstimation(t *testing.T) {
	var request OpenAIResponsesRequest
	require.NoError(t, common.UnmarshalJsonStr(`{
		"model":"gpt-6.3-astra",
		"input":[
			{"type":"input_text","text":"Compare the recording with the clip"},
			{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,AAAA"}]},
			{"type":"video_read_call_output","output":{"frames":[{"image_url":"data:image/jpeg;base64,AAAA"}],"audio":{"audio_url":"data:audio/wav;base64,AAAA"}}}
		]
	}`, &request))
	meta := request.GetTokenCountMeta()
	assert.Equal(t, "Compare the recording with the clip", meta.CombineText)
	require.Len(t, meta.Files, 3)
	assert.Equal(t, types.FileTypeAudio, meta.Files[0].FileType)
	assert.Equal(t, types.FileTypeImage, meta.Files[1].FileType)
	assert.Equal(t, types.FileTypeAudio, meta.Files[2].FileType)
}
