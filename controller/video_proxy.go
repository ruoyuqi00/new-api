package controller

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

// videoProxyError returns a standardized OpenAI-style error response.
func videoProxyError(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    errType,
		},
	})
}

func xAIVideoProxyAuthorization(channel *model.Channel, task *model.Task, videoURL string) (string, error) {
	if channel == nil || task == nil || channel.Type != constant.ChannelTypeXai {
		return "", nil
	}
	target, err := url.Parse(strings.TrimSpace(videoURL))
	if err != nil || !target.IsAbs() || target.User != nil {
		return "", errors.New("xAI video content URL is invalid")
	}
	baseURL := strings.TrimSpace(channel.GetBaseURL())
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[channel.Type]
	}
	base, err := url.Parse(baseURL)
	if err != nil || !base.IsAbs() || base.User != nil {
		return "", errors.New("xAI channel base URL is invalid")
	}
	targetScheme := strings.ToLower(target.Scheme)
	baseScheme := strings.ToLower(base.Scheme)
	targetPort := target.Port()
	if targetPort == "" {
		if targetScheme == "http" {
			targetPort = "80"
		} else if targetScheme == "https" {
			targetPort = "443"
		}
	}
	basePort := base.Port()
	if basePort == "" {
		if baseScheme == "http" {
			basePort = "80"
		} else if baseScheme == "https" {
			basePort = "443"
		}
	}
	basePath := path.Clean(base.Path)
	if basePath == "." {
		basePath = "/"
	}
	targetPath := path.Clean(target.Path)
	if targetPath == "." {
		targetPath = "/"
	}
	sameOrigin := (targetScheme == "http" || targetScheme == "https") &&
		targetScheme == baseScheme && strings.EqualFold(target.Hostname(), base.Hostname()) && targetPort == basePort
	withinBasePath := basePath == "/" || targetPath == basePath || strings.HasPrefix(targetPath, basePath+"/")
	if !sameOrigin || !withinBasePath {
		return "", nil
	}
	apiKey := strings.TrimSpace(task.PrivateData.Key)
	if apiKey == "" {
		if channel.ChannelInfo.IsMultiKey {
			return "", errors.New("selected xAI video task key is unavailable")
		}
		apiKey = strings.TrimSpace(channel.Key)
	}
	if apiKey == "" {
		return "", errors.New("xAI video task key is unavailable")
	}
	return "Bearer " + apiKey, nil
}

