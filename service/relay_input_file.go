package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const maxRelayPDFTextBytes = 4 << 20

func RelayInputAudioMIME(extension string) string {
	switch strings.ToLower(extension) {
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	default:
		return ""
	}
}

var (
	ErrRelayPDFUnavailable = errors.New("PDF text extraction is temporarily unavailable")
	ErrRelayPDFTextLimit   = errors.New("the PDF text is too large for one model request")
	ErrRelayPDFInvalid     = errors.New("the PDF could not be read or has no searchable text")
	relayPDFSlots          = make(chan struct{}, 2)
)

type relayPDFText struct {
	buffer   bytes.Buffer
	tooLarge bool
}

func (out *relayPDFText) Write(data []byte) (int, error) {
	if len(data) > maxRelayPDFTextBytes-out.buffer.Len() {
		out.tooLarge = true
		return 0, ErrRelayPDFTextLimit
	}
	return out.buffer.Write(data)
}

// ExtractRelayPDFText runs an isolated, bounded Poppler process. It handles
// the text layer of PDFs without executing their embedded content.
func ExtractRelayPDFText(ctx context.Context, input io.Reader) ([]byte, error) {
	select {
	case relayPDFSlots <- struct{}{}:
		defer func() { <-relayPDFSlots }()
	default:
		return nil, ErrRelayPDFUnavailable
	}
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, ErrRelayPDFUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	args := []string{"-enc", "UTF-8", "-nopgbrk", "-", "-"}
	executable := pdftotext
	if runtime.GOOS == "linux" {
		executable, err = exec.LookPath("prlimit")
		if err != nil {
			return nil, ErrRelayPDFUnavailable
		}
		args = append([]string{"--as=536870912", "--cpu=8", "--core=0", "--", pdftotext}, args...)
		if os.Geteuid() == 0 {
			setpriv, err := exec.LookPath("setpriv")
			if err != nil {
				return nil, ErrRelayPDFUnavailable
			}
			args = append([]string{"--reuid=65534", "--regid=65534", "--clear-groups", "--no-new-privs", "--", executable}, args...)
			executable = setpriv
		}
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Stdin = input
	cmd.WaitDelay = time.Second
	cmd.Env = []string{"LANG=C.UTF-8"}
	var output relayPDFText
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		if errors.Is(err, ErrRelayPDFTextLimit) || output.tooLarge {
			return nil, ErrRelayPDFTextLimit
		}
		if ctx.Err() != nil {
			return nil, ErrRelayPDFUnavailable
		}
		return nil, ErrRelayPDFInvalid
	}
	text := bytes.TrimSpace(output.buffer.Bytes())
	if len(text) == 0 {
		return nil, ErrRelayPDFInvalid
	}
	return text, nil
}

func RelayInputFileOwner(c *gin.Context) (model.RelayInputFileOwner, bool) {
	return relayInputFileOwner(c, false)
}

func ClaudeInputFileOwner(c *gin.Context) (model.RelayInputFileOwner, bool) {
	return relayInputFileOwner(c, true)
}

func relayInputFileOwner(c *gin.Context, claude bool) (model.RelayInputFileOwner, bool) {
	owner := model.RelayInputFileOwner{
		UserID:  common.GetContextKeyInt(c, constant.ContextKeyUserId),
		TokenID: common.GetContextKeyInt(c, constant.ContextKeyTokenId),
		Group:   common.GetContextKeyString(c, constant.ContextKeyUsingGroup),
		Claude:  claude,
	}
	if owner.UserID <= 0 || owner.TokenID <= 0 || owner.Group == "" {
		return owner, false
	}
	return owner, RelayInputFilesEnabledForGroup(owner.Group, claude)
}

func RelayInputFilesEnabledForGroup(group string, claude bool) bool {
	if group == "" {
		return false
	}
	setting := "RELAY_INPUT_FILE_GROUPS"
	if claude {
		setting = "CLAUDE_INPUT_FILE_GROUPS"
	}
	return protocolGroupEnabled(setting, group)
}

// An explicit empty allowlist disables the feature. An omitted allowlist
// inherits the protocol default and never bypasses token or file ownership.
func protocolGroupEnabled(setting, group string) bool {
	if group == "" {
		return false
	}
	allowed, set := os.LookupEnv(setting)
	if !set {
		return true
	}
	for _, entry := range strings.Split(allowed, ",") {
		if name := strings.TrimSpace(entry); name == group || name == "*" {
			return true
		}
	}
	return false
}

func ClaudeInputFileMIME(extension string) string {
	switch strings.ToLower(extension) {
	case ".pdf":
		return "application/pdf"
	case ".txt", ".md", ".csv", ".json":
		return "text/plain"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func RequiresNativeClaudeFiles(c *gin.Context) bool {
	path := c.Request.URL.Path
	return (path == "/v1/messages" || path == "/v1/messages/count_tokens") &&
		common.GetContextKeyBool(c, constant.ContextKeyRelayInputFileExpanded)
}

func StartRelayInputFileCleanup() {
	if !common.IsMasterNode {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			if err := model.DeleteExpiredRelayInputFiles(); err != nil {
				common.SysError("failed to clean up expired relay input files: " + err.Error())
			}
			if err := model.DeleteExpiredRelayProviderResources(); err != nil {
				common.SysError("failed to clean up expired relay provider resources: " + err.Error())
			}
			<-ticker.C
		}
	}()
}
