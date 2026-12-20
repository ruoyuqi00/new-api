package common

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

var videoDimension = regexp.MustCompile(`^(auto|[1-9][0-9]{1,3}p|[1-9][0-9]{0,3}k|[1-9][0-9]{0,4}x[1-9][0-9]{0,4}|[1-9][0-9]?:[1-9][0-9]?)$`)

func VideoTaskParametersFromContext(c *gin.Context) *dto.VideoTaskParameters {
	mediaType := c.ContentType()
	if mediaType == "multipart/form-data" || mediaType == "application/x-www-form-urlencoded" {
		// Reuse the validated request instead of opening or consuming uploads.
		request, err := GetTaskRequest(c)
		if err != nil {
			return nil
		}
		parameters := &dto.VideoTaskParameters{}
		setVideoTaskParameter(parameters, "duration", strconv.Itoa(request.Duration))
		setVideoTaskParameter(parameters, "seconds", request.Seconds)
		setVideoTaskParameter(parameters, "size", request.Size)
		for _, key := range []string{"resolution", "aspect_ratio", "quality", "seed", "generate_audio"} {
			setVideoTaskParameter(parameters, key, c.Request.PostForm.Get(key))
		}
		parameters.ReferenceImageCount = max(len(request.Images), len(request.ImageURLs))
		if parameters.ReferenceImageCount == 0 && (request.Image != "" || request.InputReference != "") {
			parameters.ReferenceImageCount = 1
		}
		if form := c.Request.MultipartForm; form != nil {
			for _, key := range []string{"image", "images", "input_reference", "reference_images"} {
				parameters.ReferenceImageCount = max(parameters.ReferenceImageCount, len(form.File[key]))
			}
			for _, key := range []string{"video", "videos", "reference_videos"} {
				parameters.ReferenceVideoCount = max(parameters.ReferenceVideoCount, len(form.File[key]))
			}
		}
		if *parameters == (dto.VideoTaskParameters{}) {
			return nil
		}
		return parameters
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil
	}
	if storage.IsDisk() {
		// Avoid copying a large body holding inline media back into memory.
		return nil
	}
	body, err := storage.Bytes()
	if err != nil {
		return nil
	}
	return VideoTaskParametersFromJSON(body)
}

// VideoTaskParametersFromJSON keeps only displayable settings and reference
// counts. Prompts, file contents, and URLs do not enter the task history.
func VideoTaskParametersFromJSON(body []byte) *dto.VideoTaskParameters {
	if !gjson.ParseBytes(body).IsObject() {
		return nil
	}
	parameters := &dto.VideoTaskParameters{}
	for _, prefix := range []string{"", "metadata.", "metadata.parameters.", "parameters."} {
		for _, key := range []string{"duration", "seconds", "durationSeconds", "duration_seconds", "resolution", "size", "aspect_ratio", "aspectRatio", "quality", "seed", "generate_audio", "generateAudio"} {
			value := gjson.GetBytes(body, prefix+key)
			if !value.IsArray() && !value.IsObject() {
				setVideoTaskParameter(parameters, key, value.String())
			}
		}
		for _, key := range []string{"reference_images", "reference_image_urls", "images", "image_urls", "image_url", "image", "input_reference"} {
			parameters.ReferenceImageCount = max(parameters.ReferenceImageCount, videoReferenceCount(gjson.GetBytes(body, prefix+key)))
		}
		for _, key := range []string{"reference_videos", "reference_video_urls", "videos", "video_url", "reference_video"} {
			parameters.ReferenceVideoCount = max(parameters.ReferenceVideoCount, videoReferenceCount(gjson.GetBytes(body, prefix+key)))
		}
		images, videos := 0, 0
		for _, item := range gjson.GetBytes(body, prefix+"content").Array() {
			switch item.Get("type").String() {
			case "image_url", "input_image":
				images++
			case "video_url", "input_video":
				videos++
			}
		}
		parameters.ReferenceImageCount = max(parameters.ReferenceImageCount, images)
		parameters.ReferenceVideoCount = max(parameters.ReferenceVideoCount, videos)
	}
	if *parameters == (dto.VideoTaskParameters{}) {
		return nil
	}
	return parameters
}

func videoReferenceCount(value gjson.Result) int {
	if value.IsArray() {
		return len(value.Array())
	}
	if value.IsObject() || (value.Type == gjson.String && value.Str != "") {
		return 1
	}
	return 0
}

func setVideoTaskParameter(p *dto.VideoTaskParameters, key, value string) {
	if len(value) == 0 || len(value) > 24 {
		return
	}
	value = strings.ToLower(strings.TrimSpace(value))
	switch key {
	case "duration", "seconds", "durationSeconds", "duration_seconds":
		if seconds, err := strconv.ParseFloat(value, 64); p.Duration == nil && err == nil && !math.IsInf(seconds, 0) && (seconds == -1 || seconds > 0) {
			p.Duration = &seconds
		}
	case "resolution":
		if p.Resolution == "" && videoDimension.MatchString(value) {
			p.Resolution = value
		}
	case "size":
		if strings.Contains(value, ":") && p.AspectRatio == "" && videoDimension.MatchString(value) {
			p.AspectRatio = value
		} else if p.Size == "" && !strings.Contains(value, ":") && videoDimension.MatchString(value) {
			p.Size = value
		}
	case "aspect_ratio", "aspectRatio":
		if p.AspectRatio == "" && videoDimension.MatchString(value) {
			p.AspectRatio = value
		}
	case "quality":
		switch value {
		case "low", "medium", "high", "standard", "premium", "pro", "auto":
			if p.Quality == "" {
				p.Quality = value
			}
		}
	case "seed":
		if seed, err := strconv.ParseInt(value, 10, 64); p.Seed == nil && err == nil {
			p.Seed = &seed
		}
	case "generate_audio", "generateAudio":
		if p.GenerateAudio == nil && (value == "true" || value == "false") {
			audio := value == "true"
			p.GenerateAudio = &audio
		}
	}
}

// VideoTaskOutputFromJSON reports result metadata only. The result location
// stays in the task's private data.
func VideoTaskOutputFromJSON(body []byte) *dto.VideoTaskParameters {
	output := &dto.VideoTaskParameters{}
	for _, prefix := range []string{"data.0.", "output.", "response.videos.0.", "data.", "response.", "", "metadata."} {
		for _, key := range []string{"duration", "seconds", "duration_seconds", "durationSeconds", "resolution", "size", "aspect_ratio"} {
			setVideoTaskParameter(output, key, gjson.GetBytes(body, prefix+key).String())
		}
	}
	if output.Duration != nil && *output.Duration <= 0 {
		output.Duration = nil
	}
	if output.Resolution == "auto" {
		output.Resolution = ""
	}
	if output.Size == "auto" {
		output.Size = ""
	}
	if *output == (dto.VideoTaskParameters{}) {
		return nil
	}
	return output
}
