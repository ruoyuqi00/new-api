package controller

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const relayInputFilePurpose = "user_data"

type relayInputFileResponse struct {
	Object  string `json:"object"`
	Purpose string `json:"purpose"`
	Status  string `json:"status"`
	model.RelayInputFile
}

func relayInputFileMetadata(file model.RelayInputFile) relayInputFileResponse {
	return relayInputFileResponse{Object: "file", Purpose: relayInputFilePurpose, Status: "processed", RelayInputFile: file}
}

func RelayInputFiles(c *gin.Context) {
	fail := func(status int, code, message string) {
		errorType := "invalid_request_error"
		if status >= 500 {
			errorType = "api_error"
		}
		c.JSON(status, gin.H{"error": gin.H{"message": message, "type": errorType, "code": code}})
	}
	c.Header("Cache-Control", "no-store")
	owner, enabled := service.RelayInputFileOwner(c)
	if !enabled {
		fail(http.StatusNotImplemented, "files_not_enabled", "temporary input files are not enabled for this API key")
		return
	}
	ctx := c.Request.Context()
	notFound := func() {
		fail(http.StatusNotFound, "file_not_found", "file not found")
	}
	storageError := func() {
		fail(http.StatusInternalServerError, "file_storage_error", "could not access input file storage")
	}

	id := c.Param("id")
	if id == "" && c.Request.Method == http.MethodPost {
		name, body, err := readRelayInputFileUpload(c)
		if err != nil {
			var maxBody *http.MaxBytesError
			if errors.As(err, &maxBody) {
				fail(http.StatusRequestEntityTooLarge, "file_too_large", "input files are limited to 1 MiB")
			} else {
				fail(http.StatusBadRequest, "invalid_file", err.Error())
			}
			return
		}
		file, err := model.CreateRelayInputFile(ctx, owner, name, body)
		if errors.Is(err, model.ErrRelayInputFileLimit) {
			fail(http.StatusTooManyRequests, "file_storage_limit", "delete a file before uploading again; accounts can hold up to eight input files")
			return
		}
		if err != nil {
			storageError()
			return
		}
		c.JSON(http.StatusOK, relayInputFileMetadata(*file))
		return
	}
	if id == "" {
		files, err := owner.List(ctx)
		if err != nil {
			storageError()
			return
		}
		listRelayInputFiles(c, files)
		return
	}
	if !model.IsRelayInputFileID(id) {
		notFound()
		return
	}
	if c.Request.Method == http.MethodDelete {
		deleted, err := owner.Delete(ctx, id)
		if err != nil {
			storageError()
		} else if !deleted {
			notFound()
		} else {
			c.JSON(http.StatusOK, gin.H{"id": id, "object": "file", "deleted": true})
		}
		return
	}
	download := strings.HasSuffix(c.FullPath(), "/content")
	file, err := owner.Get(ctx, id, download)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		notFound()
		return
	}
	if err != nil {
		storageError()
		return
	}
	if download {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename}))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "application/octet-stream", file.Content)
		return
	}
	c.JSON(http.StatusOK, relayInputFileMetadata(*file))
}

func listRelayInputFiles(c *gin.Context, files []model.RelayInputFile) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "10000"))
	order := c.DefaultQuery("order", "desc")
	if err != nil || limit < 1 || limit > 10000 || (order != "asc" && order != "desc") {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "invalid file list order or limit", "type": "invalid_request_error", "code": "invalid_request"}})
		return
	}
	if order == "asc" {
		slices.Reverse(files)
	}
	if after := c.Query("after"); after != "" {
		position := slices.IndexFunc(files, func(file model.RelayInputFile) bool { return file.ID == after })
		if position == -1 {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"message": "file not found", "type": "invalid_request_error", "code": "file_not_found"}})
			return
		}
		files = files[position+1:]
	}
	if purpose := c.Query("purpose"); purpose != "" && purpose != relayInputFilePurpose {
		files = nil
	}
	count := min(len(files), limit)
	output := make([]relayInputFileResponse, 0, count)
	for _, file := range files[:count] {
		output = append(output, relayInputFileMetadata(file))
	}
	result := gin.H{"object": "list", "data": output, "has_more": len(files) > limit, "first_id": "", "last_id": ""}
	if count != 0 {
		result["first_id"] = output[0].ID
		result["last_id"] = output[count-1].ID
	}
	c.JSON(http.StatusOK, result)
}

func readRelayInputFileUpload(c *gin.Context) (string, []byte, error) {
	const maxEnvelopeBytes = model.MaxRelayInputFileBytes + (64 << 10)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxEnvelopeBytes)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		return "", nil, errors.New("expected a multipart form with file and purpose")
	}
	var name, purpose string
	var content []byte
	seenPurpose := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Multipart errors can include a boundary or unexpected input.
			var maxBody *http.MaxBytesError
			if errors.As(err, &maxBody) {
				return "", nil, err
			}
			return "", nil, errors.New("invalid multipart input")
		}
		switch part.FormName() {
		case "purpose":
			if seenPurpose || part.FileName() != "" {
				return "", nil, errors.New("expected exactly one purpose")
			}
			raw, err := io.ReadAll(io.LimitReader(part, 65))
			if err != nil || len(raw) > 64 {
				return "", nil, errors.New("invalid file purpose")
			}
			purpose = string(raw)
			seenPurpose = true
		case "file":
			if name != "" || part.FileName() == "" {
				return "", nil, errors.New("expected exactly one file")
			}
			name = path.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
			switch strings.ToLower(path.Ext(name)) {
			case ".txt", ".md", ".csv", ".json":
			default:
				return "", nil, errors.New("supported file extensions are .txt, .md, .csv and .json")
			}
			if len(name) > 255 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
				return "", nil, errors.New("invalid filename")
			}
			content, err = io.ReadAll(io.LimitReader(part, model.MaxRelayInputFileBytes+1))
			if err != nil {
				var maxBody *http.MaxBytesError
				if errors.As(err, &maxBody) {
					return "", nil, err
				}
				return "", nil, errors.New("could not read uploaded input file")
			}
			if len(content) > model.MaxRelayInputFileBytes {
				return "", nil, &http.MaxBytesError{Limit: model.MaxRelayInputFileBytes}
			}
			if len(content) == 0 || !utf8.Valid(content) || bytes.ContainsRune(content, 0) {
				return "", nil, errors.New("input files must contain non-empty UTF-8 text")
			}
		default:
			return "", nil, errors.New("only file and purpose form fields are supported")
		}
	}
	if name == "" || purpose != relayInputFilePurpose {
		return "", nil, errors.New("a file and purpose=user_data are required")
	}
	return name, content, nil
}
