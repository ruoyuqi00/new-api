package common

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFirstResponseTimeBelongsToCurrentAttempt(t *testing.T) {
	now := time.Now()
	previousFirst := now.Add(-10 * time.Second)
	info := &RelayInfo{
		StartTime:         now.Add(-time.Minute),
		AttemptStartTime:  now.Add(-5 * time.Second),
		FirstResponseTime: previousFirst,
	}
	info.SetFirstResponseTime()
	assert.True(t, info.FirstResponseTime.After(info.AttemptStartTime), "a retry must replace the previous attempt's first event")
	first := info.FirstResponseTime
	info.SetFirstResponseTime()
	assert.Equal(t, first, info.FirstResponseTime, "later events in the same attempt must not reset first response timing")
}
