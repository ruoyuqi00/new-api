package model

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
)

func yucoreMediaCapabilityForTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig) YucoreMediaModelCapability {
	capability, ok := config.ModelCapabilities[task.ModelId]
	if !ok {
		for modelID, candidate := range config.ModelCapabilities {
			if strings.EqualFold(strings.TrimSpace(modelID), task.ModelId) {
				capability = candidate
				break
			}
		}
	}

	capability.Transport = strings.ToLower(strings.TrimSpace(capability.Transport))
	switch capability.Transport {
	case "async-image-task", "async-video-task":
		capability.Transport = yucoreMediaTransportAsyncTask
	case yucoreMediaTransportSyncImage, yucoreMediaTransportAsyncTask:
	default:
		if task.Kind == "video" {
			capability.Transport = yucoreMediaTransportAsyncTask
		} else {
			capability.Transport = yucoreMediaTransportSyncImage
		}
	}

	if strings.TrimSpace(capability.CreatePath) == "" {
		if capability.Transport == yucoreMediaTransportAsyncTask {
			capability.CreatePath = "/v1/videos"
		} else {
			capability.CreatePath = "/v1/images/generations"
		}
	}
	if strings.TrimSpace(capability.EditPath) == "" {
		capability.EditPath = "/v1/images/edits"
	}
	if strings.TrimSpace(capability.StatusPath) == "" {
		capability.StatusPath = "/v1/videos/{task_id}"
	}

	capability.DurationPolicy = strings.ToLower(strings.TrimSpace(capability.DurationPolicy))
	switch capability.DurationPolicy {
	case yucoreMediaDurationPolicyDuration, yucoreMediaDurationPolicySeconds, yucoreMediaDurationPolicyFixed, yucoreMediaDurationPolicyNone:
	default:
		if task.Kind == "video" {
			capability.DurationPolicy = yucoreMediaDurationPolicySeconds
		} else {
			capability.DurationPolicy = yucoreMediaDurationPolicyNone
		}
	}
	if capability.PollIntervalSeconds <= 0 {
		capability.PollIntervalSeconds = 5
	}
	if capability.MaxReferenceImages <= 0 {
		if capability.ReferenceLimits.Images > 0 {
			capability.MaxReferenceImages = capability.ReferenceLimits.Images
		} else if task.Kind == "video" {
			capability.MaxReferenceImages = 8
		} else {
			capability.MaxReferenceImages = 16
		}
	}
	return capability
}

func yucoreMediaCapabilityModel(task *YucoreMediaTask, capability YucoreMediaModelCapability) string {
	if upstreamModel := strings.TrimSpace(capability.UpstreamModel); upstreamModel != "" {
		return upstreamModel
	}
	return task.ModelId
}

func yucoreMediaCapabilityAllowsParameter(capability YucoreMediaModelCapability, parameter string) bool {
	if len(capability.AllowedParameters) == 0 {
		return true
	}
	for _, allowed := range capability.AllowedParameters {
		if strings.EqualFold(strings.TrimSpace(allowed), parameter) {
			return true
		}
	}
	return false
}

func getOrCreateYucoreMediaManagedToken(userID int, group string) (*Token, error) {
	group = strings.TrimSpace(group)
	if userID <= 0 || group == "" {
		return nil, errors.New("invalid YuCore managed token identity")
	}
	var token Token
	now := common.GetTimestamp()
	tokenIdentity := map[string]any{
		"user_id": userID,
		"name":    "yucore-studio-managed",
		"group":   group,
		"status":  common.TokenStatusEnabled,
	}
	err := DB.Where(tokenIdentity).Where("expired_time = -1 OR expired_time > ?", now).
		Order("id DESC").First(&token).Error
	if err == nil {
		return &token, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	key, err := common.GenerateKey()
	if err != nil {
		return nil, err
	}
	token = Token{
		UserId:         userID,
		Name:           "yucore-studio-managed",
		Key:            key,
		Status:         common.TokenStatusEnabled,
		CreatedTime:    now,
		AccessedTime:   now,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		Group:          group,
	}
	if err := token.Insert(); err != nil {
		var existing Token
		lookupErr := DB.Where(tokenIdentity).
			Order("id DESC").First(&existing).Error
		if lookupErr == nil {
			return &existing, nil
		}
		return nil, err
	}
	return &token, nil
}

func yucoreMediaOpenAIConfigForTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig) (yucoreMediaAdapterConfig, error) {
	if yucoreMediaTaskAdapter(task) != YucoreMediaAdapterYuAPIChannel {
		return config, nil
	}
	config.ManagedTokenGroup = yucoreMediaTaskBillingGroup(task, config)
	token, err := getOrCreateYucoreMediaManagedToken(task.UserId, config.ManagedTokenGroup)
	if err != nil {
		return config, err
	}
	config.APIKey = token.GetFullKey()
	return config, nil
}

