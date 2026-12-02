package ratio_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMoonVideoDefaultPricingEnablesApprovedModels(t *testing.T) {
	assert.Equal(t, 13.8, defaultModelRatio["seedance-2-0-mini-official"])
	assert.Equal(t, 22.2, defaultModelRatio["seedance-2-0-fast-official"])
	assert.Equal(t, 27.6, defaultModelRatio["seedance-2-0-official"])
	assert.Equal(t, 42.0, defaultModelRatio["seedance-2-5-official"])
	assert.Equal(t, 0.06, defaultModelPrice["minimax-h3"])
	assert.Equal(t, 0.228, defaultModelPrice["wan3.0-video"])
	assert.Equal(t, 0.24, defaultModelPrice["wan3.0-video-prime"])
	assert.Equal(t, 0.72, defaultModelPrice["grok-v1.5-video"])
	assert.Equal(t, 0.408, defaultModelPrice["seedance2.0-9-3-3-PT"])
	assert.Equal(t, 0.54, defaultModelPrice["seedance2.5-30-10-10-PT"])
	assert.Equal(t, 6.6, defaultModelPrice["SD2.5-30-10-10-PT-5.5"])
	assert.Equal(t, 7.2, defaultModelPrice["seedance2.5-30-10-10-6"])
}
