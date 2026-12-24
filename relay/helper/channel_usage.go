package helper

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// AdjustChannelUsageResponse attaches to the actual upstream body, before any
// protocol conversion. Each cumulative report is scaled from its original
// counts, never from previously adjusted usage or the downstream response.
// Legacy Claude-named settings remain compatible with existing channels.
func AdjustChannelUsageResponse(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) {
	if info == nil || info.ChannelMeta == nil || resp == nil || resp.Body == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	if info.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return
	}
	switch info.RelayMode {
	case relayconstant.RelayModeAudioSpeech, relayconstant.RelayModeAudioTranscription, relayconstant.RelayModeAudioTranslation,
		relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits, relayconstant.RelayModeRealtime, relayconstant.RelayModeTokenCount:
		return
	}
	if info.ChannelSetting.GetClaudeCacheTokenMultiplier() == 1 && info.ChannelSetting.GetClaudeInputOutputTokenMultiplier() == 1 {
		return
	}
	if _, attached := resp.Body.(*channelUsageBody); attached {
		return
	}
	body := &channelUsageBody{ReadCloser: resp.Body, context: c, info: info}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") || (info.IsStream && !strings.Contains(resp.Header.Get("Content-Type"), "application/json")) {
		body.scanner = NewStreamScanner(resp.Body)
	}
	resp.Body = body
	resp.ContentLength = -1
	resp.Header.Del("Content-Length")
}

type channelUsageBody struct {
	io.ReadCloser
	context  *gin.Context
	info     *relaycommon.RelayInfo
	scanner  *bufio.Scanner
	pending  []byte
	finished bool
}

func (b *channelUsageBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(b.pending) == 0 {
		if b.finished {
			return 0, io.EOF
		}
		var data string
		if b.scanner != nil {
			if !b.scanner.Scan() {
				b.finished = true
				if err := b.scanner.Err(); err != nil {
					return 0, err
				}
				return 0, io.EOF
			}
			line := b.scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				b.pending = []byte(line + "\n")
				continue
			}
			data = strings.TrimSpace(line[5:])
		} else {
			b.finished = true
			var reader io.Reader = b.ReadCloser
			if b.info.RelayMode == relayconstant.RelayModeGeminiInteractions {
				reader = io.LimitReader(reader, relayconstant.MaxGeminiInteractionResponseBytes+1)
			}
			body, err := io.ReadAll(reader)
			if err != nil {
				return 0, err
			}
			if b.info.RelayMode == relayconstant.RelayModeGeminiInteractions && len(body) > relayconstant.MaxGeminiInteractionResponseBytes {
				return 0, fmt.Errorf("Gemini interaction response is too large")
			}
			data = string(body)
		}
		adjusted, err := adjustChannelUsageJSON(b.context, b.info, data)
		if err != nil {
			b.finished = true
			return 0, err
		}
		if b.scanner != nil {
			adjusted = "data: " + adjusted + "\n"
		}
		b.pending = []byte(adjusted)
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}

func scaleChannelTokenCount(count int64, factor float64) (int64, error) {
	if count < 0 || count > 10_000_000 || factor <= 0 || factor > 100 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return 0, fmt.Errorf("invalid upstream token count")
	}
	return decimal.NewFromInt(count).Mul(decimal.NewFromFloat(factor)).Ceil().IntPart(), nil
}

