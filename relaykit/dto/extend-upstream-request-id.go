package dto

import (
	"regexp"
	"strings"
	"unicode"
)

var upstreamRequestIDHeaderName = regexp.MustCompile(`^(?:[a-z0-9]+-)*(?:request-?id|trace-?id)$`)
var sensitiveRequestIDHeaderName = regexp.MustCompile(`auth|cookie|token|secret|credential|password|passwd|signature|session|bearer|jwt|csrf|xsrf|apikey|privatekey|accesskey|(?:^|-)(?:key|sign|sig)(?:-|$)`)

// IsUpstreamRequestIDHeader reports whether a header is allowed as a request ID fallback.
func IsUpstreamRequestIDHeader(name string) bool {
	if name == "" || len(name) > 128 || strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
		return false
	}
	name = strings.ToLower(name)
	// ByteDance uses a log ID. The Amazon X-Ray header carries structured trace context.
	return name == "x-tt-logid" ||
		(name != "x-amzn-trace-id" && upstreamRequestIDHeaderName.MatchString(name) && !sensitiveRequestIDHeaderName.MatchString(name))
}
