package service

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func RelayInputFileOwner(c *gin.Context) (model.RelayInputFileOwner, bool) {
	owner := model.RelayInputFileOwner{
		UserID:  common.GetContextKeyInt(c, constant.ContextKeyUserId),
		TokenID: common.GetContextKeyInt(c, constant.ContextKeyTokenId),
		Group:   common.GetContextKeyString(c, constant.ContextKeyUsingGroup),
	}
	if owner.UserID <= 0 || owner.TokenID <= 0 || owner.Group == "" {
		return owner, false
	}
	for _, group := range strings.Split(common.GetEnvOrDefaultString("RELAY_INPUT_FILE_GROUPS", ""), ",") {
		if strings.TrimSpace(group) == owner.Group {
			return owner, true
		}
	}
	return owner, false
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
			<-ticker.C
		}
	}()
}
