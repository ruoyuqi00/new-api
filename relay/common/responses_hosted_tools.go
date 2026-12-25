package common

import (
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
)

// ResponsesHostedToolRequirements reads the tool capabilities needed by an inline
// Responses request. File search uses explicitly granted, shared vector stores.
func ResponsesHostedToolRequirements(body []byte) (required, stores []string, err error) {
	names := []string{"tools", "tool_choice", "input", "store", "previous_response_id", "conversation", "prompt", "background"}
	if err := ValidateResponsesFieldNames(gjson.ParseBytes(body), names...); err != nil {
		return nil, nil, err
	}
	fields := gjson.GetManyBytes(body, names...)
	add := func(tool string) {
		switch tool {
		case dto.BuildInToolWebSearch, dto.BuildInToolWebSearchPreview, dto.BuildInToolFileSearch, dto.BuildInToolCodeInterpreter, "image_generation", "shell":
			if !slices.Contains(required, tool) {
				required = append(required, tool)
			}
		}
	}

	for _, tool := range fields[0].Array() {
		if err := ValidateResponsesFieldNames(tool, "type", "vector_store_ids", "container", "environment"); err != nil {
			return nil, nil, err
		}
		toolType := tool.Get("type").Str
		if toolType == "shell" {
			environment := tool.Get("environment")
			if err := ValidateResponsesFieldNames(environment, "type", "file_ids", "skills", "network_policy", "memory_limit"); err != nil {
				return nil, nil, err
			}
			switch environment.Get("type").Str {
			case "local":
				continue
			case "container_auto":
				if environment.Get("file_ids").Exists() || environment.Get("skills").Exists() ||
					environment.Get("network_policy").Exists() || (environment.Get("memory_limit").Exists() && environment.Get("memory_limit").Str != "1g") {
					return nil, nil, errors.New("hosted shell requires an isolated automatic container without files or network access")
				}
			default:
				return nil, nil, errors.New("shell requires a local environment or a new automatic container")
			}
		}
		add(toolType)
		if toolType == dto.BuildInToolCodeInterpreter {
			container := tool.Get("container")
			if err := ValidateResponsesFieldNames(container, "type", "memory_limit", "file_ids"); err != nil {
				return nil, nil, err
			}
			memory := container.Get("memory_limit")
			files := container.Get("file_ids")
			if !container.IsObject() || container.Get("type").Str != "auto" ||
				(memory.Exists() && memory.Str != "1g") ||
				(files.Exists() && (!files.IsArray() || len(files.Array()) != 0)) {
				return nil, nil, errors.New("code_interpreter requires a new automatic 1 GB container without upstream files")
			}
		}
		if toolType != dto.BuildInToolFileSearch {
			continue
		}
		ids := tool.Get("vector_store_ids")
		if !ids.IsArray() || len(ids.Array()) == 0 {
			return nil, nil, errors.New("file_search requires an explicit vector_store_ids array")
		}
		for _, id := range ids.Array() {
			if id.Type != gjson.String || strings.TrimSpace(id.Str) == "" {
				return nil, nil, errors.New("file_search vector_store_ids must contain non-empty strings")
			}
			if !slices.Contains(stores, id.Str) {
				stores = append(stores, id.Str)
			}
		}
	}

	choice := fields[1]
	if err := ValidateResponsesFieldNames(choice, "type", "tools"); err != nil {
		return nil, nil, err
	}
	// Shell execution mode is defined by the declaration, not tool_choice.
	if choice.Get("type").Str != "shell" {
		add(choice.Get("type").Str)
	}
	for _, tool := range choice.Get("tools").Array() {
		if err := ValidateResponsesFieldNames(tool, "type"); err != nil {
			return nil, nil, err
		}
		if tool.Get("type").Str != "shell" {
			add(tool.Get("type").Str)
		}
	}

	hasItemReference := false
	codeInterpreter := slices.Contains(required, dto.BuildInToolCodeInterpreter)
	inlineText := fields[2].Type == gjson.String || fields[2].IsArray()
	if fields[2].IsArray() {
		for _, item := range fields[2].Array() {
			if err := ValidateResponsesFieldNames(item, "type"); err != nil {
				return nil, nil, err
			}
			if (codeInterpreter || slices.Contains(required, "shell")) && !isInlineResponsesTextMessage(item) {
				inlineText = false
			}
			switch item.Get("type").Str {
			case "item_reference":
				hasItemReference = true
			case dto.BuildInCallFileSearchCall:
				add(dto.BuildInToolFileSearch)
			case dto.BuildInCallWebSearchCall:
				if !slices.Contains(required, dto.BuildInToolWebSearch) && !slices.Contains(required, dto.BuildInToolWebSearchPreview) {
					add(dto.BuildInToolWebSearch)
				}
			}
		}
	}

	if (codeInterpreter || slices.Contains(required, "shell")) &&
		(fields[3].Type != gjson.False || fields[4].Str != "" ||
			fields[5].Type != gjson.Null || fields[6].Type != gjson.Null ||
			(fields[7].Type != gjson.Null && fields[7].Type != gjson.False) || !inlineText) {
		return nil, nil, errors.New("code_interpreter or hosted shell requires inline text, store: false and no prior container or response")
	}

	if slices.Contains(required, dto.BuildInToolFileSearch) {
		if len(stores) == 0 || fields[3].Type != gjson.False || fields[4].Str != "" ||
			fields[5].Type != gjson.Null || fields[6].Type != gjson.Null || hasItemReference {
			return nil, nil, errors.New("file_search requires explicit vector_store_ids, inline input and store: false")
		}
	}
	return required, stores, nil
}

func isInlineResponsesTextMessage(item gjson.Result) bool {
	if ValidateResponsesFieldNames(item, "content") != nil {
		return false
	}
	if kind := item.Get("type").Str; kind != "" && kind != "message" {
		return false
	}
	content := item.Get("content")
	if content.Type == gjson.String {
		return true
	}
	if !content.IsArray() {
		return false
	}
	for _, part := range content.Array() {
		if part.Get("type").Str != "input_text" || ValidateResponsesFieldNames(part, "type") != nil {
			return false
		}
	}
	return true
}

// ValidateResponsesFieldNames rejects ambiguous fields that could be interpreted differently by gateways and providers.
func ValidateResponsesFieldNames(object gjson.Result, fields ...string) error {
	if !object.IsObject() {
		return nil
	}
	seen := make(map[string]struct{}, len(fields))
	var err error
	object.ForEach(func(key, _ gjson.Result) bool {
		for _, name := range fields {
			if !strings.EqualFold(key.Str, name) {
				continue
			}
			_, duplicate := seen[name]
			if key.Str != name || duplicate {
				err = errors.New("invalid or duplicate Responses field: " + key.Str)
				return false
			}
			seen[name] = struct{}{}
			break
		}
		return true
	})
	return err
}