func yucoreMediaRoutedTaskID(task *YucoreMediaTask, providerTaskID string) string {
	providerTaskID = strings.TrimSpace(providerTaskID)
	if providerTaskID == "" || yucoreMediaTaskAdapter(task) != YucoreMediaAdapterYuAPIChannel {
		return providerTaskID
	}

	var routedTasks []Task
	if err := DB.Where("user_id = ? AND created_at >= ?", task.UserId, common.GetTimestamp()-60).
		Order("id DESC").Limit(10).Find(&routedTasks).Error; err != nil {
		return providerTaskID
	}
	for _, routedTask := range routedTasks {
		if routedTask.PrivateData.UpstreamTaskID != providerTaskID {
			continue
		}
		originModel := strings.TrimSpace(routedTask.Properties.OriginModelName)
		upstreamModel := strings.TrimSpace(routedTask.Properties.UpstreamModelName)
		if originModel == task.ModelId || upstreamModel == task.ModelId {
			return routedTask.TaskID
		}
	}
	return providerTaskID
}

func yucoreMediaOpenAIURL(baseURL string, endpointPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("invalid YuCore media base URL")
	}
	endpointPath = "/" + strings.TrimLeft(strings.TrimSpace(endpointPath), "/")
	parsedEndpoint, err := url.Parse(endpointPath)
	if err != nil {
		return "", errors.New("invalid YuCore media endpoint path")
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	baseEscapedPath := strings.TrimRight(parsed.EscapedPath(), "/")
	if strings.HasSuffix(basePath, "/v1") && strings.HasPrefix(parsedEndpoint.Path, "/v1/") {
		parsed.Path = basePath + strings.TrimPrefix(parsedEndpoint.Path, "/v1")
		parsed.RawPath = baseEscapedPath + strings.TrimPrefix(parsedEndpoint.EscapedPath(), "/v1")
	} else {
		parsed.Path = basePath + parsedEndpoint.Path
		parsed.RawPath = baseEscapedPath + parsedEndpoint.EscapedPath()
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func yucoreMediaTaskDuration(task *YucoreMediaTask) int {
	metadata := yucoreMediaMetadataMap(task.Metadata)
	for _, key := range []string{"duration", "durationSeconds", "duration_seconds"} {
		if value := yucoreMediaIntValue(metadata[key]); value > 0 {
			return value
		}
	}
	return 0
}

func buildOpenAICompatibleAsyncPayload(task *YucoreMediaTask, capability YucoreMediaModelCapability) map[string]any {
	payload := map[string]any{
		"model":  yucoreMediaCapabilityModel(task, capability),
		"prompt": task.Prompt,
	}
	allowsParameter := func(parameter string) bool {
		for _, allowed := range capability.AllowedParameters {
			if strings.EqualFold(strings.TrimSpace(allowed), parameter) {
				return true
			}
		}
		return false
	}
	if task.NegativePrompt != "" && allowsParameter("negative_prompt") {
		payload["negative_prompt"] = task.NegativePrompt
	}
	metadata := yucoreMediaMetadataMap(task.Metadata)
	resolution := yucoreMediaStringValue(metadata["resolution"])
	if resolution == "" {
		resolution = strings.TrimSpace(task.Size)
	}
	customImageDimensions := strings.EqualFold(strings.TrimSpace(task.Kind), "image") &&
		strings.ContainsAny(resolution, "xX*×")
	if resolution != "" && !strings.EqualFold(resolution, "auto") {
		if strings.EqualFold(strings.TrimSpace(task.Kind), "image") {
			resolution = normalizeYucoreMediaImageSize(resolution, task.AspectRatio)
		}
		if allowsParameter("resolution") {
			payload["resolution"] = resolution
		} else if allowsParameter("size") {
			payload["size"] = resolution
		}
	}
	if !customImageDimensions && task.AspectRatio != "" && !strings.EqualFold(task.AspectRatio, "auto") && allowsParameter("aspect_ratio") {
		payload["aspect_ratio"] = task.AspectRatio
	} else if !customImageDimensions && task.AspectRatio != "" && !strings.EqualFold(task.AspectRatio, "auto") && allowsParameter("ratio") {
		payload["ratio"] = task.AspectRatio
	}
	if capability.ResponseFormat != "" && allowsParameter("response_format") {
		payload["response_format"] = capability.ResponseFormat
	}

	images := make([]string, 0)
	videos := make([]string, 0)
	audios := make([]string, 0)
	firstFrames := make([]string, 0, 1)
	lastFrames := make([]string, 0, 1)
	var references []YucoreMediaReferenceInput
	if task.Inputs != "" {
		if err := common.Unmarshal([]byte(task.Inputs), &references); err != nil {
			references = nil
		}
	}
	for _, reference := range references {
		referenceURL := strings.TrimSpace(reference.URL)
		if referenceURL == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(reference.Role)) {
		case "", "image":
			images = append(images, referenceURL)
		case "video":
			videos = append(videos, referenceURL)
		case "audio":
			audios = append(audios, referenceURL)
		case "first_frame":
			firstFrames = append(firstFrames, referenceURL)
		case "last_frame":
			lastFrames = append(lastFrames, referenceURL)
		}
	}

	hasFrameReferences := len(firstFrames) > 0 || len(lastFrames) > 0
	if hasFrameReferences {
		if len(firstFrames) > 0 && allowsParameter("first_image_url") {
			payload["first_image_url"] = firstFrames[0]
		}
		if len(lastFrames) > 0 && allowsParameter("last_image_url") {
			payload["last_image_url"] = lastFrames[0]
		}
	} else {
		switch {
		case len(images) > 0 && allowsParameter("reference_image_urls"):
			payload["reference_image_urls"] = images
		case len(images) > 0 && allowsParameter("image_urls"):
			payload["image_urls"] = images
		case len(images) == 1 && allowsParameter("image_url"):
			payload["image_url"] = images[0]
		case len(images) == 1 && allowsParameter("image"):
			payload["image"] = images[0]
		case len(images) > 1 && allowsParameter("images"):
			payload["images"] = images
		}
		if len(videos) > 0 && allowsParameter("reference_videos") {
			payload["reference_videos"] = videos
		} else if len(videos) > 0 && allowsParameter("video_url") {
			payload["video_url"] = videos[0]
		} else if len(videos) > 0 && allowsParameter("video") {
			payload["video"] = videos[0]
		}
		if len(audios) > 0 && allowsParameter("reference_audios") {
			payload["reference_audios"] = audios
		}
	}

	if generateAudio, ok := metadata["generate_audio"].(bool); ok {
		if allowsParameter("generate_audio") {
			payload["generate_audio"] = generateAudio
		} else if allowsParameter("audio") {
			payload["audio"] = generateAudio
		}
	}
	if allowsParameter("seed") {
		var canonicalMetadata struct {
			Seed *int64 `json:"seed"`
		}
		if err := common.Unmarshal([]byte(task.Metadata), &canonicalMetadata); err == nil && canonicalMetadata.Seed != nil {
			payload["seed"] = *canonicalMetadata.Seed
		}
	}

	duration := yucoreMediaTaskDuration(task)
	if duration <= 0 && capability.DurationPolicy == yucoreMediaDurationPolicyFixed {
		duration = capability.FixedDurationSeconds
	}
	switch capability.DurationPolicy {
	case yucoreMediaDurationPolicyDuration:
		if duration > 0 && allowsParameter("duration") {
			payload["duration"] = duration
		}
	case yucoreMediaDurationPolicySeconds:
		if duration > 0 && allowsParameter("seconds") {
			payload["seconds"] = strconv.Itoa(duration)
		}
	}
	return payload
}

func requestOpenAICompatibleJSON(config yucoreMediaAdapterConfig, method string, endpointPath string, body any) (map[string]any, error) {
	endpoint, err := yucoreMediaOpenAIURL(config.BaseURL, endpointPath)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		rawBody, err := common.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(rawBody)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: time.Duration(config.TimeoutSeconds) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("YuCore media upstream returned %d", resp.StatusCode)
	}
	payload := map[string]any{}
	if len(responseBody) > 0 {
		if err := common.Unmarshal(responseBody, &payload); err != nil {
			return nil, err
		}
	}
	return payload, nil
}