func VideoProxy(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	userID := c.GetInt("id")
	task, exists, err := model.GetByTaskId(userID, taskID)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to query task %s: %s", taskID, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to query task")
		return
	}
	if !exists || task == nil || task.IsMusicTask() {
		videoProxyError(c, http.StatusNotFound, "invalid_request_error", "Task not found")
		return
	}

	if task.Status != model.TaskStatusSuccess {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error",
			fmt.Sprintf("Task is not completed yet, current status: %s", task.Status))
		return
	}

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to get channel for task %s: %s", taskID, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to retrieve channel information")
		return
	}
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	base, _ := url.Parse(baseURL)
	moon := base != nil && strings.EqualFold(base.Hostname(), "moon.sixai.cc")
	cangyuan := task.PrivateData.CangyuanVideo
	privateVideo := moon || cangyuan

	var videoURL string
	proxy := channel.GetSetting().Proxy
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to create proxy client for task %s: %s", taskID, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy client")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	method := http.MethodGet
	if privateVideo && c.Request.Method == http.MethodHead {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(ctx, method, "", nil)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to create request: %s", err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy request")
		return
	}

	switch {
	case cangyuan:
		videoURL = task.PrivateData.ResultURL
	case channel.Type == constant.ChannelTypeGemini:
		apiKey := task.PrivateData.Key
		if apiKey == "" {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Missing stored API key for Gemini task %s", taskID))
			videoProxyError(c, http.StatusInternalServerError, "server_error", "API key not stored for task")
			return
		}
		videoURL, err = getGeminiVideoURL(channel, task, apiKey)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to resolve Gemini video URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to resolve Gemini video URL")
			return
		}
		req.Header.Set("x-goog-api-key", apiKey)
	case channel.Type == constant.ChannelTypeVertexAi:
		videoURL, err = getVertexVideoURL(channel, task)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to resolve Vertex video URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to resolve Vertex video URL")
			return
		}
	case channel.Type == constant.ChannelTypeOpenAI || channel.Type == constant.ChannelTypeSora:
		videoURL = fmt.Sprintf("%s/v1/videos/%s/content", baseURL, task.GetUpstreamTaskID())
		req.Header.Set("Authorization", "Bearer "+channel.Key)
		if moon {
			key := strings.TrimSpace(task.PrivateData.Key)
			if key == "" && !channel.ChannelInfo.IsMultiKey {
				key = strings.TrimSpace(channel.Key)
			}
			if key == "" || task.PrivateData.UpstreamTaskID == "" {
				videoProxyError(c, http.StatusBadGateway, "server_error", "Video content is unavailable")
				return
			}
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("User-Agent", "Moon-API/1.0")
		}
	case channel.Type == constant.ChannelTypeXai:
		videoURL = task.GetResultURL()
		authorization, authErr := xAIVideoProxyAuthorization(channel, task, videoURL)
		if authErr != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to authorize xAI video content for task %s: %s", taskID, authErr.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
			return
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
	default:
		// Video URL is stored in PrivateData.ResultURL (fallback to FailReason for old data)
		videoURL = task.GetResultURL()
	}
	if privateVideo {
		for _, header := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
			if value := c.GetHeader(header); value != "" {
				req.Header.Set(header, value)
			}
		}
	}

	videoURL = strings.TrimSpace(videoURL)
	if videoURL == "" {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Video URL is empty for task %s", taskID))
		videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		return
	}

	if !cangyuan && strings.HasPrefix(videoURL, "data:") {
		if err := writeVideoDataURL(c, videoURL); err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to decode video data URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		}
		return
	}

	fetchSetting := system_setting.GetFetchSetting()
	if err := common.ValidateURLWithFetchSetting(videoURL, fetchSetting.EnableSSRFProtection || cangyuan, fetchSetting.AllowPrivateIp && !cangyuan, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, fetchSetting.ApplyIPFilterForDomain || cangyuan); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Video URL blocked for task %s: %v", taskID, err))
		message := fmt.Sprintf("request blocked: %v", err)
		if cangyuan {
			message = "Video content is unavailable"
		}
		videoProxyError(c, http.StatusForbidden, "server_error", message)
		return
	}

	req.URL, err = url.Parse(videoURL)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to parse URL %s: %s", videoURL, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy request")
		return
	}
	if cangyuan {
		if req.URL.Scheme != "https" || req.URL.User != nil {
			videoProxyError(c, http.StatusBadGateway, "server_error", "Video content is unavailable")
			return
		}
		scopedClient := *client
		scopedClient.CheckRedirect = func(redirected *http.Request, via []*http.Request) error {
			redirected.Header.Del("Referer")
			if len(via) >= 10 || redirected.URL.Scheme != "https" || redirected.URL.User != nil {
				return errors.New("invalid video redirect")
			}
			return common.ValidateURLWithFetchSetting(redirected.URL.String(), true, false, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, true)
		}
		client = &scopedClient
	}
	if moon && !cangyuan {
		scopedClient := *client
		originalRedirect := client.CheckRedirect
		scopedClient.CheckRedirect = func(redirected *http.Request, via []*http.Request) error {
			if redirected.URL.Scheme != base.Scheme || !strings.EqualFold(redirected.URL.Host, base.Host) {
				redirected.Header.Del("Authorization")
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if originalRedirect != nil {
				return originalRedirect(redirected, via)
			}
			return nil
		}
		client = &scopedClient
	}
	if channel.Type == constant.ChannelTypeXai && !cangyuan {
		initiallyAuthorized := req.Header.Get("Authorization") != ""
		baseClient := client
		scopedClient := *baseClient
		originalRedirect := baseClient.CheckRedirect
		scopedClient.CheckRedirect = func(redirected *http.Request, via []*http.Request) error {
			redirected.Header.Del("Authorization")
			if initiallyAuthorized {
				authorization, authErr := xAIVideoProxyAuthorization(channel, task, redirected.URL.String())
				if authErr != nil {
					return authErr
				}
				if authorization != "" {
					redirected.Header.Set("Authorization", authorization)
				}
			}
			if originalRedirect != nil {
				return originalRedirect(redirected, via)
			}
			return nil
		}
		client = &scopedClient
	}

	resp, err := client.Do(req)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to fetch video from %s: %s", videoURL, err.Error()))
		videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		return
	}
	defer resp.Body.Close()

	privateContentStatus := privateVideo && (resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.StatusCode == http.StatusNotModified)
	if resp.StatusCode != http.StatusOK && !privateContentStatus {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Upstream returned status %d for %s", resp.StatusCode, videoURL))
		videoProxyError(c, http.StatusBadGateway, "server_error",
			fmt.Sprintf("Upstream service returned status %d", resp.StatusCode))
		return
	}

	if cangyuan {
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			c.Header("Content-Range", resp.Header.Get("Content-Range"))
			c.Status(resp.StatusCode)
			return
		}
		if resp.StatusCode != http.StatusNotModified {
			mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
			if !strings.HasPrefix(mediaType, "video/") && mediaType != "application/octet-stream" {
				videoProxyError(c, http.StatusBadGateway, "server_error", "Video content is unavailable")
				return
			}
		}
		c.Header("X-Content-Type-Options", "nosniff")
	}
	for key, values := range resp.Header {
		if privateVideo {
			if cangyuan && strings.EqualFold(key, "content-disposition") {
				continue
			}
			switch strings.ToLower(key) {
			case "content-type", "content-length", "content-range", "accept-ranges", "etag", "last-modified", "content-disposition":
			default:
				continue
			}
		}
		for _, value := range values {
			c.Writer.Header().Add(key, value)
		}
	}

	c.Writer.Header().Set("Cache-Control", "public, max-age=86400")
	if privateVideo {
		c.Writer.Header().Set("Cache-Control", "private, no-store")
	}
	c.Writer.WriteHeader(resp.StatusCode)
	if privateVideo && (method == http.MethodHead || resp.StatusCode == http.StatusNotModified) {
		c.Writer.WriteHeaderNow()
		return
	}
	if _, err = io.Copy(c.Writer, resp.Body); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to stream video content: %s", err.Error()))
	}
}

func writeVideoDataURL(c *gin.Context, dataURL string) error {
	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid data url")
	}

	header := parts[0]
	payload := parts[1]
	if !strings.HasPrefix(header, "data:") || !strings.Contains(header, ";base64") {
		return fmt.Errorf("unsupported data url")
	}

	mimeType := strings.TrimPrefix(header, "data:")
	mimeType = strings.TrimSuffix(mimeType, ";base64")
	if mimeType == "" {
		mimeType = "video/mp4"
	}

	videoBytes, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		videoBytes, err = base64.RawStdEncoding.DecodeString(payload)
		if err != nil {
			return err
		}
	}

	c.Writer.Header().Set("Content-Type", mimeType)
	c.Writer.Header().Set("Cache-Control", "public, max-age=86400")
	c.Writer.WriteHeader(http.StatusOK)
	_, err = c.Writer.Write(videoBytes)
	return err
}
