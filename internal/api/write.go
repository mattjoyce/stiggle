package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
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
	"PUT " + registerPath:    registerExample + `{"type":"progress","value":40,"total":200,"source":"worker"}`,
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
		source, err := b.endSource()
		if err != nil {
			return nil, err
		}
		return h.End(r.PathValue("tab"), source)
	}))
	mux.HandleFunc("DELETE "+registerPath, removeEndpoint(func(r *http.Request, seen state.Seen) ([]string, error) {
		return h.RemoveRegister(r.PathValue("tab"), r.PathValue("name"), seen)
	}))
	mux.HandleFunc("DELETE "+logPath, removeEndpoint(func(r *http.Request, seen state.Seen) ([]string, error) {
		return h.ClearLog(r.PathValue("tab"), seen)
	}))
	mux.HandleFunc("DELETE "+tabPath, removeEndpoint(func(r *http.Request, seen state.Seen) ([]string, error) {
		return h.RemoveTab(r.PathValue("tab"), seen)
	}))
	registerReads(mux, h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveAPI(mux, w, r)
	})
}

func serveAPI(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) {
	escaped := r.URL.EscapedPath()
	cleaned := path.Clean(escaped)
	// ServeMux redirects unclean paths. Reject them before the redirect
	// without treating escaped slashes or dots as path separators.
	if escaped != cleaned {
		unknownPath(w)
		return
	}
	handler, pattern := mux.Handler(r)
	if pattern != "" {
		mux.ServeHTTP(w, r) // Populate PathValue for the matched route.
		return
	}
	// Only the mux's built-in 404/405 handlers have an empty pattern.
	miss := make(routeMiss)
	handler.ServeHTTP(miss, r)
	if allow := miss.Header().Get("Allow"); allow != "" {
		w.Header().Set("Allow", allow)
		rejectRequest(w, http.StatusMethodNotAllowed, "This path accepts only "+allow+". Send a request as in the example.", allowedExample(mux, r, allow))
		return
	}
	unknownPath(w)
}

func unknownPath(w http.ResponseWriter) {
	rejectRequest(w, http.StatusNotFound, "Unknown API path. Send a request to a path like the example.", writeExamples["PUT "+registerPath])
}

type routeMiss http.Header

// Header keeps the mux's Allow header available for the JSON reply.
func (m routeMiss) Header() http.Header { return http.Header(m) }

// WriteHeader discards the mux response status.
func (routeMiss) WriteHeader(int) {}

// Write discards the mux's plain text error body.
func (routeMiss) Write(p []byte) (int, error) { return len(p), nil }

// allowedExample shows a request that the path accepts. It never shows a
// removal, because an agent can copy it.
func allowedExample(mux *http.ServeMux, r *http.Request, allow string) string {
	allowed := strings.Split(allow, ", ")
	for _, method := range []string{http.MethodPut, http.MethodPost, http.MethodGet} {
		if !slices.Contains(allowed, method) {
			continue
		}
		candidate := *r
		candidate.Method = method
		_, pattern := mux.Handler(&candidate)
		if example := writeExamples[pattern]; example != "" {
			return example
		}
		return method + " " + r.URL.EscapedPath()
	}
	return writeExamples["PUT "+registerPath]
}

var errSeen = errors.New("the parameters \"run\" and \"seq\" could not be read; send both from the state that you saw, or omit both")

// removeEndpoint reads the optional parameters run and seq: the state that the
// user saw.
func removeEndpoint(remove func(r *http.Request, seen state.Seen) ([]string, error)) http.HandlerFunc {
	return writeEndpoint(func(r *http.Request, _ *writeBody) ([]string, error) {
		query, err := url.ParseQuery(r.URL.RawQuery) // URL.Query drops what it cannot read.
		if err != nil {
			return nil, errSeen
		}
		if !query.Has("run") && !query.Has("seq") {
			return remove(r, state.Seen{})
		}
		seq, err := strconv.ParseUint(query.Get("seq"), 10, 64)
		if err != nil || query.Get("run") == "" {
			return nil, errSeen
		}
		return remove(r, state.Seen{Run: query.Get("run"), Seq: seq})
	})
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
			rejectRequest(w, http.StatusBadRequest, err.Error(), example)
			return
		}
		warnings, err := action(r, &body)
		if err != nil {
			status := http.StatusBadRequest
			var rejected *state.RejectedError
			switch {
			case errors.Is(err, hub.ErrClosed):
				status = http.StatusServiceUnavailable
			case errors.As(err, &rejected) && rejected.Replaced:
				status = http.StatusConflict
			}
			// The action can return a decode error, *state.RejectedError or hub.ErrClosed.
			rejectRequest(w, status, err.Error(), example)
			return
		}
		body.warn(warnings...)
		body.warnUnknown()
		if body.omitted {
			body.warnings = append(body.warnings, "More warnings were omitted, so send only the fields for this request.")
		}
		reply(w, http.StatusOK, struct {
			OK       bool     `json:"ok"`
			Warnings []string `json:"warnings"`
		}{true, body.warnings})
	}
}

func rejectRequest(w http.ResponseWriter, status int, message, example string) {
	reply(w, status, struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Example string `json:"example"`
	}{false, message, example})
}

func missingField(field string) error {
	return fmt.Errorf("the %q field is missing. Send it as in the example", field)
}

func invalidField(field, want string) error {
	return fmt.Errorf("the %q field could not be read. Send %s", field, want)
}
