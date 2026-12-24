package middleware

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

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

var errManagedFileType = errors.New("managed file type does not match the input part")

// ResolveRelayInputFiles expands gateway-owned files before moderation, token
// estimation, and upstream serialization.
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

	var references []struct{ path, id, kind string }
	for i, item := range input.Array() {
		if kind := item.Get("type").Str; (kind == "input_file" || kind == "input_audio") &&
			strings.HasPrefix(item.Get("file_id").Str, model.RelayInputFilePrefix) {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "managed input files must be attached to a user message", types.ErrorCodeInvalidRequest)
			return
		}
		content := item.Get("content")
		if !content.IsArray() {
			continue
		}
		for j, part := range content.Array() {
			id := part.Get("file_id").Str
			kind := part.Get("type").Str
			if (kind != "input_file" && kind != "input_audio") || !strings.HasPrefix(id, model.RelayInputFilePrefix) {
				continue
			}
			if item.Get("role").Str != "user" || (item.Get("type").Str != "" && item.Get("type").Str != "message") ||
				part.Get("file_url").Exists() || part.Get("file_data").Exists() || part.Get("audio_url").Exists() ||
				relaycommon.ValidateResponsesFieldNames(item, "role", "type", "content") != nil ||
				relaycommon.ValidateResponsesFieldNames(part, "type", "file_id", "file_url", "file_data", "audio_url") != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file reference", types.ErrorCodeInvalidRequest)
				return
			}
			if len(references) == 4 {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "at most four managed input files can be attached to one request", types.ErrorCodeInvalidRequest)
				return
			}
			references = append(references, struct{ path, id, kind string }{fmt.Sprintf("%d.content.%d", i, j), id, kind})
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

	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	maxBodyBytes := int64(maxMB) << 20
	otherBytes := int64(len(body) - len(input.Raw))
	expanded := []byte(input.Raw)
	contentByID := make(map[string][]byte, len(references))
	for _, ref := range references {
		cacheKey := ref.kind + ":" + ref.id
		content := contentByID[cacheKey]
		if content == nil {
			if !model.IsRelayInputFileID(ref.id) {
				abortWithOpenAiMessage(c, http.StatusNotFound, "file not found", types.ErrorCodeFileNotFound)
				return
			}
			remaining := maxBodyBytes - otherBytes - int64(len(expanded))
			content, err = readManagedFilePart(c.Request.Context(), owner, ref.id, ref.kind, remaining)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				abortWithOpenAiMessage(c, http.StatusNotFound, "file not found", types.ErrorCodeFileNotFound)
				return
			}
			if errors.Is(err, service.ErrRelayPDFTextLimit) || errors.Is(err, common.ErrRequestBodyTooLarge) {
				abortWithOpenAiMessage(c, http.StatusRequestEntityTooLarge, err.Error(), types.ErrorCodeReadRequestBodyFailed)
				return
			}
			if errors.Is(err, service.ErrRelayPDFUnavailable) {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, err.Error(), types.ErrorCodeFileStorage)
				return
			}
			if errors.Is(err, service.ErrRelayPDFInvalid) {
				abortWithOpenAiMessage(c, http.StatusUnprocessableEntity, err.Error(), types.ErrorCodeInvalidRequest)
				return
			}
			if errors.Is(err, errManagedFileType) {
				abortWithOpenAiMessage(c, http.StatusBadRequest, err.Error(), types.ErrorCodeInvalidRequest)
				return
			}
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "could not access input file storage", types.ErrorCodeFileStorage)
				return
			}
			contentByID[cacheKey] = content
		}
		if int64(len(expanded)+len(content))+otherBytes > maxBodyBytes {
			abortWithOpenAiMessage(c, http.StatusRequestEntityTooLarge, "request exceeds the size limit after expanding input files", types.ErrorCodeReadRequestBodyFailed)
			return
		}
		expanded, err = sjson.SetRawBytes(expanded, ref.path, content)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid managed input file request", types.ErrorCodeInvalidRequest)
			return
		}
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

// managedFileTextFits counts the bytes JSON will need for the new part before
// allocating the encoded document, including escaping of control characters.
func managedFileTextFits(text []byte, remaining int64) bool {
	remaining -= int64(len(`{"type":"input_text","text":""}`))
	for len(text) > 0 && remaining >= 0 {
		if text[0] < utf8.RuneSelf {
			switch value := text[0]; value {
			case '"', '\\', '\b', '\t', '\n', '\f', '\r':
				remaining -= 2
			case '<', '>', '&':
				remaining -= 6
			default:
				if value < 0x20 {
					remaining -= 6
				} else {
					remaining--
				}
			}
			text = text[1:]
			continue
		}
		value, size := utf8.DecodeRune(text)
		if value == '\u2028' || value == '\u2029' || (value == utf8.RuneError && size == 1) {
			remaining -= 6
		} else {
			remaining -= int64(size)
		}
		text = text[size:]
	}
	return remaining >= 0
}

func readManagedFilePart(ctx context.Context, owner model.RelayInputFileOwner, id, kind string, remainingBytes int64) ([]byte, error) {
	var content bytes.Buffer
	var pdf *os.File
	var audioEncoder io.WriteCloser
	defer func() {
		if pdf != nil {
			_ = pdf.Close()
			_ = os.Remove(pdf.Name())
		}
	}()
	err := owner.CopyContent(ctx, id, func(file *model.RelayInputFile) (io.Writer, error) {
		audioMIME := service.RelayInputAudioMIME(path.Ext(file.Filename))
		if (audioMIME != "") != (kind == "input_audio") {
			return nil, errManagedFileType
		}
		if audioMIME != "" {
			prefix := `{"type":"input_audio","audio_url":"data:` + audioMIME + `;base64,`
			size := len(prefix) + base64.StdEncoding.EncodedLen(file.Size) + len(`"}`)
			if int64(size) > remainingBytes {
				return nil, common.ErrRequestBodyTooLarge
			}
			content.Grow(size)
			content.WriteString(prefix)
			audioEncoder = base64.NewEncoder(base64.StdEncoding, &content)
			return audioEncoder, nil
		}
		if strings.EqualFold(path.Ext(file.Filename), ".pdf") {
			var err error
			pdf, err = os.CreateTemp("", "yuapi-relay-pdf-*")
			return pdf, err
		}
		if int64(file.Size) > remainingBytes {
			return nil, common.ErrRequestBodyTooLarge
		}
		content.Grow(file.Size)
		return &content, nil
	})
	if err != nil {
		return nil, err
	}
	if audioEncoder != nil {
		if err := audioEncoder.Close(); err != nil {
			return nil, err
		}
		content.WriteString(`"}`)
		return content.Bytes(), nil
	}
	text := content.Bytes()
	if pdf != nil {
		if _, err := pdf.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		text, err = service.ExtractRelayPDFText(ctx, pdf)
		if err != nil {
			return nil, err
		}
	}
	if !managedFileTextFits(text, remainingBytes) {
		return nil, common.ErrRequestBodyTooLarge
	}
	return common.Marshal(gin.H{"type": "input_text", "text": string(text)})
}
