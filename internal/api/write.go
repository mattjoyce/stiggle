// Package api exposes the Stiggle hub over HTTP.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/mattjoyce/stiggle/internal/hub"
)

const (
	registerPath = "/api/tabs/{tab}/reg/{name}"
	logPath      = "/api/tabs/{tab}/log"
	endPath      = "/api/tabs/{tab}/end"
	tabPath      = "/api/tabs/{tab}"

	registerExample = "PUT /api/tabs/example/reg/item\n"
	logExample      = "POST /api/tabs/example/log\n{\"text\":\"Parsed batch 4\",\"source\":\"worker\"}"
	endExample      = "POST /api/tabs/example/end\n{\"source\":\"worker\"}"
)

var writeExamples = map[string]string{
	"PUT " + registerPath:    registerExample + `{"type":"progress","value":40,"source":"worker"}`,
	"POST " + logPath:        logExample,
	"POST " + endPath:        endExample,
	"DELETE " + registerPath: "DELETE /api/tabs/example/reg/item",
	"DELETE " + logPath:      "DELETE /api/tabs/example/log",
	"DELETE " + tabPath:      "DELETE /api/tabs/example",
}

// New returns the HTTP handler for the given hub.
func New(h *hub.Hub) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT "+registerPath, writeEndpoint(func(r *http.Request, b *writeBody) ([]string, error) {
		update, err := b.register()
		if err != nil {
			return nil, err
		}
		return h.Put(r.PathValue("tab"), r.PathValue("name"), update)
	}))
	mux.HandleFunc("POST "+logPath, writeEndpoint(func(r *http.Request, b *writeBody) ([]string, error) {
		input, err := b.log()
		if err != nil {
			return nil, err
		}
		return h.Log(r.PathValue("tab"), input)
	}))
	mux.HandleFunc("POST "+endPath, writeEndpoint(func(r *http.Request, b *writeBody) ([]string, error) {
		source, err := b.source()
		if err != nil {
			return nil, err
		}
		return h.End(r.PathValue("tab"), source)
	}))
	mux.HandleFunc("DELETE "+registerPath, writeEndpoint(func(r *http.Request, _ *writeBody) ([]string, error) {
		return h.RemoveRegister(r.PathValue("tab"), r.PathValue("name"))
	}))
	mux.HandleFunc("DELETE "+logPath, writeEndpoint(func(r *http.Request, _ *writeBody) ([]string, error) {
		return h.ClearLog(r.PathValue("tab"))
	}))
	mux.HandleFunc("DELETE "+tabPath, writeEndpoint(func(r *http.Request, _ *writeBody) ([]string, error) {
		return h.RemoveTab(r.PathValue("tab"))
	}))
	// Register the read routes here with registerReads(mux, h).
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveAPI(mux, w, r)
	})
}

func serveAPI(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) {
	escaped := r.URL.EscapedPath()
	cleaned := path.Clean(escaped)
	// ServeMux redirects unclean paths. Reject them before the redirect
	// without treating escaped slashes or dots as path separators.
	if escaped != cleaned && (cleaned == "/" || escaped != cleaned+"/") {
		unknownWritePath(w)
		return
	}
	candidate := slashProbe(r, escaped)
	handler, pattern := mux.Handler(candidate)
	if pattern != "" {
		if candidate == r {
			mux.ServeHTTP(w, r) // Populate PathValue for the matched route.
		} else {
			serveSlashPath(handler, pattern, w, r, escaped)
		}
		return
	}
	// Only the mux's built-in 404/405 handlers have an empty pattern.
	miss := make(routeMiss)
	handler.ServeHTTP(miss, r)
	if allow := miss.Header().Get("Allow"); allow != "" {
		w.Header().Set("Allow", allow)
		rejectWrite(w, http.StatusMethodNotAllowed, "Use an HTTP method listed in Allow for this path.", allowedExample(mux, candidate, allow))
		return
	}
	unknownWritePath(w)
}

