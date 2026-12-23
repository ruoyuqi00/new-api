package controller

import (
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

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
	snapshot.LoginHistoryEnabled = strings.TrimSpace(os.Getenv("SECURITY_AUDIT_CLEANUP_PATH")) != ""
	hiddenSources := hostAuditHiddenPortSources()
	for i := range snapshot.Events {
		redactHostAuditPorts(&snapshot.Events[i], hiddenSources)
	}
	common.ApiSuccess(c, snapshot)
}

func ListHostAuditHistory(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	snapshotPath := strings.TrimSpace(os.Getenv("SECURITY_AUDIT_SNAPSHOT_PATH"))
	cleanupPath := strings.TrimSpace(os.Getenv("SECURITY_AUDIT_CLEANUP_PATH"))
	if snapshotPath == "" || cleanupPath == "" {
		c.Status(http.StatusNotFound)
		return
	}
	day, kind, ip := c.Query("day"), c.Query("kind"), strings.TrimSpace(c.Query("ip"))
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1_000_000 ||
		(day != "" && !service.ValidHostAuditDay(day)) ||
		(kind != "" && kind != "ssh_success" && kind != "ssh_failure") {
		c.JSON(http.StatusBadRequest, gin.H{"success": false})
		return
	}
	if ip != "" {
		parsed, err := netip.ParseAddr(ip)
		if err != nil || parsed.Zone() != "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false})
			return
		}
		ip = parsed.Unmap().String()
	}
	history, err := service.ReadHostAuditHistory(filepath.Join(filepath.Dir(snapshotPath), "history"), cleanupPath, day, kind, ip, page)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false})
		return
	}
	hiddenSources := hostAuditHiddenPortSources()
	for i := range history.Events {
		redactHostAuditPorts(&history.Events[i].HostAuditEvent, hiddenSources)
	}
	common.ApiSuccess(c, history)
}

func hostAuditHiddenPortSources() map[string]struct{} {
	sources := make(map[string]struct{})
	for _, source := range strings.FieldsFunc(os.Getenv("SECURITY_AUDIT_HIDE_PORTS_FOR"), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	}) {
		if addr, err := netip.ParseAddr(source); err == nil && addr.Zone() == "" {
			sources[addr.Unmap().String()] = struct{}{}
		}
	}
	return sources
}

func redactHostAuditPorts(event *service.HostAuditEvent, sources map[string]struct{}) {
	if _, hidden := sources[event.IP]; hidden {
		event.RemotePort = 0
		event.LocalPort = 0
	}
}

func CleanHostAuditHistory(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	cleanupPath := strings.TrimSpace(os.Getenv("SECURITY_AUDIT_CLEANUP_PATH"))
	if cleanupPath == "" || strings.TrimSpace(os.Getenv("SECURITY_AUDIT_SNAPSHOT_PATH")) == "" {
		c.Status(http.StatusNotFound)
		return
	}
	request := struct {
		Before string `json:"before"`
	}{}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || !service.ValidHostAuditDay(request.Before) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false})
		return
	}
	if err := service.RequestHostAuditCleanup(cleanupPath, request.Before); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false})
		return
	}
	common.ApiSuccess(c, nil)
}
