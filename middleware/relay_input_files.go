package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gorm.io/gorm"
)

// ResolveRelayInputFiles turns references to gateway-owned text files into normal
// user input before token estimation, moderation and upstream serialization.
func ResolveRelayInputFiles(c *gin.Context) {
	owner, enabled := service.RelayInputFileOwner(c)
	if !enabled || !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		c.Next()
		return
	}

	storage, err := common.GetBodyStorage(c)
	if err != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "could not read input", types.ErrorCodeInvalidRequest)
		return
	}
	body, err := storage.Bytes()
	if err != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "could not read input", types.ErrorCodeInvalidRequest)
		return
	}
	input := gjson.GetBytes(body, "input")
	if !input.IsArray() {
		c.Next()
		return
	}

	var references []struct{ path, id string }
	for i, item := range input.Array() {
		if item.Get("type").Str == "input_file" && strings.HasPrefix(item.Get("file_id").Str, model.RelayInputFilePrefix) {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "managed input files must be attached to a user message", types.ErrorCodeInvalidRequest)
			return
		}
		content := item.Get("content")
		if !content.IsArray() {
			continue
		}
		for j, part := range content.Array() {
			id := part.Get("file_id").Str
			if part.Get("type").Str != "input_file" || !strings.HasPrefix(id, model.RelayInputFilePrefix) {
				continue
			}
			if item.Get("role").Str != "user" || (item.Get("type").Str != "" && item.Get("type").Str != "message") ||
				part.Get("file_url").Exists() || part.Get("file_data").Exists() ||
				relaycommon.ValidateResponsesFieldNames(item, "role", "type", "content") != nil ||
				relaycommon.ValidateResponsesFieldNames(part, "type", "file_id", "file_url", "file_data") != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file reference", types.ErrorCodeInvalidRequest)
				return
			}
			if len(references) == 4 {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "at most four managed input files can be attached to one request", types.ErrorCodeInvalidRequest)
				return
			}
			references = append(references, struct{ path, id string }{fmt.Sprintf("%d.content.%d", i, j), id})
		}
	}
	if len(references) == 0 {
		c.Next()
		return
	}
	if err := relaycommon.ValidateResponsesFieldNames(gjson.ParseBytes(body), "input"); err != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file request", types.ErrorCodeInvalidRequest)
		return
	}

	expanded := []byte(input.Raw)
	textByID := make(map[string][]byte, len(references))
	for _, ref := range references {
		text := textByID[ref.id]
		if text == nil {
			if !model.IsRelayInputFileID(ref.id) {
				abortWithOpenAiMessage(c, http.StatusNotFound, "file not found", types.ErrorCodeFileNotFound)
				return
			}
			file, err := owner.Get(c.Request.Context(), ref.id, true)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				abortWithOpenAiMessage(c, http.StatusNotFound, "file not found", types.ErrorCodeFileNotFound)
				return
			}
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "could not access input file storage", types.ErrorCodeFileStorage)
				return
			}
			text, err = common.Marshal(gin.H{"type": "input_text", "text": string(file.Content)})
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "could not encode input file text", types.ErrorCodeFileStorage)
				return
			}
			textByID[ref.id] = text
		}
		expanded, err = sjson.SetRawBytes(expanded, ref.path, text)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file request", types.ErrorCodeInvalidRequest)
			return
		}
	}
	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	if int64(len(body)-len(input.Raw)+len(expanded)) > int64(maxMB)<<20 {
		abortWithOpenAiMessage(c, http.StatusRequestEntityTooLarge, "request exceeds the size limit after expanding input files", types.ErrorCodeReadRequestBodyFailed)
		return
	}
	updated, err := sjson.SetRawBytes(body, "input", expanded)
	if err != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file request", types.ErrorCodeInvalidRequest)
		return
	}
	replacement, err := common.CreateBodyStorage(updated)
	if err != nil {
		abortWithOpenAiMessage(c, http.StatusInternalServerError, "could not prepare input files", types.ErrorCodeFileStorage)
		return
	}
	_ = storage.Close()
	c.Set(common.KeyBodyStorage, replacement)
	c.Request.Body = io.NopCloser(replacement)
	c.Request.ContentLength = replacement.Size()
	c.Request.Header.Set("Content-Length", strconv.FormatInt(replacement.Size(), 10))
	common.SetContextKey(c, constant.ContextKeyRelayInputFileExpanded, true)
	c.Next()
}