func adjustChannelUsageJSON(c *gin.Context, info *relaycommon.RelayInfo, data string) (string, error) {
	if !gjson.Valid(data) {
		return data, nil
	}
	root, protocol := "usage", "openai"
	if info.RelayMode == relayconstant.RelayModeGeminiInteractions {
		protocol = "gemini_interactions"
		if gjson.Get(data, "interaction.usage").IsObject() {
			root = "interaction.usage"
		}
	} else if gjson.Get(data, "usageMetadata").IsObject() {
		root, protocol = "usageMetadata", "gemini"
	} else if gjson.Get(data, "response.usage").IsObject() {
		root = "response.usage"
	}
	usage := gjson.Get(data, root)
	if !usage.IsObject() {
		return data, nil
	}
	inputPath, outputPath := "prompt_tokens", "completion_tokens"
	isGeminiUsage := protocol == "gemini" || protocol == "gemini_interactions"
	totalPath, cachePath, toolsPath, thoughtsPath := "total_tokens", "cachedContentTokenCount", "toolUsePromptTokenCount", "thoughtsTokenCount"
	if protocol == "gemini_interactions" {
		inputPath, outputPath = "total_input_tokens", "total_output_tokens"
		cachePath, toolsPath, thoughtsPath = "total_cached_tokens", "total_tool_use_tokens", "total_thought_tokens"
	} else if protocol == "gemini" {
		inputPath, outputPath = "promptTokenCount", "candidatesTokenCount"
		totalPath = "totalTokenCount"
	} else if !usage.Get(inputPath).Exists() {
		// Anthropic exclusive counters are adjusted by its own adapter. They
		// have no total_tokens; never apply the inclusive OpenAI rules to them.
		if !usage.Get("total_tokens").Exists() || !usage.Get("input_tokens").Exists() {
			return data, nil
		}
		inputPath, outputPath = "input_tokens", "output_tokens"
	}
	paths := []string{"prompt_tokens", "completion_tokens", "input_tokens", "output_tokens", "total_tokens", "prompt_cache_hit_tokens",
		"prompt_tokens_details.cached_tokens", "prompt_tokens_details.cached_creation_tokens", "prompt_tokens_details.cache_write_tokens",
		"input_tokens_details.cached_tokens", "input_tokens_details.cached_creation_tokens", "input_tokens_details.cache_write_tokens",
		"prompt_tokens_details.text_tokens", "prompt_tokens_details.audio_tokens", "prompt_tokens_details.image_tokens",
		"input_tokens_details.text_tokens", "input_tokens_details.audio_tokens", "input_tokens_details.image_tokens",
		"completion_tokens_details.text_tokens", "completion_tokens_details.audio_tokens", "completion_tokens_details.image_tokens", "completion_tokens_details.reasoning_tokens",
		"output_tokens_details.text_tokens", "output_tokens_details.audio_tokens", "output_tokens_details.image_tokens", "output_tokens_details.reasoning_tokens"}
	if isGeminiUsage {
		paths = []string{inputPath, outputPath, totalPath, cachePath, toolsPath, thoughtsPath}
	}
	original, adjusted := map[string]int64{}, map[string]int64{}
	ioFactor, cacheFactor := info.ChannelSetting.GetClaudeInputOutputTokenMultiplier(), info.ChannelSetting.GetClaudeCacheTokenMultiplier()
	for _, path := range paths {
		value := usage.Get(path)
		if !value.Exists() || value.Type == gjson.Null {
			continue
		}
		count, err := strconv.ParseInt(value.Raw, 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid upstream token count")
		}
		factor := ioFactor
		if strings.Contains(path, "cached_") || strings.Contains(path, "cache_write") || path == "prompt_cache_hit_tokens" || path == cachePath {
			factor = cacheFactor
		}
		scaled, err := scaleChannelTokenCount(count, factor)
		if err != nil {
			return "", err
		}
		original[path], adjusted[path] = count, scaled
	}
	input, output := original[inputPath], original[outputPath]
	cacheRead, cacheWrite := int64(0), int64(0)
	for _, path := range []string{"prompt_cache_hit_tokens", "prompt_tokens_details.cached_tokens", "input_tokens_details.cached_tokens", cachePath} {
		cacheRead = max(cacheRead, original[path])
	}
	for _, path := range []string{"prompt_tokens_details.cached_creation_tokens", "prompt_tokens_details.cache_write_tokens", "input_tokens_details.cached_creation_tokens", "input_tokens_details.cache_write_tokens"} {
		cacheWrite = max(cacheWrite, original[path])
	}
	if isGeminiUsage {
		if protocol == "gemini" {
			input += original[toolsPath]
		}
		output += original[thoughtsPath]
		if output == 0 && original[totalPath] > input {
			output = original[totalPath] - input
		}
	} else if info.ChannelType == constant.ChannelTypeXai {
		// xAI may report visible output separately from reasoning, while the
		// aggregate includes both. Normalize only that documented identity;
		// OpenAI-style reports that already include reasoning stay unchanged.
		reasoningPath := "completion_tokens_details.reasoning_tokens"
		if outputPath == "output_tokens" {
			reasoningPath = "output_tokens_details.reasoning_tokens"
		}
		reasoning := original[reasoningPath]
		if original[totalPath] == input+output+reasoning {
			output += reasoning
		}
	}
	// OpenAI requires a complete report. Gemini also accepts its explicit
	// input/output components without an aggregate. Empty reports retain the
	// estimation path; a multiplier is not evidence of authoritative usage.
	if input+output == 0 {
		return data, nil
	}
	if !isGeminiUsage && (original[totalPath] == 0 || original[totalPath] != input+output) {
		return data, nil
	}
	if cacheRead+cacheWrite > input {
		return "", fmt.Errorf("invalid upstream cache token count")
	}
	ordinary, err := scaleChannelTokenCount(input-cacheRead-cacheWrite, ioFactor)
	if err != nil {
		return "", err
	}
	read, err := scaleChannelTokenCount(cacheRead, cacheFactor)
	if err != nil {
		return "", err
	}
	write, err := scaleChannelTokenCount(cacheWrite, cacheFactor)
	if err != nil {
		return "", err
	}
	adjustedInput := ordinary + read + write
	adjustedOutput, err := scaleChannelTokenCount(output, ioFactor)
	if err != nil {
		return "", err
	}
	if isGeminiUsage {
		adjusted[toolsPath] = min(adjusted[toolsPath], adjustedInput)
		adjusted[inputPath] = adjustedInput
		if protocol == "gemini" {
			adjusted[inputPath] -= adjusted[toolsPath]
		}
		if _, exists := original[outputPath]; exists {
			adjusted[outputPath] = adjustedOutput - adjusted[thoughtsPath]
		}
		for _, field := range []string{"promptTokensDetails", "toolUsePromptTokensDetails", "candidatesTokensDetails"} {
			for index, detail := range usage.Get(field).Array() {
				path := fmt.Sprintf("%s.%d.tokenCount", field, index)
				value := detail.Get("tokenCount")
				if !value.Exists() {
					continue
				}
				count, parseErr := strconv.ParseInt(value.Raw, 10, 64)
				if parseErr != nil {
					return "", fmt.Errorf("invalid upstream token count")
				}
				scaled, scaleErr := scaleChannelTokenCount(count, ioFactor)
				if scaleErr != nil {
					return "", scaleErr
				}
				limit := adjustedInput
				if field == "candidatesTokensDetails" {
					limit = adjustedOutput
				}
				original[path], adjusted[path] = count, min(scaled, limit)
			}
		}
	} else {
		for _, field := range []string{"prompt_tokens", "input_tokens"} {
			if original[field] > 0 || field == inputPath {
				adjusted[field] = adjustedInput
			}
		}
		for _, field := range []string{"completion_tokens", "output_tokens"} {
			if original[field] > 0 || field == outputPath {
				adjusted[field] = adjustedOutput
			}
		}
		for path, count := range adjusted {
			if strings.HasPrefix(path, "prompt_tokens_details.") || strings.HasPrefix(path, "input_tokens_details.") {
				adjusted[path] = min(count, adjustedInput)
			}
			if strings.HasPrefix(path, "completion_tokens_details.") || strings.HasPrefix(path, "output_tokens_details.") {
				adjusted[path] = min(count, adjustedOutput)
			}
		}
	}
	adjusted[totalPath] = adjustedInput + adjustedOutput
	for path, count := range adjusted {
		data, err = sjson.Set(data, root+"."+path, count)
		if err != nil {
			return "", err
		}
	}
	audit, ok := common.GetContextKeyType[map[string]any](c, constant.ContextKeyClaudeUsageAdjustment)
	if !ok {
		audit = map[string]any{"channel_id": info.ChannelId, "protocol": protocol, "scope": "cache,input_output", "multiplier": cacheFactor, "input_output_multiplier": ioFactor, "upstream": map[string]any{}, "adjusted": map[string]any{}}
	}
	audit["upstream"].(map[string]any)[root] = original
	audit["adjusted"].(map[string]any)[root] = adjusted
	common.SetContextKey(c, constant.ContextKeyClaudeUsageAdjustment, audit)
	info.UsageAdjustmentMaxTokens = int(math.Ceil(10_000_000*max(ioFactor, cacheFactor))) + 2
	return data, nil
}