func openAICompatibleTaskRows(payload map[string]any) []map[string]any {
	rows := make([]map[string]any, 0, 3)
	if payload == nil {
		return rows
	}
	if data := yucoreMediaMapValue(payload["data"]); data != nil {
		if task := yucoreMediaMapValue(data["task"]); task != nil {
			rows = append(rows, task)
		}
		rows = append(rows, data)
	}
	return append(rows, payload)
}

func openAICompatibleTaskID(payload map[string]any) string {
	for _, row := range openAICompatibleTaskRows(payload) {
		if taskID := yucoreMediaFirstString(row, "task_id", "taskId", "id"); taskID != "" {
			return taskID
		}
	}
	return ""
}

func submitOpenAICompatibleAsyncTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig, capability YucoreMediaModelCapability) (map[string]any, string, string, error) {
	payload, err := requestOpenAICompatibleJSON(config, http.MethodPost, capability.CreatePath, buildOpenAICompatibleAsyncPayload(task, capability))
	if err != nil {
		return nil, "", "", err
	}
	providerTaskID := openAICompatibleTaskID(payload)
	if providerTaskID == "" {
		return nil, "", "", errors.New("YuCore media upstream returned no task ID")
	}
	return payload, yucoreMediaRoutedTaskID(task, providerTaskID), providerTaskID, nil
}

