package controller

import (
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetHostAuditSnapshot(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	snapshot, err := service.ReadHostAuditSnapshot(strings.TrimSpace(os.Getenv("SECURITY_AUDIT_SNAPSHOT_PATH")))
	if err != nil {
		snapshot = service.HostAuditSnapshot{State: "unavailable", Events: []service.HostAuditEvent{}}
	}
	common.ApiSuccess(c, snapshot)
}
