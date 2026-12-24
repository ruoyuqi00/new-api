package controller

import (
	"errors"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type claudeInputFileMetadata struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	CreatedAt    string `json:"created_at"`
	Filename     string `json:"filename"`
	MIMEType     string `json:"mime_type"`
	SizeBytes    int    `json:"size_bytes"`
	Downloadable bool   `json:"downloadable"`
}

func claudeFileMetadata(file model.RelayInputFile) claudeInputFileMetadata {
	return claudeInputFileMetadata{
		ID: file.ID, Type: "file", Filename: file.Filename, SizeBytes: file.Size,
		CreatedAt: time.Unix(file.CreatedAt, 0).UTC().Format(time.RFC3339),
		MIMEType:  service.ClaudeInputFileMIME(path.Ext(file.Filename)),
	}
}

func relayClaudeInputFiles(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	fail := func(status int, kind, message string) {
		c.JSON(status, gin.H{"type": "error", "error": types.ClaudeError{Type: kind, Message: message}, "request_id": c.GetString(common.RequestIdKey)})
	}
	owner, enabled := service.ClaudeInputFileOwner(c)
	if !enabled {
		fail(http.StatusForbidden, "permission_error", "Claude Files is not enabled for this API key")
		return
	}
	ctx := c.Request.Context()
	if id := c.Param("id"); id != "" {
		if !model.IsClaudeInputFileID(id) {
			fail(http.StatusNotFound, "not_found_error", "file not found")
			return
		}
		if c.Request.Method == http.MethodDelete {
			deleted, err := owner.Delete(ctx, id)
			switch {
			case err != nil:
				fail(http.StatusInternalServerError, "api_error", "could not delete the file")
			case !deleted:
				fail(http.StatusNotFound, "not_found_error", "file not found")
			default:
				c.JSON(http.StatusOK, gin.H{"id": id, "type": "file_deleted"})
			}
			return
		}
		file, err := owner.Get(ctx, id)
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			fail(http.StatusNotFound, "not_found_error", "file not found")
		case err != nil:
			fail(http.StatusInternalServerError, "api_error", "could not access file storage")
		case strings.HasSuffix(c.FullPath(), "/content"), strings.HasSuffix(c.FullPath(), "/download"):
			fail(http.StatusBadRequest, "invalid_request_error", "uploaded input files are not downloadable")
		default:
			c.JSON(http.StatusOK, claudeFileMetadata(*file))
		}
		return
	}

	if c.Request.Method == http.MethodPost {
		spool, err := os.CreateTemp("", "yuapi-claude-file-upload-*")
		if err != nil {
			fail(http.StatusInternalServerError, "api_error", "could not prepare file storage")
			return
		}
		defer func() { _ = spool.Close(); _ = os.Remove(spool.Name()) }()
		uploads, err := readRelayInputFileUpload(c, spool, true)
		if err != nil {
			var maxBody *http.MaxBytesError
			if errors.As(err, &maxBody) {
				fail(http.StatusRequestEntityTooLarge, "request_too_large", "the upload must not exceed 64 MiB")
			} else {
				fail(http.StatusBadRequest, "invalid_request_error", err.Error())
			}
			return
		}
		files, err := model.CreateRelayInputFiles(ctx, owner, uploads)
		switch {
		case errors.Is(err, model.ErrRelayInputFileLimit):
			fail(http.StatusTooManyRequests, "rate_limit_error", "active input files across the account must not exceed 64 MiB")
		case err != nil:
			fail(http.StatusInternalServerError, "api_error", "could not store the file")
		default:
			c.JSON(http.StatusOK, claudeFileMetadata(files[0]))
		}
		return
	}

	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	page := c.Query("page")
	after, isPage := strings.CutPrefix(page, "page_")
	ids := c.QueryArray("ids[]")
	if err != nil || limit < 1 || limit > 1000 ||
		(page != "" && (!isPage || !model.IsClaudeInputFileID(after))) ||
		(len(ids) > 0 && (page != "" || c.Query("limit") != "")) || c.Query("scope_id") != "" {
		fail(http.StatusBadRequest, "invalid_request_error", "invalid Claude file list filters")
		return
	}
	var files []model.RelayInputFile
	var nextPage *string
	if len(ids) > 0 {
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if len(ids) > 100 {
			fail(http.StatusBadRequest, "invalid_request_error", "at most 100 file IDs can be listed together")
			return
		}
		ids = slices.DeleteFunc(ids, func(id string) bool { return !model.IsClaudeInputFileID(id) })
		if len(ids) > 0 {
			files, err = owner.GetFilesByIDs(ctx, ids)
		}
	} else {
		files, err = owner.List(ctx, "desc", limit, after)
		if len(files) > limit {
			files = files[:limit]
			nextPage = common.GetPointer("page_" + files[len(files)-1].ID)
		}
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(http.StatusBadRequest, "invalid_request_error", "invalid or expired page cursor")
		return
	}
	if err != nil {
		fail(http.StatusInternalServerError, "api_error", "could not list files")
		return
	}
	data := make([]claudeInputFileMetadata, 0, len(files))
	for _, file := range files {
		data = append(data, claudeFileMetadata(file))
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "next_page": nextPage})
}
