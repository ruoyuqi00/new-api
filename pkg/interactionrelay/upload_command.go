package interactionrelay

import (
	"errors"
	"flag"
	"strconv"
	"strings"
)

func ParseUploadSelection(args []string) (Selection, error) {
	fs := flag.NewFlagSet("interaction-package-relay upload", flag.ContinueOnError)
	fs.SetOutput(nil)
	countText := fs.String("count", "", "number of complete batches")
	sourceID := fs.String("source-id", "", "source ID filter")
	batchID := fs.String("batch-id", "", "exact batch ID")
	if err := fs.Parse(args); err != nil {
		return Selection{}, err
	}
	if fs.NArg() != 0 {
		return Selection{}, errors.New("unexpected upload argument")
	}
	sel := Selection{SourceID: strings.TrimSpace(*sourceID), BatchID: strings.TrimSpace(*batchID)}
	if *countText != "" {
		count, err := strconv.Atoi(*countText)
		if err != nil || count <= 0 {
			return Selection{}, errors.New("upload count must be positive")
		}
		sel.Count = count
	}
	if sel.BatchID == "" && sel.Count == 0 {
		return Selection{}, errors.New("upload count required")
	}
	if sel.BatchID != "" && sel.SourceID == "" {
		return Selection{}, errors.New("source ID required for exact batch")
	}
	return sel, nil
}
