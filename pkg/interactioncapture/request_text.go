package interactioncapture

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var ErrUnsupported = errors.New("unsupported text protocol")
var ErrInvalid = errors.New("invalid capture event")

func CanonicalEndpoint(path string) string {
	switch path {
	case "/pg/chat/completions":
		return "/v1/chat/completions"
	case "/v1/chat/completions", "/v1/completions", "/v1/messages", "/v1/responses", "/v1/responses/compact", "/v1/embeddings", "/v1/rerank", "/v1/moderations", "/v1/images/generations", "/v1/images/edits", "/v1/edits", "/v1/audio/transcriptions", "/v1/audio/translations", "/v1/audio/speech", "/v1/videos", "/v1/video/generations", "/v1/videos/generations":
		return path
	case "/tasks/submit", "/kling/v1/videos/text2video", "/kling/v1/videos/image2video", "/jimeng", "/jimeng/":
		return "/tasks/submit"
	}
	if strings.HasPrefix(path, "/v1beta/models/") || strings.HasPrefix(path, "/v1/models/") {
		for _, action := range []string{"generateContent", "streamGenerateContent", "embedContent", "batchEmbedContents"} {
			if strings.HasSuffix(path, ":"+action) {
				return "/v1beta/models/:model:" + action
			}
		}
	}
	if strings.Contains(path, "/mj/submit/") || strings.HasPrefix(path, "/suno/submit/") || (strings.HasPrefix(path, "/v1/videos/") && strings.HasSuffix(path, "/remix")) {
		return "/tasks/submit"
	}
	if strings.HasPrefix(path, "/v1/engines/") && strings.HasSuffix(path, "/embeddings") {
		return "/v1/embeddings"
	}
	return ""
}

func ExtractRequestText(endpoint string, raw []byte) (string, error) {
	if CanonicalEndpoint(endpoint) == "" {
		return "", ErrUnsupported
	}
	var root map[string]any
	if err := common.Unmarshal(raw, &root); err != nil {
		return "", ErrInvalid
	}
	var texts []string
	for _, key := range []string{"system", "systemInstruction", "system_instruction", "instructions", "instruction", "prompt", "negative_prompt", "prefix", "suffix", "messages", "input", "contents", "query", "documents", "tools", "functions", "requests"} {
		if value, ok := root[key]; ok {
			texts = append(texts, extractText(value)...)
		}
	}
	return strings.Join(texts, "\n"), nil
}

func extractText(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, extractText(x)...)
		}
		return out
	case map[string]any:
		kind, _ := v["type"].(string)
		switch kind {
		case "image", "image_url", "input_image", "input_audio", "audio", "file", "input_file", "video", "video_url", "inlineData", "encrypted_reasoning":
			return nil
		}
		var out []string
		for _, key := range []string{"text", "thinking", "reasoning_content", "refusal", "summary", "content", "parts", "instructions", "systemInstruction", "contents", "messages", "input", "output", "tool_calls", "function", "name", "description", "arguments", "partial_json"} {
			if key == "input" && (kind == "tool_use" || kind == "function_call") {
				continue
			}
			if key == "name" {
				if _, isMessage := v["role"]; isMessage {
					continue
				}
			}
			if x, ok := v[key]; ok {
				out = append(out, extractText(x)...)
			}
		}
		for _, key := range []string{"functionCall", "functionResponse"} {
			if fn, ok := v[key].(map[string]any); ok {
				if name, ok := fn["name"].(string); ok {
					out = append(out, name)
				}
				field := "args"
				if key == "functionResponse" {
					field = "response"
				}
				if x, ok := fn[field]; ok {
					if raw, err := common.Marshal(x); err == nil {
						out = append(out, string(raw))
					}
				}
			}
		}
		if kind == "tool_use" || kind == "function_call" {
			if x, ok := v["input"]; ok {
				if _, isString := x.(string); !isString {
					if raw, err := common.Marshal(x); err == nil {
						out = append(out, string(raw))
					}
				}
			}
		}
		return out
	}
	return nil
}
