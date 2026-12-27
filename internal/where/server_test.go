package where

import (
	"strings"
	"testing"
)

func TestServer(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"":                             defaultServer,
		"   ":                          defaultServer,
		"http://box:8470":              "http://box:8470",
		" https://box/stiggle/ \n":     "https://box/stiggle/",
		"HTTP://Box":                   "http://Box",
		"http://[::1]:8470":            "http://[::1]:8470",
		"http://user:pw@box.test:8470": "http://user:pw@box.test:8470",
	} {
		u, err := Server(env(map[string]string{"STIGGLE_URL": raw}))
		if err != nil || u.String() != want {
			t.Errorf("Server(%q) = %v, %v, want %q", raw, u, err, want)
		}
	}
	if u, err := Server(env(nil)); err != nil || u.String() != defaultServer {
		t.Errorf("no variable: %v, %v", u, err)
	}
}

func TestServerErrors(t *testing.T) {
	t.Parallel()
	// The second value is text that the error must contain.
	for raw, want := range map[string]string{
		"localhost:8470":             `"http://localhost:8470"`,
		"192.0.2.1:8470":             `"http://192.0.2.1:8470"`,
		"box":                        `"http://box"`,
		"user:hunter2@box:8470":      `"http://xxxxx@box:8470"`,
		"ftp://box":                  "http or https",
		"ftp://u:hunter2@box":        "ftp://xxxxx@box",
		"http:/box:8470":             "http or https",
		"HTTPS:box":                  "http or https",
		"not a url":                  "http or https",
		"http://":                    "http or https",
		"http://:8470":               "http or https",
		"http://box:0":               "http or https",
		"http://box:70000":           "http or https",
		"http://box:port":            "http or https",
		"http://box?token=hunter2":   "http://box?...",
		"http://box#hunter2":         "http://box#...",
		"http://box/?":               "http or https",
		"http://u:hunter2@[":         "http://xxxxx@[",
		"http://u:hun@ter2@bad host": "http://xxxxx@bad host",
		"http://u:hunter2/x?y#z@box": "http://xxxxx@box",
		"http://box/" + strings.Repeat("x", 500) + " ?": "...",
	} {
		u, err := Server(env(map[string]string{"STIGGLE_URL": raw}))
		if err == nil {
			t.Errorf("Server(%q) = %v, want an error", raw, u)
			continue
		}
		message := err.Error()
		if !strings.Contains(message, want) || !strings.Contains(message, "set it to") {
			t.Errorf("Server(%q) error = %q, want %q in it", raw, message, want)
		}
		if strings.Contains(message, "hun") || strings.Contains(message, "ter2") || len(message) > 500 {
			t.Errorf("Server(%q) error shows too much: %q", raw, message)
		}
	}
}
