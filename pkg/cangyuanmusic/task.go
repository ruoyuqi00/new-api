package cangyuanmusic

import (
	"fmt"
	"net/url"
	"strings"
)

type UpstreamTask struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Progress string `json:"progress"`
	Data     []struct {
		URL string `json:"url"`
	} `json:"data"`
}

func (task UpstreamTask) Assets() ([]string, error) {
	if len(task.Data) == 0 || len(task.Data) > 20 {
		return nil, fmt.Errorf("invalid audio result count")
	}
	assets := make([]string, 0, len(task.Data))
	for _, item := range task.Data {
		if !IsAssetURL(item.URL) {
			return nil, fmt.Errorf("invalid audio result location")
		}
		assets = append(assets, item.URL)
	}
	return assets, nil
}

func IsAssetURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "tmp.cangyuansuanli.cn", "assets.cangyuansuanli.cn":
		return true
	}
	return false
}
