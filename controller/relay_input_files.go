package controller

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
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
	if c.GetHeader("anthropic-version") != "" || c.GetHeader("anthropic-beta") != "" {
		relayClaudeInputFiles(c)
		return
	}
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
		spool, err := os.CreateTemp("", "yuapi-relay-file-upload-*")
		if err != nil {
			storageError()
			return
		}
		defer func() { _ = spool.Close(); _ = os.Remove(spool.Name()) }()
		uploads, err := readRelayInputFileUpload(c, spool, false)
		if err != nil {
			var maxBody *http.MaxBytesError
			if errors.As(err, &maxBody) {
				fail(http.StatusRequestEntityTooLarge, "file_too_large", "the total upload must not exceed 64 MiB")
			} else {
				fail(http.StatusBadRequest, "invalid_file", err.Error())
			}
			return
		}
		files, err := model.CreateRelayInputFiles(ctx, owner, uploads)
		if errors.Is(err, model.ErrRelayInputFileLimit) {
			fail(http.StatusTooManyRequests, "file_storage_limit", "active input files across the account must not exceed 64 MiB")
			return
		}
		if err != nil {
			storageError()
			return
		}
		if len(files) == 1 {
			c.JSON(http.StatusOK, relayInputFileMetadata(files[0]))
			return
		}
		output := make([]relayInputFileResponse, 0, len(files))
		for _, file := range files {
			output = append(output, relayInputFileMetadata(file))
		}
		c.JSON(http.StatusOK, gin.H{"object": "list", "data": output, "has_more": false})
		return
	}
	if id == "" {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "10000"))
		order := c.DefaultQuery("order", "desc")
		if err != nil || limit < 1 || limit > 10000 || (order != "asc" && order != "desc") {
			fail(http.StatusBadRequest, "invalid_request", "invalid file list order or limit")
			return
		}
		var files []model.RelayInputFile
		if purpose := c.Query("purpose"); purpose == "" || purpose == relayInputFilePurpose {
			files, err = owner.List(ctx, order, limit, c.Query("after"))
			if errors.Is(err, gorm.ErrRecordNotFound) {
				notFound()
				return
			}
			if err != nil {
				storageError()
				return
			}
		}
		listRelayInputFiles(c, files, limit)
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
	if download {
		err := owner.CopyContent(ctx, id, func(file *model.RelayInputFile) (io.Writer, error) {
			c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename}))
			c.Header("Content-Type", "application/octet-stream")
			c.Header("Content-Length", strconv.Itoa(file.Size))
			c.Header("X-Content-Type-Options", "nosniff")
			return c.Writer, nil
		})
		if err == nil || c.Writer.Written() {
			return
		}
		c.Writer.Header().Del("Content-Length")
		c.Writer.Header().Del("Content-Disposition")
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound()
		} else {
			storageError()
		}
		return
	}
	file, err := owner.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		notFound()
		return
	}
	if err != nil {
		storageError()
		return
	}
	c.JSON(http.StatusOK, relayInputFileMetadata(*file))
}

