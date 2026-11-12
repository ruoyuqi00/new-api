package dto

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
)

// Keep schema JSON opaque so decoding a request does not reorder its properties.
// The public fields still accept maps for adapters that construct requests in Go.
func (f *FunctionRequest) UnmarshalJSON(data []byte) error {
	type alias FunctionRequest
	aux := struct {
		*alias
		Parameters json.RawMessage `json:"parameters"`
	}{alias: (*alias)(f)}
	if err := common.Unmarshal(data, &aux); err != nil {
		return err
	}
	f.ExtraFields = nil
	if err := common.Unmarshal(data, &f.ExtraFields); err != nil {
		return err
	}
	for _, key := range []string{"name", "description", "parameters", "arguments", "strict"} {
		delete(f.ExtraFields, key)
	}
	if len(aux.Parameters) > 0 && common.GetJsonType(aux.Parameters) != "null" {
		f.Parameters = aux.Parameters
	} else {
		f.Parameters = nil
	}
	return nil
}

func marshalToolFields(value any, extra map[string]json.RawMessage, omitFunction bool) ([]byte, error) {
	data, err := common.Marshal(value)
	if err != nil || len(extra) == 0 && !omitFunction {
		return data, err
	}
	var fields map[string]json.RawMessage
	if err := common.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for key, raw := range extra {
		if _, exists := fields[key]; !exists {
			fields[key] = raw
		}
	}
	if omitFunction {
		delete(fields, "function")
	}
	return common.Marshal(fields)
}

func (f FunctionRequest) MarshalJSON() ([]byte, error) {
	type alias FunctionRequest
	return marshalToolFields(alias(f), f.ExtraFields, false)
}

func (t *ToolCallRequest) UnmarshalJSON(data []byte) error {
	type alias ToolCallRequest
	if err := common.Unmarshal(data, (*alias)(t)); err != nil {
		return err
	}
	t.ExtraFields = nil
	if err := common.Unmarshal(data, &t.ExtraFields); err != nil {
		return err
	}
	for _, key := range []string{"id", "type", "function", "custom"} {
		delete(t.ExtraFields, key)
	}
	return nil
}

func (t ToolCallRequest) MarshalJSON() ([]byte, error) {
	type alias ToolCallRequest
	return marshalToolFields(alias(t), t.ExtraFields, t.Type != "" && t.Type != "function")
}

func (t *Tool) UnmarshalJSON(data []byte) error {
	type alias Tool
	aux := struct {
		*alias
		InputSchema json.RawMessage `json:"input_schema"`
	}{alias: (*alias)(t)}
	if err := common.Unmarshal(data, &aux); err != nil {
		return err
	}
	if len(aux.InputSchema) > 0 && common.GetJsonType(aux.InputSchema) != "null" {
		t.InputSchema = aux.InputSchema
	} else {
		t.InputSchema = nil
	}
	return nil
}

func (f *FormatJsonSchema) UnmarshalJSON(data []byte) error {
	type alias FormatJsonSchema
	aux := struct {
		*alias
		Schema json.RawMessage `json:"schema"`
	}{alias: (*alias)(f)}
	if err := common.Unmarshal(data, &aux); err != nil {
		return err
	}
	if len(aux.Schema) > 0 && common.GetJsonType(aux.Schema) != "null" {
		f.Schema = aux.Schema
	} else {
		f.Schema = nil
	}
	return nil
}

func (c *ClaudeRequest) UnmarshalJSON(data []byte) error {
	type alias ClaudeRequest
	aux := struct {
		*alias
		Tools json.RawMessage `json:"tools"`
	}{alias: (*alias)(c)}
	if err := common.Unmarshal(data, &aux); err != nil {
		return err
	}
	if len(aux.Tools) > 0 && common.GetJsonType(aux.Tools) != "null" {
		c.Tools = aux.Tools
	} else {
		c.Tools = nil
	}
	return nil
}
