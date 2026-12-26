package api

import (
	"errors"
	"net"
	"strings"
)

// cleanIPList checks a comma-separated list of IPv4/IPv6 addresses or CIDR networks and returns it
// normalised ("a, b" -> "a,b"). Empty input is allowed. Host names are refused: a trunk's extra
// inbound addresses must be fixed addresses, since they decide who may send calls in.
func cleanIPList(s string) (string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		if strings.Contains(part, "/") {
			ip, n, err := net.ParseCIDR(part)
			if err != nil {
				return "", errors.New(part + " is not an IP address or network.")
			}
			ones, bits := n.Mask.Size()
			if ones == 0 {
				return "", errors.New(part + " would trust the whole internet.")
			}
			_ = ip
			if n.Contains(net.IPv4(127, 0, 0, 1)) || n.Contains(net.IPv6loopback) {
				return "", errors.New(part + " includes this server's own address (127.0.0.1).")
			}
			part = n.String()
			if ones == bits {
				part = n.IP.String()
			}
		} else if ip := net.ParseIP(part); ip != nil {
			if ip.IsLoopback() || ip.IsUnspecified() {
				return "", errors.New(part + " is this server's own address, not a caller's.")
			}
			part = ip.String()
		} else {
			return "", errors.New(part + " is not an IP address or network.")
		}
		if !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}
	if len(out) > 20 {
		return "", errors.New("at most 20 addresses.")
	}
	return strings.Join(out, ","), nil
}