// ServeMux mistakes a segment that decodes to "/" for a trailing slash.
// Mask those segments only for route lookup, then bind the original names.
func slashProbe(r *http.Request, escaped string) *http.Request {
	if !strings.Contains(escaped, "%2F") && !strings.Contains(escaped, "%2f") {
		return r
	}
	segments := strings.Split(escaped, "/")
	changed := false
	for i, segment := range segments {
		if strings.EqualFold(segment, "%2f") {
			segments[i] = "%252F"
			changed = true
		}
	}
	if !changed {
		return r
	}
	candidate := *r
	u := *r.URL
	u.RawPath = strings.Join(segments, "/")
	u.Path, _ = url.PathUnescape(u.RawPath) // The path was already validated by net/http.
	candidate.URL = &u
	return &candidate
}

func serveSlashPath(handler http.Handler, pattern string, w http.ResponseWriter, r *http.Request, escaped string) {
	_, template, _ := strings.Cut(pattern, " ")
	if writeExamples[pattern] == "" {
		unknownWritePath(w)
		return
	}
	parts := strings.Split(escaped, "/")
	for i, part := range strings.Split(template, "/") {
		if strings.HasPrefix(part, "{") {
			value, _ := url.PathUnescape(parts[i])
			r.SetPathValue(part[1:len(part)-1], value)
		}
	}
	r.Pattern = pattern
	handler.ServeHTTP(w, r)
}

func unknownWritePath(w http.ResponseWriter) {
	rejectWrite(w, http.StatusNotFound, "Unknown API path. Send a request to a path like the example.", writeExamples["PUT "+registerPath])
}

type routeMiss http.Header

// Header keeps the mux's Allow header available for the JSON reply.
func (m routeMiss) Header() http.Header { return http.Header(m) }

// WriteHeader discards the mux response status.
func (routeMiss) WriteHeader(int) {}

// Write discards the mux's plain text error body.
func (routeMiss) Write(p []byte) (int, error) { return len(p), nil }

func allowedExample(mux *http.ServeMux, r *http.Request, allow string) string {
	method, _, _ := strings.Cut(allow, ", ")
	candidate := *r
	candidate.Method = method
	_, pattern := mux.Handler(&candidate)
	if example := writeExamples[pattern]; example != "" {
		return example
	}
	return method + " " + r.URL.EscapedPath()
}

type writeAction func(*http.Request, *writeBody) ([]string, error)

func writeEndpoint(action writeAction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := readWriteBody(w, r)
		example := writeExamples[r.Pattern]
		if r.Pattern == "PUT "+registerPath {
			example = body.registerExample()
		}
		if err != nil {
			rejectWrite(w, http.StatusBadRequest, err.Error(), example)
			return
		}
		warnings, err := action(r, &body)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, hub.ErrClosed) {
				status = http.StatusServiceUnavailable
			}
			// The action can return a decode error, *state.RejectedError or hub.ErrClosed.
			rejectWrite(w, status, err.Error(), example)
			return
		}
		body.warn(warnings...)
		body.warnUnknown()
		if body.omitted {
			body.warnings = append(body.warnings, "More warnings were omitted, so send only the fields for this request.")
		}
		writeReply(w, http.StatusOK, struct {
			OK       bool     `json:"ok"`
			Warnings []string `json:"warnings"`
		}{true, body.warnings})
	}
}

func rejectWrite(w http.ResponseWriter, status int, message, example string) {
	writeReply(w, status, struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Example string `json:"example"`
	}{false, message, example})
}

func writeReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	// Replies contain only strings and booleans. An encoding error means
	// the connection can no longer accept the response.
	_ = encoder.Encode(value)
}

func missingField(field string) error {
	return fmt.Errorf("the %q field is missing. Send it as in the example", field)
}

func invalidField(field, want string) error {
	return fmt.Errorf("the %q field could not be read. Send %s", field, want)
}
