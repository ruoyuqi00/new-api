package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func GetPromptRoutingOptions(c *gin.Context) {
	// A dedicated projection guarantees credentials and provider account data
	// never enter the editor's options response.
	var channels []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		Models string `json:"models"`
		Groups string `json:"groups" gorm:"column:group"`
		Status int    `json:"status"`
	}
	if err := model.DB.Model(&model.Channel{}).Select("id", "name", "models", "group", "status").Order("id desc").Find(&channels).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"channels": channels}})
}

func TestPromptRouting(c *gin.Context) {
	var request struct {
		Rules string `json:"rules"`
		Text  string `json:"text"`
		Model string `json:"model"`
		Group string `json:"group"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2*1024*1024)
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || len(request.Text) > 1024*1024 {
		common.ApiErrorMsg(c, "Invalid prompt routing test request")
		return
	}
	rules, err := operation_setting.ParsePromptRoutingRules(request.Rules)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	body, err := common.Marshal(map[string]string{"input": request.Text})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	match := service.MatchPromptRoutingRules(rules, "/v1/responses", body, request.Model, []string{request.Group})
	if match == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"matched": false}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"matched": true, "rule_name": match.Rule.Name, "channel_ids": match.Rule.ChannelIDs}})
}
