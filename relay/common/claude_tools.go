package common

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
)

// InspectWireBody preserves replayable readers for passthrough and retries.
func InspectWireBody(body io.Reader) ([]byte, io.Reader, error) {
	if storage, ok := body.(interface{ Bytes() ([]byte, error) }); ok {
		data, err := storage.Bytes()
		return data, body, err
	}
	if buf, ok := body.(*bytes.Buffer); ok {
		return buf.Bytes(), body, nil
	}
	data, err := io.ReadAll(body)
	return data, bytes.NewReader(data), err
}

// Only provider tool types request hosted execution. A client function with
// the same name or a tool result in message history does not.
func ClaudeHostedToolRequirements(body []byte) ([]string, error) {
	tools := gjson.GetBytes(body, "tools")
	if !tools.Exists() {
		return nil, nil
	}
	if err := ValidateResponsesFieldNames(gjson.ParseBytes(body), "tools"); err != nil {
		return nil, err
	}
	var required []string
	for _, t := range tools.Array() {
		if err := ValidateResponsesFieldNames(t, "type"); err != nil {
			return nil, err
		}
		kind := t.Get("type").Str
		for _, tool := range []string{"web_search", "code_execution"} {
			if (kind == tool || strings.HasPrefix(kind, tool+"_")) && !slices.Contains(required, tool) {
				required = append(required, tool)
			}
		}
	}
	return required, nil
}
