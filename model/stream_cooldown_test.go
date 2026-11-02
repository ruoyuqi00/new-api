package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShortStreamCooldownPreservesExistingMemoryDeadlines(t *testing.T) {
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = previousRedisEnabled })
	const channelID, accountID = 114003, 114004
	key := channelPoolCooldownKey(channelID, "default", "gpt-4.1-mini")
	t.Cleanup(func() {
		channelPoolMemoryMu.Lock()
		delete(channelPoolMemoryCooldown, key)
		channelPoolMemoryMu.Unlock()
		providerAccountRuntimeMu.Lock()
		delete(providerAccountMemoryCooldown, accountID)
		providerAccountRuntimeMu.Unlock()
	})
	CooldownChannelPool(channelID, "default", "gpt-4.1-mini", 30, "HTTP failure")
	CooldownProviderAccount(accountID, 30, "HTTP failure")
	channelPoolMemoryMu.Lock()
	channelDeadline := channelPoolMemoryCooldown[key]
	channelPoolMemoryMu.Unlock()
	providerAccountRuntimeMu.Lock()
	accountDeadline := providerAccountMemoryCooldown[accountID]
	providerAccountRuntimeMu.Unlock()
	require.False(t, channelDeadline.IsZero())
	require.False(t, accountDeadline.IsZero())

	ExtendChannelPoolCooldown(channelID, "default", "gpt-4.1-mini", 500*time.Millisecond, "stream failure")
	ExtendProviderAccountCooldown(accountID, 500*time.Millisecond, "stream failure")
	// Inspect the stored deadlines to verify retention without wall-clock sleeps.
	channelPoolMemoryMu.Lock()
	assert.Equal(t, channelDeadline, channelPoolMemoryCooldown[key])
	channelPoolMemoryMu.Unlock()
	providerAccountRuntimeMu.Lock()
	assert.Equal(t, accountDeadline, providerAccountMemoryCooldown[accountID])
	providerAccountRuntimeMu.Unlock()
}