func yucoreMediaMetadataStringList(metadata map[string]any, key string) []string {
	values := make([]string, 0)
	for _, item := range yucoreMediaSliceValue(metadata[key]) {
		if value := yucoreMediaStringValue(item); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func yucoreMediaMetadataStatusMap(metadata map[string]any, key string) map[string]string {
	statuses := make(map[string]string)
	rows, ok := metadata[key].(map[string]any)
	if !ok {
		return statuses
	}
	for taskID, value := range rows {
		if status := yucoreMediaStringValue(value); status != "" {
			statuses[taskID] = status
		}
	}
	return statuses
}

func yucoreMediaMetadataAssets(metadata map[string]any, key string) []YucoreMediaAsset {
	raw, err := common.Marshal(metadata[key])
	if err != nil {
		return nil
	}
	var assets []YucoreMediaAsset
	if err := common.Unmarshal(raw, &assets); err != nil {
		return nil
	}
	return assets
}

func persistOpenAICompatibleAsyncBatchState(task *YucoreMediaTask, ids []string, statuses map[string]string, assets []YucoreMediaAsset) error {
	metadata := yucoreMediaMetadataMap(task.Metadata)
	metadata["upstream_task_ids"] = ids
	metadata["upstream_task_statuses"] = statuses
	metadata["upstream_completed_assets"] = assets
	metadata["last_status_at"] = common.GetTimestamp()
	rawMetadata, err := common.Marshal(metadata)
	if err != nil {
		return err
	}
	task.Metadata = string(rawMetadata)
	return nil
}

func openAICompatibleTaskStatus(payload map[string]any) string {
	for _, row := range openAICompatibleTaskRows(payload) {
		if rawStatus := yucoreMediaFirstString(row, "status", "state"); rawStatus != "" {
			return yucoreMediaUAGStatus(rawStatus)
		}
	}
	return YucoreMediaTaskStatusProcessing
}

func openAICompatibleTaskProgress(payload map[string]any) int {
	for _, row := range openAICompatibleTaskRows(payload) {
		for _, key := range []string{"progress", "progress_percent", "progressPercent"} {
			if progress := yucoreMediaIntValue(row[key]); progress > 0 {
				return min(progress, 100)
			}
		}
	}
	return 0
}

func appendOpenAICompatibleResultURL(urls []string, seen map[string]struct{}, value any) []string {
	resultURL := yucoreMediaStringValue(value)
	if resultURL == "" {
		return urls
	}
	if _, ok := seen[resultURL]; ok {
		return urls
	}
	seen[resultURL] = struct{}{}
	return append(urls, resultURL)
}

func mergeOpenAICompatibleResultRow(inherited map[string]any, row map[string]any) map[string]any {
	merged := make(map[string]any, len(inherited)+len(row))
	for key, value := range inherited {
		switch key {
		case "video_url", "videoUrl", "image_url", "imageUrl", "content_url", "contentUrl", "url",
			"result", "content", "output", "outputs", "results", "images", "videos":
			continue
		}
		merged[key] = value
	}
	for key, value := range row {
		if key != "metadata" {
			merged[key] = value
		}
	}
	metadata := map[string]any{}
	for key, value := range yucoreMediaMapValue(inherited["metadata"]) {
		metadata[key] = value
	}
	for key, value := range yucoreMediaMapValue(row["metadata"]) {
		metadata[key] = value
	}
	if len(metadata) > 0 {
		merged["metadata"] = metadata
	}
	return merged
}

func collectOpenAICompatibleResultRows(resultRows []map[string]any, inherited map[string]any, row map[string]any, depth int) []map[string]any {
	if row == nil || depth > 4 {
		return resultRows
	}
	mergedRow := mergeOpenAICompatibleResultRow(inherited, row)
	if yucoreMediaFirstString(mergedRow, "video_url", "videoUrl", "image_url", "imageUrl", "content_url", "contentUrl", "url") != "" {
		resultRows = append(resultRows, mergedRow)
	}
	for _, key := range []string{"result", "content", "output", "outputs", "results", "images", "videos"} {
		value := row[key]
		if nested := yucoreMediaMapValue(value); nested != nil {
			resultRows = collectOpenAICompatibleResultRows(resultRows, mergedRow, nested, depth+1)
			continue
		}
		for _, item := range yucoreMediaSliceValue(value) {
			if nested := yucoreMediaMapValue(item); nested != nil {
				resultRows = collectOpenAICompatibleResultRows(resultRows, mergedRow, nested, depth+1)
			} else if resultURL := yucoreMediaStringValue(item); resultURL != "" {
				resultRows = append(resultRows, mergeOpenAICompatibleResultRow(mergedRow, map[string]any{"url": resultURL}))
			}
		}
		if resultURL := yucoreMediaStringValue(value); resultURL != "" {
			resultRows = append(resultRows, mergeOpenAICompatibleResultRow(mergedRow, map[string]any{"url": resultURL}))
		}
	}
	if metadata := yucoreMediaMapValue(row["metadata"]); metadata != nil {
		resultRows = collectOpenAICompatibleResultRows(resultRows, mergedRow, metadata, depth+1)
		for _, item := range yucoreMediaSliceValue(metadata["result_urls"]) {
			if resultURL := yucoreMediaStringValue(item); resultURL != "" {
				resultRows = append(resultRows, mergeOpenAICompatibleResultRow(mergedRow, map[string]any{"url": resultURL}))
			}
		}
	}
	return resultRows
}

func openAICompatibleResultRows(payload map[string]any) []map[string]any {
	rows := openAICompatibleTaskRows(payload)
	if dataRows := yucoreMediaSliceValue(payload["data"]); len(dataRows) > 0 {
		for _, item := range dataRows {
			if row := yucoreMediaMapValue(item); row != nil {
				rows = append(rows, row)
			}
		}
	}
	resultRows := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		resultRows = collectOpenAICompatibleResultRows(resultRows, nil, row, 0)
	}
	return resultRows
}

func openAICompatibleResultURLs(payload map[string]any) []string {
	urls := make([]string, 0, 2)
	seen := map[string]struct{}{}
	for _, row := range openAICompatibleResultRows(payload) {
		resultURL := yucoreMediaFirstString(row, "video_url", "videoUrl", "image_url", "imageUrl", "content_url", "contentUrl", "url")
		urls = appendOpenAICompatibleResultURL(urls, seen, resultURL)
	}
	return urls
}

func openAICompatibleResultString(row map[string]any, keys ...string) string {
	if value := yucoreMediaFirstString(row, keys...); value != "" {
		return value
	}
	return yucoreMediaFirstString(yucoreMediaMapValue(row["metadata"]), keys...)
}

func openAICompatibleResultInt(row map[string]any, keys ...string) int {
	for _, key := range keys {
		if value := yucoreMediaIntValue(row[key]); value != 0 {
			return value
		}
	}
	metadata := yucoreMediaMapValue(row["metadata"])
	for _, key := range keys {
		if value := yucoreMediaIntValue(metadata[key]); value != 0 {
			return value
		}
	}
	return 0
}

func openAICompatibleTaskError(payload map[string]any) string {
	for _, row := range openAICompatibleTaskRows(payload) {
		if errRow := yucoreMediaMapValue(row["error"]); errRow != nil {
			if message := yucoreMediaFirstString(errRow, "message", "detail", "code"); message != "" {
				return message
			}
		}
		if message := yucoreMediaFirstString(row, "error_message", "errorMessage", "message", "detail"); message != "" {
			return message
		}
	}
	return "YuCore media upstream task failed"
}

func buildOpenAICompatibleTaskAssets(task *YucoreMediaTask, payload map[string]any) []YucoreMediaAsset {
	resultRows := openAICompatibleResultRows(payload)
	assets := make([]YucoreMediaAsset, 0, len(resultRows))
	seen := map[string]struct{}{}
	upstreamStatus := ""
	for _, row := range openAICompatibleTaskRows(payload) {
		if upstreamStatus = yucoreMediaFirstString(row, "status", "state"); upstreamStatus != "" {
			break
		}
	}
	for _, resultRow := range resultRows {
		resultURL := yucoreMediaFirstString(resultRow, "video_url", "videoUrl", "image_url", "imageUrl", "content_url", "contentUrl", "url")
		if resultURL == "" {
			continue
		}
		if _, ok := seen[resultURL]; ok {
			continue
		}
		seen[resultURL] = struct{}{}
		index := len(assets)
		mimeType := "image/png"
		if task.Kind == "video" {
			mimeType = "video/mp4"
		} else {
			ext := strings.ToLower(path.Ext(strings.Split(resultURL, "?")[0]))
			if ext == ".jpg" || ext == ".jpeg" {
				mimeType = "image/jpeg"
			} else if ext == ".webp" {
				mimeType = "image/webp"
			}
		}
		if normalizedMimeType := openAICompatibleResultString(resultRow, "mime_type", "mimeType", "content_type", "contentType"); normalizedMimeType != "" {
			mimeType = normalizedMimeType
		}
		assetURL := fmt.Sprintf("/api/yucore/media/tasks/%s/assets/%d", task.TaskId, index)
		sourceThumbnailURL := openAICompatibleResultString(resultRow, "thumbnail_url", "thumbnailUrl", "thumb_url", "thumbUrl")
		metadata := map[string]any{
			"adapter": YucoreMediaAdapterOpenAICompatible,
		}
		if upstreamStatus != "" {
			metadata["upstream_status"] = upstreamStatus
		}
		assets = append(assets, YucoreMediaAsset{
			Id:             fmt.Sprintf("%s_asset_%d", task.TaskId, index),
			Kind:           task.Kind,
			Url:            assetURL,
			ThumbUrl:       assetURL + "?variant=" + YucoreMediaAssetVariantThumbnail,
			SourceUrl:      resultURL,
			SourceThumbUrl: sourceThumbnailURL,
			Label:          fmt.Sprintf("%s result %d", task.ModelId, index+1),
			Width:          openAICompatibleResultInt(resultRow, "width"),
			Height:         openAICompatibleResultInt(resultRow, "height"),
			DurationMs:     openAICompatibleResultInt(resultRow, "duration_ms", "durationMs"),
			MimeType:       mimeType,
			Metadata:       metadata,
		})
	}
	return assets
}

func applyOpenAICompatibleTaskPayload(task *YucoreMediaTask, payload map[string]any, capability YucoreMediaModelCapability) error {
	status := openAICompatibleTaskStatus(payload)
	metadataPatch := map[string]any{
		"last_status_at": common.GetTimestamp(),
		"transport":      capability.Transport,
		"upstream_model": yucoreMediaCapabilityModel(task, capability),
	}
	for _, row := range openAICompatibleTaskRows(payload) {
		if upstreamStatus := yucoreMediaFirstString(row, "status", "state"); upstreamStatus != "" {
			metadataPatch["upstream_status"] = upstreamStatus
			break
		}
	}
	metadata := yucoreMediaMetadataMap(task.Metadata)
	delete(metadata, "last_status_error")
	for key, value := range metadataPatch {
		metadata[key] = value
	}
	if rawMetadata, err := common.Marshal(metadata); err == nil {
		task.Metadata = string(rawMetadata)
	}
	if status == YucoreMediaTaskStatusCompleted {
		assets := buildOpenAICompatibleTaskAssets(task, payload)
		if len(assets) == 0 {
			return errors.New("YuCore media upstream completed without result assets")
		}
		return settleYucoreMediaTaskWithAssets(task, assets)
	}
	if status == YucoreMediaTaskStatusFailed {
		return failYucoreMediaTask(task, errors.New(openAICompatibleTaskError(payload)))
	}
	if status == YucoreMediaTaskStatusCanceled {
		task.Status = status
		task.Progress = 0
		task.UpdatedTime = common.GetTimestamp()
		if err := DB.Model(task).Select("status", "progress", "metadata", "updated_time").Updates(task).Error; err != nil {
			return err
		}
		notifyYucoreMediaTaskTerminalBackflow(task)
		return nil
	}
	task.Status = status
	if progress := openAICompatibleTaskProgress(payload); progress > task.Progress {
		task.Progress = progress
	}
	task.UpdatedTime = common.GetTimestamp()
	return DB.Model(task).Select("status", "progress", "metadata", "updated_time").Updates(task).Error
}

func runOpenAICompatibleAsyncTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig, capability YucoreMediaModelCapability) error {
	if task.Count <= 1 {
		payload, acceptedTaskID, providerTaskID, err := submitOpenAICompatibleAsyncTask(task, config, capability)
		if err != nil {
			return err
		}
		metadataPatch := map[string]any{"upstream_task_id": acceptedTaskID}
		if acceptedTaskID != providerTaskID {
			metadataPatch["provider_task_id"] = providerTaskID
		}
		task.Metadata = mergeYucoreMediaMetadata(task.Metadata, metadataPatch)
		return applyOpenAICompatibleTaskPayload(task, payload, capability)
	}

	ids := make([]string, 0, task.Count)
	statuses := make(map[string]string, task.Count)
	assets := make([]YucoreMediaAsset, 0, task.Count)
	for index := 0; index < task.Count; index++ {
		payload, acceptedTaskID, _, err := submitOpenAICompatibleAsyncTask(task, config, capability)
		if err != nil {
			return fmt.Errorf("video batch submission failed after %d of %d tasks: %w", index, task.Count, err)
		}
		status := openAICompatibleTaskStatus(payload)
		if status == YucoreMediaTaskStatusFailed {
			return errors.New(openAICompatibleTaskError(payload))
		}
		if status == YucoreMediaTaskStatusCompleted {
			completedAssets := buildOpenAICompatibleTaskAssets(task, payload)
			if len(completedAssets) == 0 {
				return errors.New("YuCore media upstream completed without result assets")
			}
			assets = append(assets, completedAssets...)
			statuses[acceptedTaskID] = status
			continue
		}
		ids = append(ids, acceptedTaskID)
		statuses[acceptedTaskID] = status
	}
	if len(assets) >= task.Count {
		reindexYucoreMediaAssets(task, assets[:task.Count])
		return settleYucoreMediaTaskWithAssets(task, assets[:task.Count])
	}
	if err := persistOpenAICompatibleAsyncBatchState(task, ids, statuses, assets); err != nil {
		return err
	}
	task.Progress = 24 + int(float64(len(assets))*72/float64(task.Count))
	if task.Progress > 96 {
		task.Progress = 96
	}
	task.UpdatedTime = common.GetTimestamp()
	return DB.Model(task).Select("status", "progress", "metadata", "updated_time").Updates(task).Error
}

func refreshOpenAICompatibleYucoreTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig) error {
	capability := yucoreMediaCapabilityForTask(task, config)
	if capability.Transport != yucoreMediaTransportAsyncTask {
		return nil
	}
	metadata := yucoreMediaMetadataMap(task.Metadata)
	if ids := yucoreMediaMetadataStringList(metadata, "upstream_task_ids"); len(ids) > 0 {
		return refreshOpenAICompatibleAsyncBatchTask(task, config, capability, ids)
	}
	upstreamTaskID := yucoreMediaStringValue(metadata["upstream_task_id"])
	if upstreamTaskID == "" {
		return nil
	}
	lastStatusAt := int64(yucoreMediaIntValue(metadata["last_status_at"]))
	if lastStatusAt > 0 && common.GetTimestamp()-lastStatusAt < int64(capability.PollIntervalSeconds) {
		return nil
	}
	statusPath := strings.ReplaceAll(capability.StatusPath, "{task_id}", url.PathEscape(upstreamTaskID))
	payload, err := requestOpenAICompatibleJSON(config, http.MethodGet, statusPath, nil)
	if err != nil {
		return err
	}
	return applyOpenAICompatibleTaskPayload(task, payload, capability)
}

func refreshOpenAICompatibleAsyncBatchTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig, capability YucoreMediaModelCapability, ids []string) error {
	metadata := yucoreMediaMetadataMap(task.Metadata)
	statuses := yucoreMediaMetadataStatusMap(metadata, "upstream_task_statuses")
	assets := yucoreMediaMetadataAssets(metadata, "upstream_completed_assets")
	for _, upstreamTaskID := range ids {
		if strings.EqualFold(statuses[upstreamTaskID], YucoreMediaTaskStatusCompleted) {
			continue
		}
		lastStatusAt := int64(yucoreMediaIntValue(metadata["last_status_at"]))
		if lastStatusAt > 0 && common.GetTimestamp()-lastStatusAt < int64(capability.PollIntervalSeconds) {
			continue
		}
		statusPath := strings.ReplaceAll(capability.StatusPath, "{task_id}", url.PathEscape(upstreamTaskID))
		payload, err := requestOpenAICompatibleJSON(config, http.MethodGet, statusPath, nil)
		if err != nil {
			return err
		}
		status := openAICompatibleTaskStatus(payload)
		statuses[upstreamTaskID] = status
		switch status {
		case YucoreMediaTaskStatusCompleted:
			completedAssets := buildOpenAICompatibleTaskAssets(task, payload)
			if len(completedAssets) == 0 {
				return errors.New("YuCore media upstream completed without result assets")
			}
			assets = append(assets, completedAssets...)
		case YucoreMediaTaskStatusFailed:
			return failYucoreMediaTask(task, errors.New(openAICompatibleTaskError(payload)))
		case YucoreMediaTaskStatusCanceled:
			task.Status = status
			task.Progress = 0
			task.UpdatedTime = common.GetTimestamp()
			return DB.Model(task).Select("status", "progress", "updated_time").Updates(task).Error
		}
	}
	if len(assets) >= task.Count {
		reindexYucoreMediaAssets(task, assets[:task.Count])
		return settleYucoreMediaTaskWithAssets(task, assets[:task.Count])
	}
	if err := persistOpenAICompatibleAsyncBatchState(task, ids, statuses, assets); err != nil {
		return err
	}
	task.Progress = 24 + int(float64(len(assets))*72/float64(max(task.Count, 1)))
	if task.Progress > 96 {
		task.Progress = 96
	}
	task.UpdatedTime = common.GetTimestamp()
	return DB.Model(task).Select("status", "progress", "metadata", "updated_time").Updates(task).Error
}

