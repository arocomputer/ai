package ai

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var loopbackV4 = regexp.MustCompile(`^127\.\d+\.\d+\.\d+$`)

// trustedURL validates the destination before a key supplier can run. Plain
// HTTP is allowed only for loopback hosts or anonymous requests.
func trustedURL(raw string, anonymous bool) (*url.URL, error) {
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" {
		return nil, errors.New("ai: invalid base URL")
	}
	host := strings.ToLower(target.Hostname())
	local := host == "localhost" || host == "::1" || loopbackV4.MatchString(host)
	scheme := strings.ToLower(target.Scheme)
	if target.User != nil || strings.ContainsAny(raw, "?#") ||
		scheme != "https" && !(scheme == "http" && (local || anonymous)) {
		return nil, errors.New("ai: use a trusted HTTPS endpoint or a local HTTP server without URL credentials")
	}
	return target, nil
}
