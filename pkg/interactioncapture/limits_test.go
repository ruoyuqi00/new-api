package interactioncapture

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoadWindow(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	t.Setenv("INTERACTION_CAPTURE_START_AT", now.Format(time.RFC3339))
	t.Setenv("INTERACTION_CAPTURE_END_AT", now.Add(time.Hour).Format(time.RFC3339))
	w, err := LoadWindow()
	require.NoError(t, err)
	require.Equal(t, now, w.Start)
	require.Equal(t, now.Add(time.Hour), w.End)
	t.Setenv("INTERACTION_CAPTURE_END_AT", now.Add(25*time.Hour).Format(time.RFC3339))
	_, err = LoadWindow()
	require.Error(t, err)
}