func readOpenAICompatibleReference(source string, timeoutSeconds int) ([]byte, string, error) {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "data:") {
		header, encoded, ok := strings.Cut(source, ",")
		if !ok || !strings.Contains(header, ";base64") || !strings.HasPrefix(header, "data:image/") {
			return nil, "", errors.New("reference image data URL is invalid")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, "", errors.New("reference image data URL is invalid")
		}
		if len(data) == 0 || len(data) > 25<<20 {
			return nil, "", errors.New("reference image must be between 1 byte and 25MB")
		}
		mimeType := strings.TrimPrefix(strings.Split(header, ";")[0], "data:")
		if detected := strings.Split(http.DetectContentType(data), ";")[0]; !strings.HasPrefix(detected, "image/") {
			return nil, "", errors.New("reference image data URL is invalid")
		}
		return data, mimeType, nil
	}

	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, "", errors.New("reference image must use a public HTTPS URL")
	}
	fetchSetting := system_setting.GetFetchSetting()
	validateURL := func(rawURL string) error {
		parsedURL, err := url.Parse(rawURL)
		if err != nil || parsedURL.Scheme != "https" {
			return errors.New("reference image redirect must use HTTPS")
		}
		return common.ValidateURLWithFetchSetting(rawURL, fetchSetting.EnableSSRFProtection, fetchSetting.AllowPrivateIp, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, fetchSetting.ApplyIPFilterForDomain)
	}
	if err := validateURL(source); err != nil {
		return nil, "", fmt.Errorf("reference image URL rejected: %w", err)
	}
	client := &http.Client{
		Timeout: time.Duration(timeoutSeconds) * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many reference image redirects")
			}
			return validateURL(req.URL.String())
		},
	}
	resp, err := client.Get(source)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, "", fmt.Errorf("reference image returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (25<<20)+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > 25<<20 {
		return nil, "", errors.New("reference image must be between 1 byte and 25MB")
	}
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0])
	}
	if !strings.HasPrefix(mimeType, "image/") {
		return nil, "", errors.New("reference URL did not return an image")
	}
	return data, mimeType, nil
}

func runOpenAICompatibleYucoreImageEditTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig, capability YucoreMediaModelCapability) error {
	requestedCount := max(task.Count, 1)
	assets := make([]YucoreMediaAsset, 0, requestedCount)
	remaining := requestedCount
	batchLimit := 1
	if yucoreMediaCapabilityAllowsParameter(capability, "n") {
		batchLimit = maxNativeImageBatchSize
	}
	for remaining > 0 {
		batchSize := min(remaining, batchLimit)
		batchTask := *task
		batchTask.Count = batchSize
		batchAssets, err := requestOpenAICompatibleYucoreImageEditAssets(&batchTask, config, capability)
		if err != nil {
			return fmt.Errorf("image edit batch failed after %d of %d assets: %w", len(assets), requestedCount, err)
		}
		if len(batchAssets) != batchSize {
			return fmt.Errorf("image edit batch returned %d of %d requested assets", len(batchAssets), batchSize)
		}
		assets = append(assets, batchAssets...)
		remaining -= batchSize

		progress := 24 + int(float64(requestedCount-remaining)*72/float64(requestedCount))
		if progress > 96 {
			progress = 96
		}
		task.Progress = progress
		task.UpdatedTime = common.GetTimestamp()
		_ = DB.Model(task).Select("progress", "updated_time").Updates(task).Error
	}

	reindexYucoreMediaAssets(task, assets)
	return settleYucoreMediaTaskWithAssets(task, assets)
}

