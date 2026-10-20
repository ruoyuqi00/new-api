package model

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptRoutingUsageIsDurableAndScoped(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	require.NoError(t, db.AutoMigrate(&PromptRoutingUsage{}))
	for _, test := range []struct {
		owner         int
		rule, subject string
		want          bool
	}{
		{7, "rule-a", "customer-a", true},
		{7, "rule-a", "customer-a", false},
		{7, "rule-a", "customer-b", true},
		{8, "rule-a", "customer-a", true},
		{7, "rule-b", "customer-a", true},
	} {
		allowed, err := AcquirePromptRoutingUsage(test.owner, test.rule, test.subject, 1)
		require.NoError(t, err)
		assert.Equal(t, test.want, allowed)
	}
	// Re-running migration/recreating service state must not reset stored usage.
	require.NoError(t, db.AutoMigrate(&PromptRoutingUsage{}))
	allowed, err := AcquirePromptRoutingUsage(7, "rule-a", "customer-a", 1)
	require.NoError(t, err)
	assert.False(t, allowed)
	require.NoError(t, ReleasePromptRoutingUsage(7, "rule-a", "customer-a"))
	allowed, err = AcquirePromptRoutingUsage(7, "rule-a", "customer-a", 1)
	require.NoError(t, err)
	assert.True(t, allowed)
	allowed, err = AcquirePromptRoutingUsage(7, "rule-a", "customer-a", 2)
	require.NoError(t, err)
	assert.True(t, allowed, "raising N extends the existing budget instead of resetting it")
	allowed, err = AcquirePromptRoutingUsage(7, "rule-a", "customer-a", 2)
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestPromptRoutingUsageCompetingRequestsCannotExceedLimit(t *testing.T) {
	db := setupGroupCatalogModelTestDB(t)
	require.NoError(t, db.AutoMigrate(&PromptRoutingUsage{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	start := make(chan struct{})
	results := make(chan bool, 2)
	errors := make(chan error, 2)
	var requests sync.WaitGroup
	for range 2 {
		requests.Add(1)
		go func() {
			defer requests.Done()
			<-start
			allowed, err := AcquirePromptRoutingUsage(7, "rule-a", "customer-a", 1)
			results <- allowed
			errors <- err
		}()
	}
	close(start)
	requests.Wait()
	allowed := 0
	for range 2 {
		require.NoError(t, <-errors)
		if <-results {
			allowed++
		}
	}
	assert.Equal(t, 1, allowed)
	var usage PromptRoutingUsage
	require.NoError(t, db.First(&usage).Error)
	assert.EqualValues(t, 1, usage.Used)
}
