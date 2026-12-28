// Package api is the HTTP API of Stiggle (SPEC.md section 8).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
)

// streamTiming is the timing of GET /api/stream.
type streamTiming struct {
	beat  time.Duration // The time between comment lines.
	limit time.Duration // The maximum time for one write.
	stop  time.Duration // The maximum time for a write after the request ends.
}

var streamDefaults = streamTiming{beat: 15 * time.Second, limit: 10 * time.Second, stop: time.Second}

// registerReads adds the requests that read the state.
func registerReads(mux *http.ServeMux, h *hub.Hub) {
	registerReadsTimed(mux, h, streamDefaults)
}

func registerReadsTimed(mux *http.ServeMux, h *hub.Hub, timing streamTiming) {
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, h.Snapshot())
	})
	mux.HandleFunc("GET /api/tabs", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, h.TabNames())
	})
	mux.HandleFunc("GET /api/stream", func(w http.ResponseWriter, r *http.Request) {
		streamEvents(w, r, h, timing)
	})
}

// readFailure is the body of a reply to a read that failed.
type readFailure struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// reply sends value as JSON. It encodes all of it first, so that an error
// cannot leave half a reply.
func reply(w http.ResponseWriter, status int, value any) {
	var body bytes.Buffer
	if err := readEncode(&body, value); err != nil {
		status = http.StatusInternalServerError
		body.Reset()
		// A readFailure always encodes.
		_ = readEncode(&body, readFailure{Error: "The server could not encode the reply (" + err.Error() + "); report this fault."})
	}
	header := w.Header()
	header.Set("Content-Type", "application/json")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes()) // An error means that the client went away.
}

// readEncode writes value as one line of JSON. The text of writers stays as it
// is: the page shows it as text, never as HTML.
func readEncode(body *bytes.Buffer, value any) error {
	encoder := json.NewEncoder(body)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

// runHeader tells the page if the events and the state are from the same server.
const runHeader = "Stiggle-Run"

// streamEvents sends changes as server-sent events until the client goes away,
// the subscription ends or a write takes too long.
func streamEvents(w http.ResponseWriter, r *http.Request, h *hub.Hub, timing streamTiming) {
	// Subscribe before the headers go out: a page that sees them and then gets
	// the state misses nothing.
	sub, err := h.Subscribe()
	if err != nil {
		reply(w, http.StatusServiceUnavailable, readFailure{Error: err.Error()})
		return
	}
	defer sub.Close()

	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set(runHeader, h.Run())
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	// A write deadline stays on the connection, so do not use it again.
	header.Set("Connection", "close")

	control := http.NewResponseController(w)
	ctx := r.Context()
	shorten := func() { _ = control.SetWriteDeadline(time.Now().Add(timing.stop)) }
	// The server also writes after the handler returns. That has a limit too.
	defer shorten()
	// The request ends when the server stops. A write to a reader that stopped
	// reading can be in progress, and it must not hold the server.
	defer context.AfterFunc(ctx, shorten)()

	// send writes and flushes within the limit. The first call also sends the
	// headers. It is false if the stream cannot continue.
	send := func(data []byte) bool {
		// This also replaces the WriteTimeout of the server.
		if control.SetWriteDeadline(time.Now().Add(timing.limit)) != nil {
			return false
		}
		// If the request ends after this check, shorten replaces the deadline.
		if ctx.Err() != nil {
			return false
		}
		if _, err := w.Write(data); err != nil {
			return false
		}
		if control.Flush() != nil {
			return false
		}
		// No limit while there is nothing to write. With HTTP/2, a deadline
		// that ends between writes stops the stream.
		return control.SetWriteDeadline(time.Time{}) == nil
	}

	comment := []byte(":\n\n")
	if !send(comment) || r.Method == http.MethodHead {
		return
	}
	beat := time.NewTicker(timing.beat)
	defer beat.Stop()
	var message bytes.Buffer
	for {
		select {
		case <-ctx.Done():
			return
		case <-beat.C:
			if !send(comment) {
				return
			}
		case event, open := <-sub.Events():
			// After an encode error the page connects again and gets the state.
			if !open || streamMessage(&message, event) != nil || !send(message.Bytes()) {
				return
			}
		}
	}
}

// streamMessage puts one server-sent event in message. JSON has no line breaks,
// so one data line is sufficient.
func streamMessage(message *bytes.Buffer, event state.Event) error {
	message.Reset()
	message.WriteString("event: " + string(event.Kind) + "\ndata: ")
	if err := readEncode(message, event); err != nil {
		return err
	}
	message.WriteByte('\n')
	return nil
}