func requestOpenAICompatibleYucoreImageEditAssets(task *YucoreMediaTask, config yucoreMediaAdapterConfig, capability YucoreMediaModelCapability) ([]YucoreMediaAsset, error) {
	refs := yucoreMediaReferenceAssets(task)
	if len(refs) == 0 {
		return nil, errors.New("image-to-image requires at least one reference image")
	}
	if len(refs) > capability.MaxReferenceImages {
		return nil, fmt.Errorf("image-to-image accepts at most %d reference images", capability.MaxReferenceImages)
	}
	endpoint, err := yucoreMediaOpenAIURL(config.BaseURL, capability.EditPath)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"model":  yucoreMediaCapabilityModel(task, capability),
		"prompt": task.Prompt,
	}
	if yucoreMediaCapabilityAllowsParameter(capability, "n") {
		fields["n"] = strconv.Itoa(task.Count)
	}
	if task.Size != "" && !strings.EqualFold(task.Size, "auto") && yucoreMediaCapabilityAllowsParameter(capability, "size") {
		fields["size"] = normalizeYucoreMediaImageSize(task.Size, task.AspectRatio)
	}
	if task.AspectRatio != "" && !strings.EqualFold(task.AspectRatio, "auto") && yucoreMediaCapabilityAllowsParameter(capability, "aspect_ratio") {
		fields["aspect_ratio"] = task.AspectRatio
	}
	if task.Quality != "" && !strings.EqualFold(task.Quality, "auto") && yucoreMediaCapabilityAllowsParameter(capability, "quality") {
		fields["quality"] = task.Quality
	}
	if task.Format != "" && yucoreMediaCapabilityAllowsParameter(capability, "output_format") {
		fields["output_format"] = strings.TrimPrefix(task.Format, "image/")
	}
	if capability.ResponseFormat != "" && yucoreMediaCapabilityAllowsParameter(capability, "response_format") {
		fields["response_format"] = capability.ResponseFormat
	}
	for key, value := range fields {
		if value != "" {
			if err := writer.WriteField(key, value); err != nil {
				return nil, err
			}
		}
	}
	for index, source := range refs {
		data, mimeType, err := readOpenAICompatibleReference(source, config.TimeoutSeconds)
		if err != nil {
			return nil, fmt.Errorf("reference image %d: %w", index+1, err)
		}
		ext := strings.TrimPrefix(mimeType, "image/")
		if ext == "jpeg" {
			ext = "jpg"
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="reference-%d.%s"`, index+1, ext))
		header.Set("Content-Type", mimeType)
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := &http.Client{Timeout: time.Duration(config.TimeoutSeconds) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("YuCore media upstream returned %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var payload openAICompatibleImageResponse
	if err := common.Unmarshal(responseBody, &payload); err != nil {
		return nil, err
	}
	if payload.Error != nil && payload.Error.Message != "" {
		return nil, errors.New(payload.Error.Message)
	}
	assets := make([]YucoreMediaAsset, 0, max(task.Count, 1))
	for index, item := range payload.Data {
		assets = appendOpenAICompatibleImageAsset(assets, task, index, item.URL, item.B64JSON, item.RevisedPrompt)
	}
	if len(assets) == 0 {
		for index, item := range payload.Images {
			assets = appendOpenAICompatibleImageAsset(assets, task, index, item.URL, item.B64JSON, item.RevisedPrompt)
		}
	}
	if len(assets) == 0 {
		return nil, errors.New("YuCore media upstream returned no image assets")
	}
	return assets, nil
}

func runOpenAICompatibleYucoreTask(task *YucoreMediaTask, config yucoreMediaAdapterConfig) error {
	capability := yucoreMediaCapabilityForTask(task, config)
	if referenceCount := len(yucoreMediaReferenceAssets(task)); referenceCount > capability.MaxReferenceImages {
		return fmt.Errorf("model accepts at most %d reference images", capability.MaxReferenceImages)
	}
	if capability.Transport == yucoreMediaTransportAsyncTask {
		return runOpenAICompatibleAsyncTask(task, config, capability)
	}
	if task.Kind != "image" {
		return errors.New("sync-image transport only supports image tasks")
	}
	if task.Mode == "image-to-image" {
		return runOpenAICompatibleYucoreImageEditTask(task, config, capability)
	}
	return runOpenAICompatibleYucoreImageTask(task, config, capability)
}
