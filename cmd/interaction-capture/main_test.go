package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExpiredWindowNeverOpensListener(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	t.Setenv("INTERACTION_CAPTURE_START_AT", now.Add(-48*time.Hour).Format(time.RFC3339))
	t.Setenv("INTERACTION_CAPTURE_END_AT", now.Add(-24*time.Hour).Format(time.RFC3339))
	t.Setenv("INTERACTION_CAPTURE_LISTEN", "invalid")
	require.NoError(t, run())
}
