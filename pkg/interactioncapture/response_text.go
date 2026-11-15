package interactioncapture

import (
	"bufio"
	"bytes"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

func ExtractResponseText(endpoint, contentType string, body []byte) (string, Usage, error) {
	if CanonicalEndpoint(endpoint) == "" {
		return "", Usage{}, ErrUnsupported
	}
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		return extractStream(body)
	}
	if !strings.Contains(strings.ToLower(contentType), "json") {
		return "", Usage{}, ErrUnsupported
	}
	var root map[string]any
	if err := common.Unmarshal(body, &root); err != nil {
		return "", Usage{}, ErrUnsupported
	}
	return responseNode(root)
}

func responseNode(root map[string]any) (string, Usage, error) {
	var out []string
	known := false
	for _, key := range []string{"choices", "output", "content", "candidates", "text", "results"} {
		value, ok := root[key]
		if !ok {
			continue
		}
		known = true
		if key == "choices" {
			if choices, ok := value.([]any); ok {
				for _, x := range choices {
					if c, ok := x.(map[string]any); ok {
						for _, k := range []string{"message", "delta", "text"} {
							out = append(out, extractText(c[k])...)
						}
					}
				}
			}
		} else {
			out = append(out, extractText(value)...)
		}
	}
	if !known {
		return "", readUsage(root), ErrUnsupported
	}
	return strings.Join(out, "\n"), readUsage(root), nil
}

func readUsage(root map[string]any) Usage {
	var u Usage
	if x, ok := root["usage"].(map[string]any); ok {
		for _, k := range []string{"prompt_tokens", "input_tokens"} {
			if n, ok := x[k].(float64); ok {
				u.PromptTokens = int(n)
			}
		}
		for _, k := range []string{"completion_tokens", "output_tokens"} {
			if n, ok := x[k].(float64); ok {
				u.CompletionTokens = int(n)
			}
		}
	}
	if x, ok := root["usageMetadata"].(map[string]any); ok {
		if n, ok := x["promptTokenCount"].(float64); ok {
			u.PromptTokens = int(n)
		}
		if n, ok := x["candidatesTokenCount"].(float64); ok {
			u.CompletionTokens = int(n)
		}
	}
	return u
}

func extractStream(body []byte) (string, Usage, error) {
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 4096), len(body)+1)
	var output, payload strings.Builder
	var finalSnapshot string
	var usage Usage
	customInputs := map[any]*strings.Builder{}
	parsed := false
	process := func() error {
		data := strings.TrimSpace(payload.String())
		payload.Reset()
		if data == "" || data == "[DONE]" {
			return nil
		}
		var root map[string]any
		if common.Unmarshal([]byte(data), &root) != nil {
			return ErrUnsupported
		}
		parsed = true
		kind, _ := root["type"].(string)
		switch kind {
		case "response.created", "response.queued", "response.in_progress", "response.metadata",
			"response.output_item.added", "response.output_item.done", "response.content_part.added", "response.content_part.done",
			"response.reasoning_summary_part.added", "response.reasoning_summary_part.done",
			"response.output_text.done", "response.refusal.done", "response.function_call_arguments.done",
			"response.reasoning_summary_text.done", "response.reasoning_text.done", "codex.rate_limits", "ping":
			return nil
		}
		usageNode := root
		switch kind {
		case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error":
			if response, ok := root["response"].(map[string]any); ok {
				usageNode = response
			}
		case "message_start":
			if message, ok := root["message"].(map[string]any); ok {
				usageNode = message
			}
		}
		u := readUsage(usageNode)
		if u.PromptTokens > 0 {
			usage.PromptTokens = u.PromptTokens
		}
		if u.CompletionTokens > 0 {
			usage.CompletionTokens = u.CompletionTokens
		}
		switch kind {
		case "response.custom_tool_call_input.delta", "response.custom_tool_call_input.done":
			index, indexed := root["output_index"].(float64)
			if indexed && (index < 0 || index != float64(int64(index))) {
				return ErrUnsupported
			}
			itemID, _ := root["item_id"].(string)
			if !indexed && itemID == "" {
				return ErrUnsupported
			}
			var input *strings.Builder
			if indexed {
				input = customInputs[index]
			}
			if itemID != "" {
				prior := customInputs[itemID]
				if input != nil && prior != nil && input != prior {
					return ErrUnsupported
				}
				if prior != nil {
					input = prior
				}
			}
			if input == nil {
				input = &strings.Builder{}
			}
			if indexed {
				customInputs[index] = input
			}
			if itemID != "" {
				customInputs[itemID] = input
			}
			field := "delta"
			if kind == "response.custom_tool_call_input.done" {
				field = "input"
			}
			text, ok := root[field].(string)
			if !ok {
				return ErrUnsupported
			}
			if kind == "response.custom_tool_call_input.done" {
				if !strings.HasPrefix(text, input.String()) {
					return ErrUnsupported
				}
				text = text[input.Len():]
			}
			input.WriteString(text)
			output.WriteString(text)
			return nil
		case "response.output_text.delta", "response.refusal.delta", "response.function_call_arguments.delta", "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if s, ok := root["delta"].(string); ok {
				output.WriteString(s)
			}
			return nil
		case "content_block_delta":
			output.WriteString(strings.Join(extractText(root["delta"]), ""))
			return nil
		case "content_block_start":
			output.WriteString(strings.Join(extractText(root["content_block"]), ""))
			return nil
		case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error":
			if r, ok := root["response"].(map[string]any); ok {
				finalSnapshot, _, _ = responseNode(r)
			}
			return nil
		case "message_start", "message_delta", "message_stop", "content_block_stop":
			return nil
		}
		if kind != "" {
			return ErrUnsupported
		}
		text, _, err := responseNode(root)
		if err != nil {
			return err
		}
		output.WriteString(text)
		return nil
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := process(); err != nil {
				return "", usage, err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			if payload.Len() > 0 {
				payload.WriteByte('\n')
			}
			payload.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if scanner.Err() != nil {
		return "", usage, ErrUnsupported
	}
	if err := process(); err != nil {
		return "", usage, err
	}
	if !parsed {
		return "", usage, ErrUnsupported
	}
	if output.Len() == 0 {
		return finalSnapshot, usage, nil
	}
	return output.String(), usage, nil
}
