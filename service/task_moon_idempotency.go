package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

const moonVideoIdempotencyOwnerContextKey = "moon_video_idempotency_owner"

type MoonVideoIdempotencyReplay struct {
	PublicTaskID string
	Task         *model.Task
}

type moonVideoIdempotencyOwner struct {
	record        *model.MoonVideoIdempotency
	intentStarted bool
	writePossible bool
}

// RequireMoonVideoIdempotencyOwner also guards a retry that selects Moon after
// the controller initially selected a different provider.
func RequireMoonVideoIdempotencyOwner(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if !IsMoonTaskSubmission(info) && c.GetString("platform") != string(constant.TaskPlatformMusic) {
		return nil
	}
	value, ok := c.Get(moonVideoIdempotencyOwnerContextKey)
	if ok {
		owner := value.(*moonVideoIdempotencyOwner)
		if owner.record.UserID == info.UserId && owner.record.PublicTaskID == info.PublicTaskID {
			return nil
		}
	}
	return TaskErrorWrapperLocal(errors.New("Task submission requires an owned idempotency identity"), "idempotency_required", http.StatusConflict)
}

// BeginMoonVideoIdempotency must run before task reservation or submission.
// A non-nil replay is terminal for this HTTP request, including when its first
// owner crashed before inserting the task. It must never enter the retry loop.
func BeginMoonVideoIdempotency(c *gin.Context, info *relaycommon.RelayInfo) (*MoonVideoIdempotencyReplay, *dto.TaskError) {
	if !IsMoonTaskSubmission(info) && c.GetString("platform") != string(constant.TaskPlatformMusic) {
		return nil, nil
	}
	if info.TaskRelayInfo == nil || info.UserId <= 0 {
		return nil, TaskErrorWrapperLocal(errors.New("missing task submission identity"), "invalid_request", http.StatusBadRequest)
	}
	if _, owned := c.Get(moonVideoIdempotencyOwnerContextKey); owned {
		return nil, nil
	}
	keys := c.Request.Header.Values("Idempotency-Key")
	key := c.GetHeader("Idempotency-Key")
	validKey := len(keys) == 1 && len(key) >= 1 && len(key) <= 128
	for i := 0; i < len(key) && validKey; i++ {
		validKey = key[i] >= '!' && key[i] <= '~'
	}
	if !validKey {
		return nil, TaskErrorWrapperLocal(errors.New("Idempotency-Key must contain 1–128 visible ASCII characters"), "invalid_idempotency_key", http.StatusBadRequest)
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		status := http.StatusBadRequest
		if common.IsRequestBodyTooLargeError(err) {
			status = http.StatusRequestEntityTooLarge
		}
		return nil, TaskErrorWrapperLocal(err, "invalid_request", status)
	}
	body, err := storage.Bytes()
	if err != nil {
		return nil, TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if common.GetJsonType(body) != "object" {
		return nil, TaskErrorWrapperLocal(errors.New("video request must be a JSON object"), "invalid_request", http.StatusBadRequest)
	}
	normalized, err := normalizeMoonIdempotencyJSON(body)
	if err != nil {
		return nil, TaskErrorWrapperLocal(errors.New("invalid video request JSON"), "invalid_request", http.StatusBadRequest)
	}
	operation := "create"
	if c.GetString("platform") == string(constant.TaskPlatformMusic) {
		operation = "music"
	}
	if strings.HasSuffix(c.Request.URL.Path, "/remix") {
		operation = c.Request.URL.Path
	}
	canonical, err := common.Marshal([]any{operation, normalized})
	if err != nil {
		return nil, TaskErrorWrapperLocal(errors.New("invalid video request JSON"), "invalid_request", http.StatusBadRequest)
	}
	if operation == "music" {
		key = "music\x00" + key
	}
	keyHash := sha256.Sum256([]byte(key))
	digest := sha256.Sum256(canonical)
	publicTaskID := model.GenerateTaskID()
	upstreamKey := sha256.Sum256([]byte(fmt.Sprintf("moon:%d:%s", info.UserId, publicTaskID)))
	candidate := &model.MoonVideoIdempotency{
		UserID: info.UserId, KeyHash: hex.EncodeToString(keyHash[:]), RequestDigest: hex.EncodeToString(digest[:]),
		PublicTaskID: publicTaskID, UpstreamKey: hex.EncodeToString(upstreamKey[:]),
		OwnerToken: model.GenerateTaskID(), State: model.MoonVideoIdempotencyClaimed,
	}
	record, owner, err := model.ClaimMoonVideoIdempotency(candidate)
	if errors.Is(err, model.ErrMoonVideoIdempotencyConflict) {
		return nil, TaskErrorWrapperLocal(err, "idempotency_conflict", http.StatusConflict)
	}
	if err != nil {
		return nil, TaskErrorWrapperLocal(errors.New("video submission identity could not be persisted"), "task_persistence_failed", http.StatusServiceUnavailable)
	}
	info.PublicTaskID = record.PublicTaskID
	c.Set("moon_upstream_idempotency_key", record.UpstreamKey)
	if owner {
		c.Set(moonVideoIdempotencyOwnerContextKey, &moonVideoIdempotencyOwner{record: record})
		return nil, nil
	}
	task, exists, err := model.GetByTaskId(info.UserId, record.PublicTaskID)
	if err != nil {
		return nil, TaskErrorWrapperLocal(errors.New("video task could not be loaded"), "task_persistence_failed", http.StatusServiceUnavailable)
	}
	if !exists && record.State == model.MoonVideoIdempotencyFailed {
		taskErr := TaskErrorWrapperLocal(errors.New(record.ErrorMessage), record.ErrorCode, record.ResponseStatus).WithSubmissionState(dto.TaskSubmissionRejected)
		taskErr.Data = map[string]any{"task_id": record.PublicTaskID}
		return nil, taskErr
	}
	if !exists {
		task = nil
	}
	return &MoonVideoIdempotencyReplay{PublicTaskID: record.PublicTaskID, Task: task}, nil
}

// normalizeMoonIdempotencyJSON canonicalizes objects and string escaping while
// keeping numeric values exact. Float64 decoding could collapse distinct seeds
// above 2^53 into the same paid request identity.
func normalizeMoonIdempotencyJSON(raw []byte) (any, error) {
	raw = bytes.TrimSpace(raw)
	switch common.GetJsonType(raw) {
	case "object":
		if err := common.ValidateJSONTopLevelObjectUniqueKeys(raw); err != nil {
			return nil, err
		}
		var values map[string]json.RawMessage
		if err := common.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
		normalized := make(map[string]any, len(values))
		for key, value := range values {
			item, err := normalizeMoonIdempotencyJSON(value)
			if err != nil {
				return nil, err
			}
			normalized[key] = item
		}
		return normalized, nil
	case "array":
		var values []json.RawMessage
		if err := common.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
		normalized := make([]any, len(values))
		for i, value := range values {
			item, err := normalizeMoonIdempotencyJSON(value)
			if err != nil {
				return nil, err
			}
			normalized[i] = item
		}
		return normalized, nil
	case "number":
		var number json.Number
		if err := common.Unmarshal(raw, &number); err != nil {
			return nil, err
		}
		// Canonical coefficient/exponent form equates 4, 4.0 and 4e0 without
		// converting through float64 or allocating an exponent-sized buffer.
		coefficient := number.String()
		negative := strings.HasPrefix(coefficient, "-")
		coefficient = strings.TrimPrefix(coefficient, "-")
		exponent := new(big.Int)
		if position := strings.IndexAny(coefficient, "eE"); position >= 0 {
			if _, ok := exponent.SetString(coefficient[position+1:], 10); !ok {
				return nil, errors.New("invalid JSON number exponent")
			}
			coefficient = coefficient[:position]
		}
		if position := strings.IndexByte(coefficient, '.'); position >= 0 {
			exponent.Sub(exponent, big.NewInt(int64(len(coefficient)-position-1)))
			coefficient = coefficient[:position] + coefficient[position+1:]
		}
		coefficient = strings.TrimLeft(coefficient, "0")
		if coefficient == "" {
			return json.Number("0"), nil
		}
		trimmed := strings.TrimRight(coefficient, "0")
		exponent.Add(exponent, big.NewInt(int64(len(coefficient)-len(trimmed))))
		if negative {
			trimmed = "-" + trimmed
		}
		return json.Number(trimmed + "e" + exponent.String()), nil
	default:
		var value any
		err := common.Unmarshal(raw, &value)
		return value, err
	}
}

// MarkMoonVideoIdempotencyIntentStarted prevents a later failure from reopening
// the key once funding or a durable task might have begun.
func MarkMoonVideoIdempotencyIntentStarted(c *gin.Context) {
	if value, ok := c.Get(moonVideoIdempotencyOwnerContextKey); ok {
		value.(*moonVideoIdempotencyOwner).intentStarted = true
	}
}

func MarkMoonVideoIdempotencyWritePossible(c *gin.Context, info *relaycommon.RelayInfo) error {
	value, ok := c.Get(moonVideoIdempotencyOwnerContextKey)
	if !ok {
		return nil
	}
	owner := value.(*moonVideoIdempotencyOwner)
	if owner.record.PublicTaskID != info.PublicTaskID || owner.record.UserID != info.UserId {
		return errors.New("moon video submission identity changed")
	}
	if err := model.UpdateMoonVideoIdempotency(owner.record, model.MoonVideoIdempotencyWritePossible, 0, "", ""); err != nil {
		return err
	}
	owner.writePossible = true
	return nil
}

// FinishMoonVideoIdempotency runs only after the controller has finished durable
// task/billing persistence. Missing completion after a crash leaves a permanent
// replayable claim. Only an observed preflight abort can reopen a safe claim.
func FinishMoonVideoIdempotency(c *gin.Context, info *relaycommon.RelayInfo, taskErr *dto.TaskError) error {
	value, ok := c.Get(moonVideoIdempotencyOwnerContextKey)
	if !ok {
		return nil
	}
	owner := value.(*moonVideoIdempotencyOwner)
	state := model.MoonVideoIdempotencyAccepted
	status, code, message := 0, "", ""
	if taskErr != nil {
		state = model.MoonVideoIdempotencyPending
		submissionState := taskErr.SubmissionState()
		if submissionState == dto.TaskSubmissionNotSent || submissionState == dto.TaskSubmissionRejected {
			state = model.MoonVideoIdempotencyFailed
			status, code, message = taskErr.StatusCode, taskErr.Code, common.SanitizeTaskFailureReason(taskErr.Message)
			if !owner.intentStarted && !owner.writePossible && info.Billing == nil && !info.SubmissionIntentPersisted {
				state = model.MoonVideoIdempotencyReady
			}
		}
	}
	return model.UpdateMoonVideoIdempotency(owner.record, state, status, code, message)
}
