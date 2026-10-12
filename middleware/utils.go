package middleware

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func abortWithOpenAiMessage(c *gin.Context, statusCode int, message string, code ...types.ErrorCode) {
	codeStr := ""
	if len(code) > 0 {
		codeStr = string(code[0])
	}
	abortWithOpenAiError(c, types.NewErrorWithStatusCode(errors.New(message), types.ErrorCode(codeStr), statusCode))
}

func abortWithOpenAiError(c *gin.Context, apiError *types.NewAPIError) {
	public := apiError.ToPublicOpenAIError(c.GetString(common.RequestIdKey))
	userId := c.GetInt("id")
	c.JSON(apiError.StatusCode, gin.H{
		"error": gin.H{
			"message": public.Message,
			"type":    public.Type,
			"code":    public.Code,
		},
	})
	c.Abort()
	logger.LogError(c.Request.Context(), fmt.Sprintf("user %d | %s", userId, apiError.Error()))
}

func abortWithMidjourneyMessage(c *gin.Context, statusCode int, code int, description string) {
	c.JSON(statusCode, gin.H{
		"description": description,
		"type":        "new_api_error",
		"code":        code,
	})
	c.Abort()
	logger.LogError(c.Request.Context(), description)
}
