package where

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const defaultServer = "http://localhost:8470"

// maxShown limits how much of the address an error repeats.
const maxShown = 200

// Server gives the address of the server from STIGGLE_URL. A path is kept, for
// a server behind a proxy. The address can hold a password: print it only with
// its Redacted method.
func Server(lookupEnv func(string) (string, bool)) (*url.URL, error) {
	raw, _ := lookupEnv("STIGGLE_URL")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = defaultServer
	}
	if !strings.Contains(raw, "://") {
		if _, ok := parseServer("http://" + raw); ok && !hasScheme(raw) {
			return nil, fmt.Errorf("STIGGLE_URL has no scheme; set it to %q", shown("http://"+raw))
		}
	}
	u, ok := parseServer(raw)
	if !ok {
		// The error of url.Parse repeats the password, so it is not used.
		return nil, fmt.Errorf("STIGGLE_URL %q is not a server address; set it to an http or https URL "+
			"without ? or #, for example %q", shown(raw), defaultServer)
	}
	return u, nil
}

// hasScheme finds "http:host" and "http:/host", where to add "http://" is wrong.
func hasScheme(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:")
}

// parseServer refuses a query and a fragment: the client adds paths to the
// address, and they would have no effect.
func parseServer(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		strings.ContainsAny(raw, "?#") || checkPort(u.Port()) != nil {
		return nil, false
	}
	return u, true
}

func checkPort(port string) error {
	if port == "" {
		return nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err == nil && n == 0 {
		err = errors.New("port 0")
	}
	return err
}

// shown hides all that can be a secret: the user information, the query and the
// fragment. It does not trust the address to be correct.
func shown(raw string) string {
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		scheme := ""
		if i := strings.Index(raw[:at], "://"); i >= 0 {
			scheme = raw[:i+3]
		}
		raw = scheme + "xxxxx@" + raw[at+1:]
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i+1] + "..."
	}
	if len(raw) > maxShown {
		raw = raw[:maxShown] + "..."
	}
	return raw
}
