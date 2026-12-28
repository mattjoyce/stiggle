package page_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/mattjoyce/stiggle/internal/page"
)

func get(t *testing.T, method, target string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := page.Handler()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	for key, values := range header {
		request.Header[key] = values
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestFiles(t *testing.T) {
	t.Parallel()
	for target, contentType := range map[string]string{
		"/":                    "text/html; charset=utf-8",
		"/page.js":             "text/javascript; charset=utf-8",
		"/colours.css":         "text/css; charset=utf-8",
		"/lib/icons/check.svg": "image/svg+xml",
		"/lib/webawesome/components/dialog/dialog.js": "text/javascript; charset=utf-8",
		"/third-party-notices.txt":                    "text/plain; charset=utf-8",
	} {
		reply := get(t, http.MethodGet, target, nil)
		if reply.Code != http.StatusOK || reply.Body.Len() == 0 {
			t.Errorf("GET %s = %d with %d bytes, want 200 with contents", target, reply.Code, reply.Body.Len())
		}
		if got := reply.Header().Get("Content-Type"); got != contentType {
			t.Errorf("GET %s has type %q, want %q", target, got, contentType)
		}
		head := get(t, http.MethodHead, target, nil)
		if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != reply.Header().Get("Content-Length") {
			t.Errorf("HEAD %s = %d, %d bytes, headers %v", target, head.Code, head.Body.Len(), head.Header())
		}
	}
	for _, target := range []string{"/index.html", "/lib", "/lib/", "/lib/icons/", "/static/page.js", "/x", "/page.js/", "/lib/../page.js", "/%2e%2e/page.go"} {
		if code := get(t, http.MethodGet, target, nil).Code; code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", target, code)
		}
	}
}

// A browser must ask each time, so that a new program never shows old files.
func TestCacheAsksEachTime(t *testing.T) {
	t.Parallel()
	first := get(t, http.MethodGet, "/page.js", nil)
	if got := first.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}
	tag := first.Header().Get("ETag")
	for given, want := range map[string]int{tag: http.StatusNotModified, `"old"`: http.StatusOK} {
		if code := get(t, http.MethodGet, "/page.js", http.Header{"If-None-Match": {given}}).Code; code != want {
			t.Errorf("GET with tag %s = %d, want %d", given, code, want)
		}
	}
	if got := get(t, http.MethodHead, "/", nil).Header().Get("ETag"); got != tag {
		t.Errorf("the tag of / is %s and of /page.js %s; they must be the same", got, tag)
	}
	if page := get(t, http.MethodGet, "/", nil).Body.String(); !strings.Contains(page, "data-version="+tag) {
		t.Errorf("the page does not contain its version %s", tag)
	}
}

// The policy blocks scripts and styles in the HTML, so there must be none.
func TestPolicy(t *testing.T) {
	t.Parallel()
	reply := get(t, http.MethodGet, "/", nil)
	policy := reply.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "unsafe") {
		t.Errorf("policy = %q", policy)
	}
	if found := regexp.MustCompile(`(?i)<style|\sstyle=|\son\w+=|<script[^>]*>[^<]|https?:`).FindString(reply.Body.String()); found != "" {
		t.Errorf("index.html contains %q", found)
	}
}

// The library files are the ones that vendor.js copied.
func TestVendoredFiles(t *testing.T) {
	t.Parallel()
	list, err := os.ReadFile("vendored.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for line := range strings.Lines(string(list)) {
		sum, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		want[name] = sum
	}
	library := os.DirFS("static/lib")
	err = fs.WalkDir(library, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(library, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		if want[name] != hex.EncodeToString(sum[:]) {
			t.Errorf("%s is not the file in vendored.txt; run vendor.js again", name)
		}
		delete(want, name)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range want {
		t.Errorf("%s is missing; run vendor.js again", name)
	}
}
