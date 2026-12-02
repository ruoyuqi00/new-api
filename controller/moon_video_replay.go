package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func respondMoonVideoReplay(c *gin.Context, replay *service.MoonVideoIdempotencyReplay) {
	if replay.Task == nil {
		c.Header("Retry-After", "15")
		c.JSON(http.StatusAccepted, gin.H{"id": replay.PublicTaskID, "task_id": replay.PublicTaskID, "object": "video", "status": "queued"})
		return
	}
	video := replay.Task.ToOpenAIVideo()
	status := http.StatusOK
	if replay.Task.Status != model.TaskStatusSuccess && replay.Task.Status != model.TaskStatusFailure {
		status = http.StatusAccepted
		c.Header("Retry-After", "15")
	}
	if replay.Task.Status == model.TaskStatusFailure {
		video.Error = &dto.OpenAIVideoError{Code: "moon_video_failed", Message: common.SanitizeTaskFailureReason(replay.Task.FailReason)}
	}
	c.JSON(status, video)
}
