package jsplugin

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type ArkAssetError struct {
	status     int
	messageKey string
}

func (e *ArkAssetError) Error() string { return strings.TrimPrefix(e.messageKey, "relay.") }

var (
	unavailable  = &ArkAssetError{503, i18n.MsgRelayAssetServiceUnavailable}
	notReady     = &ArkAssetError{503, i18n.MsgRelayAssetMappingNotReady}
	invalidAsset = &ArkAssetError{400, i18n.MsgRelayInvalidAssetReference}
	assetErrors  = map[string]*ArkAssetError{
		"asset_not_found":             {404, i18n.MsgRelayAssetNotFound},
		"asset_mapping_not_ready":     notReady,
		"asset_type_mismatch":         {400, i18n.MsgRelayAssetTypeMismatch},
		"asset_project_not_supported": {422, i18n.MsgRelayAssetProjectNotSupported},
	}
	assetID        = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,255}$`)
	assetWord      = regexp.MustCompile(`[A-Za-z0-9_.:-]+`)
	resolverClient = &http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			IdleConnTimeout: 90 * time.Second,
			DialContext:     (&net.Dialer{Control: checkResolverAddress}).DialContext,
		},
	}
)

// Validate the actual internal destination after DNS resolution.
func checkResolverAddress(_, addr string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if err != nil || !(ip.IsPrivate() || ip.IsLoopback()) {
		return errors.New("internal address required")
	}
	return nil
}

func validAssetID(id string) bool { return id != "." && id != ".." && assetID.MatchString(id) }

type assetRef struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

func (a *TaskAdaptor) resolveArkAssets(c *gin.Context, info *relaycommon.RelayInfo, driver map[string]any) *ArkAssetError {
	req, ok := driver["requestBody"].(map[string]any)
	if raw, ordered := driver["requestBody"].(pluginruntime.RawJSON); ordered {
		if common.Unmarshal(raw, &req) != nil {
			return invalidAsset
		}
	} else if !ok {
		return invalidAsset
	}
	vendor, ok := req["vendorBody"].(map[string]any)
	if !ok {
		return invalidAsset
	}
	content, ok := vendor["content"].([]any)
	if !ok {
		return invalidAsset
	}
	var refs []assetRef
	var positions []int
	seen := map[assetRef]bool{}
	mediaTypes := map[string]string{"image_url": "Image", "video_url": "Video", "audio_url": "Audio"}
	for i, raw := range content {
		item, _ := raw.(map[string]any)
		for field, kind := range mediaTypes {
			media, _ := item[field].(map[string]any)
			url, _ := media["url"].(string)
			id, found := strings.CutPrefix(url, "asset://")
			if !found {
				continue
			}
			if item["type"] != field || !validAssetID(id) {
				return invalidAsset
			}
			ref := assetRef{id, kind}
			if !seen[ref] {
				refs = append(refs, ref)
				seen[ref] = true
			}
			positions = append(positions, i)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	cfg := system_setting.ArkVideoSnapshot()
	if !cfg.Resolve || cfg.URL == "" || cfg.Secret == "" || info.TokenId <= 0 || info.ChannelId <= 0 || info.ChannelType == constant.ChannelTypeNewAPI {
		return unavailable
	}
	payload, err := common.Marshal(gin.H{"token_id": info.TokenId, "channel_id": info.ChannelId, "assets": refs})
	if err != nil || len(payload) > 1<<20 {
		return invalidAsset
	}
	request, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, cfg.URL, bytes.NewReader(payload))
	if err != nil {
		return unavailable
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+cfg.Secret)
	resp, err := resolverClient.Do(request)
	if err != nil {
		return unavailable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 || !gjson.ValidBytes(data) {
		return unavailable
	}
	if resp.StatusCode != http.StatusOK {
		if failure := assetErrors[gjson.GetBytes(data, "error.code").Str]; failure != nil && failure.status == resp.StatusCode {
			return failure
		}
		return unavailable
	}
	mappings := map[string]string{}
	reverse := map[string]string{}
	result := gjson.ParseBytes(data)
	valid := result.IsObject()
	found := false
	result.ForEach(func(key, value gjson.Result) bool {
		if key.Str != "mappings" {
			return true
		}
		if found || !value.IsObject() {
			valid = false
			return false
		}
		found = true
		value.ForEach(func(id, up gjson.Result) bool {
			_, duplicate := mappings[id.Str]
			if duplicate || up.Type != gjson.String || up.Str != "" && (!validAssetID(up.Str) || reverse[up.Str] != "") {
				valid = false
				return false
			}
			mappings[id.Str] = up.Str
			reverse[up.Str] = id.Str
			return true
		})
		return valid
	})
	if !found || !valid {
		return unavailable
	}
	for _, ref := range refs {
		if mappings[ref.ID] == "" {
			return notReady
		}
	}
	if len(mappings) != len(refs) {
		return unavailable
	}
	// The decoder and usage hooks retain their original objects across attempts.
	body := maps.Clone(req)
	sent := maps.Clone(vendor)
	items := slices.Clone(content)
	for _, i := range positions {
		item := maps.Clone(content[i].(map[string]any))
		field := item["type"].(string)
		media := maps.Clone(item[field].(map[string]any))
		media["url"] = "asset://" + mappings[strings.TrimPrefix(media["url"].(string), "asset://")]
		item[field] = media
		items[i] = item
	}
	sent["content"] = items
	body["vendorBody"] = sent
	driver["requestBody"] = body
	a.arkReverse = reverse
	return nil
}

func (a *TaskAdaptor) RestoreArkMessage(message string) string {
	if len(a.arkReverse) == 0 {
		return message
	}
	restore := func(text string) string {
		return assetWord.ReplaceAllStringFunc(text, func(word string) string {
			if id := a.arkReverse[word]; id != "" {
				return id
			}
			return word
		})
	}
	if !gjson.Valid(message) {
		return restore(message)
	}
	for _, path := range []string{"error.message", "message", "error", "detail"} {
		value := gjson.Get(message, path)
		if value.Type == gjson.String {
			if restored := restore(value.Str); restored != value.Str {
				message, _ = sjson.Set(message, path, restored)
			}
		}
	}
	return message
}
