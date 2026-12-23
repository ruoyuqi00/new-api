package service

import (
	"bufio"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const hostHistoryPageSize = 50

var hostHistoryZone = time.FixedZone("UTC+8", 8*60*60)

type HostAuditLogin struct {
	HostAuditEvent
	ID             string `json:"id"`
	Authentication string `json:"authentication,omitempty"`
}

type HostAuditHistory struct {
	Days   []string         `json:"days"`
	Day    string           `json:"day"`
	Events []HostAuditLogin `json:"events"`
	Total  int              `json:"total"`
}

func ValidHostAuditDay(day string) bool {
	_, err := time.Parse(time.DateOnly, day)
	return err == nil && len(day) == len(time.DateOnly)
}

func hostAuditCleanupBoundary(path string) (string, error) {
	files, err := os.ReadDir(path)
	if err != nil {
		return "", err
	}
	latest := ""
	for _, file := range files {
		day, ok := strings.CutSuffix(file.Name(), ".request")
		if ok && file.Type().IsRegular() && ValidHostAuditDay(day) && day > latest {
			latest = day
		}
	}
	return latest, nil
}

func ReadHostAuditHistory(path, cleanup, day, kind, ip string, page int) (HostAuditHistory, error) {
	result := HostAuditHistory{Days: []string{}, Events: []HostAuditLogin{}}
	if (day != "" && !ValidHostAuditDay(day)) || page < 1 || page > 1_000_000 {
		return result, errors.New("invalid host audit history page")
	}
	boundary, err := hostAuditCleanupBoundary(cleanup)
	if err != nil {
		return result, err
	}
	files, err := os.ReadDir(path)
	if err != nil {
		return result, err
	}
	for i := len(files) - 1; i >= 0; i-- {
		file := files[i]
		name, ok := strings.CutSuffix(file.Name(), ".jsonl")
		if ok && file.Type().IsRegular() && ValidHostAuditDay(name) && name >= boundary {
			result.Days = append(result.Days, name)
		}
	}
	if day == "" && len(result.Days) != 0 {
		day = result.Days[0]
	}
	result.Day = day
	if day == "" || day < boundary {
		return result, nil
	}
	archive, err := os.Open(filepath.Join(path, day+".jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer archive.Close()

	offset := (page - 1) * hostHistoryPageSize
	lines := bufio.NewScanner(archive)
	lines.Buffer(make([]byte, 4096), 64*1024)
	for lines.Scan() {
		var event HostAuditLogin
		if common.Unmarshal(lines.Bytes(), &event) != nil || len(event.ID) != 64 {
			continue
		}
		source, err := netip.ParseAddr(event.IP)
		if err != nil || source.Zone() != "" || time.Unix(event.Timestamp, 0).In(hostHistoryZone).Format(time.DateOnly) != day ||
			(event.Kind != "ssh_success" && event.Kind != "ssh_failure") {
			continue
		}
		event.IP = source.Unmap().String()
		if (kind != "" && event.Kind != kind) || (ip != "" && event.IP != ip) {
			continue
		}
		if result.Total >= offset && len(result.Events) < hostHistoryPageSize {
			event.Username = hostAuditLabel(event.Username)
			event.Authentication = hostAuditLabel(event.Authentication)
			event.Jail = ""
			if event.RemotePort < 1 || event.RemotePort > 65535 {
				event.RemotePort = 0
			}
			if event.LocalPort < 1 || event.LocalPort > 65535 {
				event.LocalPort = 0
			}
			result.Events = append(result.Events, event)
		}
		result.Total++
	}
	if err := lines.Err(); err != nil && !errors.Is(err, io.EOF) {
		return HostAuditHistory{}, err
	}
	return result, nil
}

// RequestHostAuditCleanup advances the oldest visible calendar day. The host
// collector removes older archive files; the original system journal is separate.
func RequestHostAuditCleanup(path, before string) error {
	if !ValidHostAuditDay(before) || before > time.Now().In(hostHistoryZone).Format(time.DateOnly) {
		return errors.New("invalid host audit cleanup date")
	}
	file, err := os.OpenFile(filepath.Join(path, before+".request"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}