func listRelayInputFiles(c *gin.Context, files []model.RelayInputFile, limit int) {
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

func readRelayInputFileUpload(c *gin.Context, spool *os.File, claude bool) ([]model.RelayInputFileUpload, error) {
	const maxEnvelopeBytes = model.MaxRelayInputUploadBytes + (1 << 20)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxEnvelopeBytes)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		if claude {
			return nil, errors.New("expected a multipart form with one file")
		}
		return nil, errors.New("expected a multipart form with file and purpose")
	}
	var purpose string
	var uploads []model.RelayInputFileUpload
	var total int64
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
				return nil, err
			}
			return nil, errors.New("invalid multipart input")
		}
		switch part.FormName() {
		case "purpose":
			if claude {
				return nil, errors.New("Claude Files accepts a file field")
			}
			if seenPurpose || part.FileName() != "" {
				return nil, errors.New("expected exactly one purpose")
			}
			raw, err := io.ReadAll(io.LimitReader(part, 65))
			if err != nil || len(raw) > 64 {
				return nil, errors.New("invalid file purpose")
			}
			purpose = string(raw)
			seenPurpose = true
		case "file":
			if claude && len(uploads) != 0 {
				return nil, errors.New("upload one file per Claude Files request")
			}
			if part.FileName() == "" {
				return nil, errors.New("input file is missing a filename")
			}
			name := path.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
			extension := strings.ToLower(path.Ext(name))
			claudeMIME := ""
			if claude {
				claudeMIME = service.ClaudeInputFileMIME(extension)
				if claudeMIME == "" {
					return nil, errors.New("supported files are PDF, PNG, JPEG, GIF, WebP and UTF-8 text")
				}
			} else {
				switch extension {
				case ".txt", ".md", ".csv", ".json", ".pdf", ".wav", ".mp3":
				default:
					return nil, errors.New("supported file extensions are .txt, .md, .csv, .json, .pdf, .wav and .mp3")
				}
			}
			if len(name) > 255 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
				return nil, errors.New("invalid filename")
			}
			remaining := model.MaxRelayInputUploadBytes - total
			size, err := io.Copy(spool, io.LimitReader(part, remaining+1))
			if err != nil {
				var maxBody *http.MaxBytesError
				if errors.As(err, &maxBody) {
					return nil, err
				}
				return nil, errors.New("could not read uploaded input file")
			}
			if size > remaining {
				return nil, &http.MaxBytesError{Limit: model.MaxRelayInputUploadBytes}
			}
			if size == 0 {
				return nil, errors.New("input files must not be empty")
			}
			content := io.NewSectionReader(spool, total, size)
			if strings.HasPrefix(claudeMIME, "image/") {
				header, err := io.ReadAll(io.LimitReader(content, 512))
				if err != nil || http.DetectContentType(header) != claudeMIME {
					return nil, errors.New("image file does not match its extension")
				}
			} else if err := validateRelayInputFile(content, extension); err != nil {
				return nil, err
			}
			uploads = append(uploads, model.RelayInputFileUpload{Filename: name, Size: int(size), Reader: io.NewSectionReader(spool, total, size)})
			total += size
		default:
			if claude {
				return nil, errors.New("only the file form field is supported")
			}
			return nil, errors.New("only file and purpose form fields are supported")
		}
	}
	if claude && len(uploads) != 1 {
		return nil, errors.New("one file is required")
	}
	if !claude && (len(uploads) == 0 || purpose != relayInputFilePurpose) {
		return nil, errors.New("a file and purpose=user_data are required")
	}
	return uploads, nil
}

func validateRelayInputFile(input io.Reader, extension string) error {
	if audioMIME := service.RelayInputAudioMIME(extension); audioMIME != "" {
		header, err := io.ReadAll(io.LimitReader(input, 512))
		detectedMIME := http.DetectContentType(header)
		if detectedMIME == "audio/wave" {
			detectedMIME = "audio/wav"
		}
		// MP3 streams without an ID3 tag begin with an MPEG audio frame.
		rawMP3 := extension == ".mp3" && len(header) >= 4 &&
			header[0] == 0xff && header[1]&0xe0 == 0xe0 &&
			header[1]&0x18 != 0x08 && header[1]&0x06 == 0x02 &&
			header[2]&0xf0 != 0xf0 && header[2]&0x0c != 0x0c
		if err != nil || (detectedMIME != audioMIME && !rawMP3) {
			return errors.New("invalid audio file header")
		}
		return nil
	}
	if extension == ".pdf" {
		var header [5]byte
		if _, err := io.ReadFull(input, header[:]); err != nil || !bytes.HasPrefix(header[:], []byte("%PDF-")) {
			return errors.New("invalid PDF header")
		}
		return nil
	}
	reader := bufio.NewReader(input)
	for {
		value, size, err := reader.ReadRune()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil || value == 0 || (value == utf8.RuneError && size == 1) {
			return errors.New("input files must contain valid UTF-8 text")
		}
	}
}
