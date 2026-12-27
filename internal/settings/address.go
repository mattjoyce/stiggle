package settings

import (
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const hostLabel = `[a-zA-Z0-9_](?:[a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?`

var hostName = regexp.MustCompile(`^` + hostLabel + `(?:\.` + hostLabel + `)*\.?$`)

func validAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return false
	}
	if strings.HasPrefix(address, "[") {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is6() && !strings.ContainsAny(ip.Zone(), " \t\r\n\x00")
	}
	return host == "" || (len(strings.TrimSuffix(host, ".")) <= 253 && hostName.MatchString(host))
}
