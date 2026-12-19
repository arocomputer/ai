package ai

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// trustedURL validates the destination before a key supplier can run. Plain
// HTTP is allowed only for loopback hosts or anonymous requests. A loopback
// host must be spelled the way net/http recognizes when it bypasses a proxy:
// lowercase localhost or a canonical loopback address.
func trustedURL(raw string, anonymous bool) (*url.URL, error) {
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" {
		return nil, errors.New("ai: invalid base URL")
	}
	address, _ := netip.ParseAddr(target.Hostname())
	local := target.Hostname() == "localhost" || address.IsLoopback()
	scheme := strings.ToLower(target.Scheme)
	if target.User != nil || strings.ContainsAny(raw, "?#") ||
		scheme != "https" && !(scheme == "http" && (local || anonymous)) {
		return nil, errors.New("ai: use a trusted HTTPS endpoint or a local HTTP server without URL credentials")
	}
	return target, nil
}
