package controller

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func streamGeminiInteraction(c *gin.Context, info *relaycommon.RelayInfo, body []byte, headerFingerprint string) {
	publicID, err := newGeminiInteractionID()
	if err != nil {
		geminiInteractionError(c, http.StatusServiceUnavailable, "could not prepare the interaction ID")
		return
	}
	store := gjson.GetBytes(body, "store").Type != gjson.False
	info.IsStream = true
	info.StreamTerminalMarkersRequired = true
	// Preserve an exact usage report when the downstream disconnects early.
	if constant.StreamUsageDrainEnabled {
		info.EnableStreamRecovery()
		defer info.FinishStreamRecovery()
	}
	// Keep the response uncommitted until the upstream confirms SSE.
	disablePing := info.DisablePing
	info.DisablePing = true
	resp, err := channel.DoApiRequest(&gemini.Adaptor{}, c, info, bytes.NewReader(body))
	info.DisablePing = disablePing
	if err != nil {
		geminiInteractionError(c, http.StatusBadGateway, "could not start the Gemini interaction")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		geminiInteractionError(c, http.StatusBadGateway, "Gemini did not return an interaction stream")
		return
	}
	info.MarkStreamAccepted()
	helper.SetEventStreamHeaders(c)
	c.Header("Cache-Control", "no-store")

	var upstreamID string
	var terminalUsage *dto.Usage
	var terminalData string
	helper.StreamScannerHandler(c, resp, info, func(data string, result *helper.StreamResult) {
		event := gjson.Parse(data)
		eventType := event.Get("event_type").Str
		if !gjson.Valid(data) || !event.IsObject() || eventType == "" || eventType == "error" {
			result.Stop(errors.New("invalid Gemini interaction stream event"))
			return
		}
		if interaction := event.Get("interaction"); interaction.Exists() {
			nativeID := interaction.Get("id").Str
			if !validGeminiInteractionID(nativeID) || (upstreamID != "" && upstreamID != nativeID) {
				result.Stop(errors.New("invalid Gemini interaction stream ID"))
				return
			}
			upstreamID = nativeID
			// Rewrite all interaction objects including the terminal event.
			public, err := publicGeminiInteraction([]byte(interaction.Raw), publicID, info.OriginModelName)
			if err == nil {
				data, err = sjson.SetRaw(data, "interaction", string(public))
			}
			if err != nil {
				result.Stop(err)
				return
			}
			if eventType == "interaction.completed" {
				status := interaction.Get("status").Str
				if status != "completed" && status != "requires_action" && status != "failed" && status != "cancelled" {
					result.Stop(errors.New("invalid terminal Gemini interaction status"))
					return
				}
				usage, err := geminiInteractionUsage(public)
				if err != nil {
					result.Stop(err)
					return
				}
				terminalUsage = usage
				info.MarkStreamTerminalUsage()
				info.StreamTerminalSuccess = true
			}
		}
		if id := event.Get("interaction_id"); id.Exists() {
			if upstreamID == "" || id.Str != upstreamID {
				result.Stop(errors.New("unrecognized Gemini interaction stream ID"))
				return
			}
			data, _ = sjson.Set(data, "interaction_id", publicID)
		}
		data, _ = sjson.Delete(data, "continuation_token")
		if terminalUsage != nil {
			terminalData = data
			result.Done()
			return
		}
		if c.Request.Context().Err() == nil {
			if err := helper.StringData(c, data); err != nil && !info.GetStreamRecoverySnapshot().Enabled {
				result.Stop(err)
				return
			}
		}
	})
	if terminalUsage != nil {
		service.PostTextConsumeQuota(c, info, terminalUsage, nil)
	}
	if terminalData != "" {
		if !store || saveGeminiInteraction(c, info, publicID, upstreamID, headerFingerprint) == nil {
			if c.Request.Context().Err() == nil {
				_ = helper.StringData(c, terminalData)
			}
			return
		}
	}
	logger.LogError(c, "Gemini interaction stream ended with an unconfirmed result")
	if c.Request.Context().Err() != nil {
		return
	}
	if !c.Writer.Written() {
		geminiInteractionError(c, http.StatusBadGateway, "Gemini interaction stream ended without a confirmed result")
		return
	}
	_ = helper.StringData(c, common.GetJsonString(gin.H{
		"event_type": "error",
		"error":      gin.H{"code": http.StatusBadGateway, "message": "Gemini interaction stream ended without a confirmed result"},
	}))
}
