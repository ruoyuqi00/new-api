package middleware

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

// ResolveClaudeInputFiles materializes only files owned by the current Key.
// Claude receives inline PDF or image data, so retries don't depend on upstream
// file storage or the credentials used by the first channel.
func ResolveClaudeInputFiles(c *gin.Context) {
	owner, enabled := service.ClaudeInputFileOwner(c)
	if !enabled || !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		c.Next()
		return
	}
	fail := func(status int, kind, message string) {
		c.AbortWithStatusJSON(status, gin.H{"type": "error", "error": types.ClaudeError{Type: kind, Message: message}, "request_id": c.GetString(common.RequestIdKey)})
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		if common.IsRequestBodyTooLargeError(err) {
			fail(http.StatusRequestEntityTooLarge, "request_too_large", "the message exceeds the request size limit")
		} else {
			fail(http.StatusBadRequest, "invalid_request_error", "could not read the message")
		}
		return
	}
	body, err := storage.Bytes()
	if err != nil {
		fail(http.StatusInternalServerError, "api_error", "could not read the message")
		return
	}

	type reference struct {
		start, end int
		id, kind   string
	}
	var refs []reference
	messages := gjson.GetBytes(body, "messages")
	for _, message := range messages.Array() {
		for _, block := range message.Get("content").Array() {
			source := block.Get("source")
			id := source.Get("file_id").Str
			if !strings.HasPrefix(id, model.ClaudeInputFilePrefix) {
				if strings.HasPrefix(block.Get("file_id").Str, model.ClaudeInputFilePrefix) {
					fail(http.StatusBadRequest, "invalid_request_error", "use an uploaded file as a document or image source")
					return
				}
				continue
			}
			kind := block.Get("type").Str
			if message.Get("role").Str != "user" || (kind != "document" && kind != "image") ||
				source.Get("type").Str != "file" {
				fail(http.StatusBadRequest, "invalid_request_error", "use an uploaded file as a user document or image source")
				return
			}
			if !model.IsClaudeInputFileID(id) {
				fail(http.StatusNotFound, "not_found_error", "file not found")
				return
			}
			refs = append(refs, reference{source.Index, source.Index + len(source.Raw), id, kind})
		}
	}
	if len(refs) == 0 {
		c.Next()
		return
	}
	if !gjson.ValidBytes(body) {
		fail(http.StatusBadRequest, "invalid_request_error", "invalid message JSON")
		return
	}

	// The upstream limit applies to the expanded JSON, including base64.
	maxBody := int64(128 << 20)
	if constant.MaxRequestBodyMB > 0 {
		maxBody = min(maxBody, int64(constant.MaxRequestBodyMB)<<20)
	}
	var expanded bytes.Buffer
	cached := make(map[[2]string][]byte)
	cursor := 0
	for _, ref := range refs {
		if ref.start < cursor || ref.end > len(body) {
			fail(http.StatusBadRequest, "invalid_request_error", "invalid file source")
			return
		}
		// Replacement removes the old source object, including the local ID.
		remaining := maxBody - int64(expanded.Len()+(ref.start-cursor)+(len(body)-ref.end))
		cacheKey := [2]string{ref.id, ref.kind}
		source, exists := cached[cacheKey]
		var err error
		if !exists {
			source, err = readClaudeInputFileSource(c.Request.Context(), owner, ref.id, ref.kind, remaining)
		}
		if err == nil && int64(len(source)) > remaining {
			err = common.ErrRequestBodyTooLarge
		}
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			fail(http.StatusNotFound, "not_found_error", "file not found")
		case errors.Is(err, common.ErrRequestBodyTooLarge):
			fail(http.StatusRequestEntityTooLarge, "request_too_large", "the message exceeds the request size limit after expanding files")
		case errors.Is(err, errManagedFileType):
			fail(http.StatusBadRequest, "invalid_request_error", "uploaded file type does not match the message block")
		case err != nil:
			fail(http.StatusInternalServerError, "api_error", "could not access file storage")
		default:
			cached[cacheKey] = source
			expanded.Write(body[cursor:ref.start])
			expanded.Write(source)
			cursor = ref.end
			continue
		}
		return
	}
	expanded.Write(body[cursor:])
	replacement, err := common.CreateBodyStorage(expanded.Bytes())
	if err != nil {
		fail(http.StatusInternalServerError, "api_error", "could not prepare the message")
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

func readClaudeInputFileSource(ctx context.Context, owner model.RelayInputFileOwner, id, kind string, remaining int64) ([]byte, error) {
	var content bytes.Buffer
	var encoder io.WriteCloser
	err := owner.CopyContent(ctx, id, func(file *model.RelayInputFile) (io.Writer, error) {
		mediaType := service.ClaudeInputFileMIME(path.Ext(file.Filename))
		if mediaType == "" || (kind == "image") != strings.HasPrefix(mediaType, "image/") {
			return nil, errManagedFileType
		}
		if mediaType == "text/plain" {
			if int64(file.Size) > remaining {
				return nil, common.ErrRequestBodyTooLarge
			}
			content.Grow(file.Size)
			return &content, nil
		}
		prefix := `{"type":"base64","media_type":"` + mediaType + `","data":"`
		size := len(prefix) + base64.StdEncoding.EncodedLen(file.Size) + len(`"}`)
		if int64(size) > remaining {
			return nil, common.ErrRequestBodyTooLarge
		}
		content.Grow(size)
		content.WriteString(prefix)
		encoder = base64.NewEncoder(base64.StdEncoding, &content)
		return encoder, nil
	})
	if err != nil {
		return nil, err
	}
	if encoder != nil {
		if err := encoder.Close(); err != nil {
			return nil, err
		}
		content.WriteString(`"}`)
		return content.Bytes(), nil
	}
	// Reuse the escaped-text size check before allocating the JSON source.
	if !managedFileTextFits(content.Bytes(), remaining-int64(len(`{"media_type":"text/plain"}`))) {
		return nil, common.ErrRequestBodyTooLarge
	}
	return common.Marshal(gin.H{"type": "text", "media_type": "text/plain", "data": content.String()})
}
