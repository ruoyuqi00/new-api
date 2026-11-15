package interactionrelay

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseUploadSelectionRequiresPositiveCountOrExactBatch(t *testing.T) {
	_, err := ParseUploadSelection([]string{"--count", "0"})
	require.Error(t, err)
	_, err = ParseUploadSelection([]string{"--count", "-1"})
	require.Error(t, err)
	sel, err := ParseUploadSelection([]string{"--batch-id", "batch-a", "--source-id", "source-a", "--count", "3"})
	require.NoError(t, err)
	require.Equal(t, Selection{Count: 3, SourceID: "source-a", BatchID: "batch-a"}, sel)
}

func TestParseUploadSelectionRejectsBatchWithoutSource(t *testing.T) {
	_, err := ParseUploadSelection([]string{"--batch-id", "batch-a"})
	require.Error(t, err)
}
