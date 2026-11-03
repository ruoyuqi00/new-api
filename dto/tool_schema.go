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
	if len(aux.Parameters) > 0 && common.GetJsonType(aux.Parameters) != "null" {
		f.Parameters = aux.Parameters
	} else {
		f.Parameters = nil
	}
	return nil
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
