// Package page is the web page of Stiggle: static files that are contained in
// the program (SPEC.md section 10). It knows nothing about the state. The page
// gets its data from the API, like all other readers.
package page

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed static
var static embed.FS

// contentTypes is here because Windows gets its types from the registry, where
// a different program can change them.
var contentTypes = map[string]string{
	".css":  "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".svg":  "image/svg+xml",
	".txt":  "text/plain; charset=utf-8",
}

// policy permits only our own files. The library has its own small icons in
// data: addresses and gets them with fetch, thus connect-src has data:.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type file struct {
	content     []byte
	contentType string
}

// Handler serves the page at / and its files. Each other path is not found.
func Handler() (http.Handler, error) {
	files, version, err := load(static)
	if err != nil {
		return nil, fmt.Errorf("the program contains a page that is not correct; build it again: %w", err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		found, ok := files[r.URL.Path]
		if !ok {
			http.Error(w, "Nothing is here. The page is at / and the API is at /api/.", http.StatusNotFound)
			return
		}
		header.Set("Content-Type", found.contentType)
		header.Set("Content-Security-Policy", policy)
		header.Set("Referrer-Policy", "no-referrer")
		// The browser keeps the files but asks each time. The tag is the same
		// for all files, and / also contains it, so that an open page can ask
		// if the program changed.
		header.Set("Cache-Control", "no-cache")
		header.Set("ETag", version)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.content))
	}), nil
}

// load gives the files by their path in the address, and one tag for the
// contents of all of them.
func load(source fs.FS) (files map[string]file, version string, err error) {
	files = map[string]file{}
	sum := sha256.New()
	err = fs.WalkDir(source, "static", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		contentType := contentTypes[path.Ext(name)]
		if contentType == "" {
			return fmt.Errorf("%s has no content type; add %q to contentTypes", name, path.Ext(name))
		}
		_, _ = fmt.Fprintf(sum, "%s %d\n", name, len(content)) // A hash does not fail.
		_, _ = sum.Write(content)
		address := strings.TrimPrefix(name, "static")
		if address == "/index.html" {
			address = "/"
		}
		files[address] = file{content, contentType}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	version = hex.EncodeToString(sum.Sum(nil)[:16])
	const place = `data-version="`
	start := files["/"]
	if bytes.Count(start.content, []byte(place+`"`)) != 1 {
		return nil, "", fmt.Errorf("index.html must have one empty %s\"", place)
	}
	start.content = bytes.Replace(start.content, []byte(place), []byte(place+version), 1)
	files["/"] = start
	return files, `"` + version + `"`, nil
}
