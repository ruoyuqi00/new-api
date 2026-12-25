package common

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
)

// GeminiToolRequirements inspects declarations only. A function's argument
// schema and past tool results can contain arbitrary names or data.
func GeminiToolRequirements(body []byte, interactions bool) (dto.GeminiToolRequirements, error) {
	var required dto.GeminiToolRequirements
	if !interactions && !gjson.GetBytes(body, "tools").Exists() {
		return required, nil
	}
	root := gjson.ParseBytes(body)
	if err := ValidateResponsesFieldNames(root, "tools"); err != nil {
		return required, err
	}
	tools := root.Get("tools")
	if !tools.Exists() || tools.Type == gjson.Null {
		return required, nil
	}
	if !tools.IsArray() && (interactions || !tools.IsObject()) {
		return required, errors.New("invalid Gemini tools")
	}
	for _, tool := range tools.Array() {
		if !tool.IsObject() {
			return required, errors.New("invalid Gemini tool declaration")
		}
		if interactions || tool.Get("type").Exists() {
			if err := ValidateResponsesFieldNames(tool, "type"); err != nil {
				return required, err
			}
			switch tool.Get("type").Str {
			case "function", "code_execution", "url_context":
			case "google_search":
				required.GoogleSearch = true
			case "google_maps":
				required.GoogleMaps = true
			case "file_search":
				if err := addGeminiFileStores(&required, tool); err != nil {
					return required, err
				}
			default:
				if interactions {
					return required, errors.New("unsupported Gemini Interactions tool")
				}
			}
			if interactions {
				continue
			}
		}
		var toolErr error
		tool.ForEach(func(key, value gjson.Result) bool {
			switch strings.ToLower(strings.ReplaceAll(key.Str, "_", "")) {
			case "googlesearch", "googlesearchretrieval", "enterprisewebsearch":
				required.GoogleSearch = true
			case "googlemaps":
				required.GoogleMaps = true
			case "filesearch":
				toolErr = addGeminiFileStores(&required, value)
			}
			return toolErr == nil
		})
		if toolErr != nil {
			return required, toolErr
		}
	}
	return required, nil
}

func addGeminiFileStores(required *dto.GeminiToolRequirements, tool gjson.Result) error {
	if err := ValidateResponsesFieldNames(tool, "fileSearchStoreNames", "file_search_store_names"); err != nil {
		return err
	}
	stores, alias := tool.Get("fileSearchStoreNames"), tool.Get("file_search_store_names")
	if alias.Exists() {
		if stores.Exists() {
			return errors.New("ambiguous Gemini file search stores")
		}
		stores = alias
	}
	if !stores.IsArray() || len(stores.Array()) == 0 {
		return errors.New("Gemini file search requires explicit store names")
	}
	for _, store := range stores.Array() {
		if store.Type != gjson.String || !dto.ValidGeminiFileSearchStore(store.Str) {
			return errors.New("expected a Gemini fileSearchStores resource name")
		}
		required.FileSearchStores = append(required.FileSearchStores, store.Str)
	}
	return nil
}
