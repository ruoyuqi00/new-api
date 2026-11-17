package gemini

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
)

func TestGeminiMissingUpstreamUsageRemainsAnEstimate(t *testing.T) {
	usage := buildUsageFromGeminiMetadata(dto.GeminiUsageMetadata{}, 100)
	assert.Equal(t, 100, usage.PromptTokens)
	assert.Equal(t, "estimated", usage.UsageSource, "a local prompt estimate cannot authorize historical balance deductions")
	actual := buildUsageFromGeminiMetadata(dto.GeminiUsageMetadata{PromptTokenCount: 100}, 200)
	assert.Equal(t, 100, actual.PromptTokens)
	assert.NotEqual(t, "estimated", actual.UsageSource, "reported input-only usage remains authoritative")
}
