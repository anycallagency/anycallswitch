package api

import (
	"net/http"
	"strings"

	"anycall-switch/internal/anycall"
)

func init() { settingKeys["sip_public_host"] = "str" }

// publicIP is read from pjsip.conf; a var so tests can set it.
var publicIP = anycall.PublicIP

// sipPublicHost is the address customers' phones and apps register to: the admin's
// "SIP address" setting, else the server's public IP from the install. The web address
// is only a last resort: it is often behind a web proxy (Cloudflare) that carries no SIP.
func sipPublicHost(r *http.Request, set map[string]string) string {
	if h := cleanHostOnly(set["sip_public_host"]); h != "" {
		return h
	}
	if ip := publicIP(); ip != "" {
		return ip
	}
	if h := cleanHostOnly(set["portal_url"]); h != "" {
		return h
	}
	return cleanHostOnly(r.Host)
}

// cleanHostOnly turns "https://sip.example.com:8443/x" into "sip.example.com".
func cleanHostOnly(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s, _, _ = strings.Cut(s, "/")
	if strings.HasPrefix(s, "[") { // [v6]:port
		if i := strings.Index(s, "]"); i > 0 {
			return s[1:i]
		}
	}
	if strings.Count(s, ":") == 1 {
		s, _, _ = strings.Cut(s, ":")
	}
	return s
}
