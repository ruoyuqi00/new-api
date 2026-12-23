package service

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/QuantumNous/new-api/common"
)

const (
	hostAuditMaxBytes  = 256 * 1024
	hostAuditMaxEvents = 400
)

type HostAuditEvent struct {
	Timestamp  int64  `json:"timestamp"`
	Kind       string `json:"kind"`
	IP         string `json:"ip"`
	Username   string `json:"username,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
	LocalPort  int    `json:"local_port,omitempty"`
	Jail       string `json:"jail,omitempty"`
}

type HostAuditSnapshot struct {
	LoginHistoryEnabled bool             `json:"login_history_enabled,omitempty"`
	State               string           `json:"state"`
	CollectedAt         int64            `json:"collected_at,omitempty"`
	SSH                 string           `json:"ssh,omitempty"`
	Fail2ban            string           `json:"fail2ban,omitempty"`
	Events              []HostAuditEvent `json:"events"`
}

func ReadHostAuditSnapshot(path string) (HostAuditSnapshot, error) {
	if path == "" {
		return HostAuditSnapshot{State: "unconfigured", Events: []HostAuditEvent{}}, nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return HostAuditSnapshot{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > hostAuditMaxBytes {
		return HostAuditSnapshot{}, errors.New("invalid host-audit snapshot file")
	}
	file, err := os.Open(path)
	if err != nil {
		return HostAuditSnapshot{}, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, hostAuditMaxBytes+1))
	if err != nil {
		return HostAuditSnapshot{}, err
	}
	if len(data) > hostAuditMaxBytes {
		return HostAuditSnapshot{}, errors.New("host-audit snapshot is too large")
	}

	var snapshot HostAuditSnapshot
	if err := common.Unmarshal(data, &snapshot); err != nil {
		return HostAuditSnapshot{}, err
	}
	if snapshot.CollectedAt <= 0 || snapshot.CollectedAt > time.Now().Add(5*time.Minute).Unix() ||
		!hostAuditSourceStatus(snapshot.SSH) || !hostAuditSourceStatus(snapshot.Fail2ban) || len(snapshot.Events) > hostAuditMaxEvents {
		return HostAuditSnapshot{}, errors.New("invalid host-audit snapshot metadata")
	}

	snapshot.State = "ready"
	events := make([]HostAuditEvent, 0, len(snapshot.Events))
	for _, event := range snapshot.Events {
		ip, err := netip.ParseAddr(event.IP)
		if err != nil || ip.Zone() != "" || event.Timestamp <= 0 || event.Timestamp > snapshot.CollectedAt {
			continue
		}
		event.IP = ip.Unmap().String()
		switch event.Kind {
		case "ssh_success", "ssh_failure":
			event.Jail = ""
			event.Username = hostAuditLabel(event.Username)
			if event.RemotePort < 1 || event.RemotePort > 65535 {
				event.RemotePort = 0
			}
			if event.LocalPort < 1 || event.LocalPort > 65535 {
				event.LocalPort = 0
			}
		case "ban", "unban":
			event.Username, event.RemotePort, event.LocalPort = "", 0, 0
			event.Jail = hostAuditLabel(event.Jail)
		default:
			continue
		}
		events = append(events, event)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Timestamp > events[j].Timestamp })
	snapshot.Events = events
	return snapshot, nil
}

func hostAuditSourceStatus(status string) bool {
	return status == "ok" || status == "unavailable"
}

func hostAuditLabel(value string) string {
	if len(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	return value
}
