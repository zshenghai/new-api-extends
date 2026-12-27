package system_setting

import (
	"encoding/base64"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

type ArkVideoSettings struct {
	Resolve    bool   `json:"resolve"`
	URL        string `json:"url"`
	Secret     string `json:"secret"`
	TaskHeader bool   `json:"task_header"`
}

var arkVideo ArkVideoSettings

func init() { config.GlobalConfig.Register("ark_video", &arkVideo) }

func ArkVideoSnapshot() ArkVideoSettings {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return arkVideo
}

func ValidArkOption(key, value string) bool {
	switch key {
	case "ark_video.url":
		if value == "" {
			return true
		}
		u, err := url.Parse(value)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(value, "?#") && u.EscapedPath() == "/internal/assets/resolve"
	case "ark_video.secret":
		decoded, err := base64.StdEncoding.Strict().DecodeString(value)
		return len(value) == 44 && err == nil && len(decoded) == 32
	case "ark_video.resolve", "ark_video.task_header":
		return value == "true" || value == "false"
	}
	return false
}
