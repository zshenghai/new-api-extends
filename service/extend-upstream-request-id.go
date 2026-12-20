package service

import (
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const upstreamRequestIDCapturedKey = "upstream_request_id_captured"

func ResetUpstreamRequestID(c *gin.Context) {
	c.Set(common.UpstreamRequestIdKey, "")
	c.Set(upstreamRequestIDCapturedKey, false)
}

func CaptureUpstreamRequestID(c *gin.Context, headers http.Header, fallback string) {
	id, missing := upstreamRequestID(headers.Values(common.RequestIdKey))
	if missing && dto.IsUpstreamRequestIDHeader(fallback) {
		id, _ = upstreamRequestID(headers.Values(fallback))
	}
	c.Set(common.UpstreamRequestIdKey, id)
	c.Set(upstreamRequestIDCapturedKey, true)
}

// The second result permits a fallback only for an absent or blank header.
func upstreamRequestID(values []string) (string, bool) {
	if len(values) != 1 {
		return "", len(values) == 0
	}
	value := strings.Trim(values[0], " \t")
	if !utf8.ValidString(value) || strings.ContainsRune(value, ',') || strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) {
		return "", false
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 128 {
		return "", false
	}
	return value, value == ""
}
