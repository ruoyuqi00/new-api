package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

func annotateInteractionCapture(c *gin.Context, info *relaycommon.RelayInfo) {
	if !middleware.CaptureEnabled(c) || info == nil {
		return
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil || storage.Size() > 8<<20 {
		return
	}
	raw, err := storage.Bytes()
	if err != nil {
		return
	}
	middleware.CaptureRequest(c, info.OriginModelName, raw)
}

func updateInteractionCaptureModels(c *gin.Context, info *relaycommon.RelayInfo) {
	if info == nil || !middleware.CaptureEnabled(c) {
		return
	}
	if request, err := relaycommon.GetTaskRequest(c); err == nil {
		if raw, err := common.Marshal(map[string]string{"prompt": request.Prompt}); err == nil {
			middleware.CaptureRequest(c, info.OriginModelName, raw)
		}
	}
	model, upstream := info.OriginModelName, ""
	if info.ChannelMeta != nil {
		upstream = info.UpstreamModelName
	}
	if capturedModel := c.GetString("interaction_capture_model"); capturedModel != "" {
		model = capturedModel
	}
	middleware.SetCaptureModels(c, model, upstream)
}
