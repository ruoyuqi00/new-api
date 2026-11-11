package claude

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const claudeProviderMetadataErrorCode types.ErrorCode = "upstream_response_metadata_invalid"

func claudeMetadataPayloadField(path, name string, contentDelta bool) bool {
	if (path == "$" || path == "$.message") && (name == "content" || name == "content_block") {
		return true
	}
	if path == "$.delta" && contentDelta {
		switch name {
		case "text", "thinking", "signature", "partial_json", "citation":
			return true
		}
	}
	return false
}

// Remove vendor-named extensions, preserving raw content and usage values.
// Standard fields with an unexpected provider value still go through validation.
func filterClaudeProviderExtensionFields(value gjson.Result, path string, contentDelta bool) (string, []string) {
	if !value.IsObject() && !value.IsArray() {
		return value.Raw, nil
	}
	type field struct{ key, raw string }
	var fields []field
	var removed []string
	value.ForEach(func(key, child gjson.Result) bool {
		name := key.String()
		childPath := path + "." + name
		if value.IsObject() {
			lowerName := strings.ToLower(name)
			if strings.Contains(lowerName, "kiro") || strings.Contains(lowerName, "deepseek") {
				removed = append(removed, childPath)
				return true
			}
		}
		raw := child.Raw
		if !claudeMetadataPayloadField(path, name, contentDelta) {
			var paths []string
			raw, paths = filterClaudeProviderExtensionFields(child, childPath, contentDelta)
			removed = append(removed, paths...)
		}
		fields = append(fields, field{key.Raw, raw})
		return true
	})
	if len(removed) == 0 {
		return value.Raw, nil
	}
	var cleaned strings.Builder
	cleaned.Grow(len(value.Raw))
	if value.IsObject() {
		cleaned.WriteByte('{')
	} else {
		cleaned.WriteByte('[')
	}
	for i, field := range fields {
		if i > 0 {
			cleaned.WriteByte(',')
		}
		if value.IsObject() {
			cleaned.WriteString(field.key)
			cleaned.WriteByte(':')
		}
		cleaned.WriteString(field.raw)
	}
	if value.IsObject() {
		cleaned.WriteByte('}')
	} else {
		cleaned.WriteByte(']')
	}
	return cleaned.String(), removed
}

func removeClaudeProviderExtensionFields(c *gin.Context, info *relaycommon.RelayInfo, data string) string {
	// Leave malformed input to the normal JSON parser instead of repairing it.
	if !gjson.Valid(data) {
		return data
	}
	value := gjson.Parse(data)
	cleaned, removed := filterClaudeProviderExtensionFields(value, "$", value.Get("type").String() == "content_block_delta")
	if len(removed) == 0 {
		return data
	}
	logger.LogWarn(c, fmt.Sprintf("removed private provider extension fields from Claude response metadata (channel #%d, fields=%q)", info.ChannelId, removed))
	return cleaned
}

// Response metadata must not expose private provider identifiers. Content,
// tool arguments and signed thinking data are payload, not provider metadata.
func claudePrivateProviderMetadataPath(value gjson.Result, path string, contentDelta bool) string {
	if value.Type == gjson.String {
		text := strings.ToLower(value.String())
		if strings.Contains(text, "kiro") || strings.Contains(text, "deepseek") {
			return path
		}
	}
	if !value.IsObject() && !value.IsArray() {
		return ""
	}
	var found string
	value.ForEach(func(key, child gjson.Result) bool {
		name := key.String()
		if claudeMetadataPayloadField(path, name, contentDelta) {
			return true
		}
		childPath := path + "." + name
		lowerName := strings.ToLower(name)
		if strings.Contains(lowerName, "kiro") || strings.Contains(lowerName, "deepseek") {
			found = childPath
			return false
		}
		found = claudePrivateProviderMetadataPath(child, childPath, contentDelta)
		return found == ""
	})
	return found
}

func validateClaudeResponseMetadata(c *gin.Context, info *relaycommon.RelayInfo, data string) *types.NewAPIError {
	value := gjson.Parse(data)
	path := claudePrivateProviderMetadataPath(value, "$", value.Get("type").String() == "content_block_delta")
	if path == "" {
		return nil
	}
	// CaptureActualResponseModelJSON runs before this check. Retain that original
	// declaration internally; never relabel an unexpected model as Claude.
	logger.LogWarn(c, fmt.Sprintf("blocked private provider identifier in Claude response metadata (channel #%d, field=%q, original_model=%q)", info.ChannelId, path, info.ActualResponseModel))
	return types.NewErrorWithStatusCode(fmt.Errorf("invalid upstream response metadata"),
		claudeProviderMetadataErrorCode, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
}

func validateClaudeResponseIdentity(c *gin.Context, info *relaycommon.RelayInfo, id, model string) *types.NewAPIError {
	metadata, err := common.Marshal(map[string]string{"id": id, "model": model})
	if err != nil {
		return types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	return validateClaudeResponseMetadata(c, info, string(metadata))
}
