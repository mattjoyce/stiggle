// Package serve runs the Stiggle server: settings, state, API and listener.
package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/page"
	"github.com/mattjoyce/stiggle/internal/settings"
	"github.com/mattjoyce/stiggle/internal/store"
)

const (
	// requestLimit is the time to read the header or the body of a request.
	// The stream sets its own limit for each write.
	requestLimit = 10 * time.Second
	idleLimit    = 2 * time.Minute
	stopLimit    = 5 * time.Second
)

// Usage describes the options of serve.
const Usage = `Usage:
  stiggle serve [--config <file>] [--addr <host:port>] [--db <file>] [--stale <duration>]

  --config  settings file             STIGGLE_CONFIG  default stiggle.yaml, if it exists
  --addr    address to listen on      STIGGLE_ADDR    default 0.0.0.0:8470
  --db      database file             STIGGLE_DB      default stiggle.db
  --stale   time before stale         STIGGLE_STALE   default 10m
`

// Run serves until ctx ends, then stops cleanly and returns nil. args are the
// arguments of the serve command. It writes one line to out when it listens.
// The error is settings.ErrHelp if the user asked for help.
func Run(ctx context.Context, args []string, lookupEnv func(string) (string, bool), workDir string, out io.Writer) error {
	config, err := settings.Load(ctx, args, lookupEnv, workDir)
	if err != nil {
		return err
	}
	pages, err := page.Handler()
	if err != nil {
		return err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", config.Addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s (correct --addr, or stop the program that uses it): %w", config.Addr, err)
	}

	defer func() { _ = listener.Close() }() // Usually the server closed it.

	file, stored, err := store.Open(ctx, config.DB)
	if err != nil {
		return err
	}
	live := hub.New(config.Stale, stored...)
	say, finish := speaker(out)
	defer finish()
	stopKeeper := startKeeper(live, file, say)

	say(fmt.Sprintf("stiggle: listening on http://%s. The data is in %s.\n", listener.Addr(), config.DB))
	err = answer(ctx, listener, route(api.New(live), pages), say)
	live.Close() // No more changes, so the last write contains all of them.
	return errors.Join(err, stopKeeper())
}

// answer serves requests until ctx ends.
func answer(ctx context.Context, listener net.Listener, handler http.Handler, say func(string)) error {
	streams, endStreams := context.WithCancel(context.WithoutCancel(ctx))
	defer endStreams()
	server := newServer(handler, requestLimit)
	server.BaseContext = func(net.Listener) context.Context { return streams }
	// A stream does not end by itself. Only streams use the context of their
	// request, so other requests continue and get the time to finish.
	server.RegisterOnShutdown(endStreams)

	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return fmt.Errorf("the server stopped: %w", err)
	case <-ctx.Done():
	}

	// ctx has ended, but the requests in progress get some time.
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopLimit)
	defer cancel()
	err := server.Shutdown(stopCtx)
	if errors.Is(err, context.DeadlineExceeded) {
		// The stop was asked for, so a writer that sends its request too slowly
		// does not make it a failure. Its request was not accepted.
		say("stiggle: stopped before each request was complete.\n")
		err = server.Close()
	}
	if err != nil {
		return fmt.Errorf("the server did not stop cleanly: %w", err)
	}
	return nil
}

// speaker writes messages without a wait, because nobody reads some outputs.
// The server must then also serve and stop. A message is discarded if too many
// wait. The function finish gives the last ones a short time.
func speaker(out io.Writer) (say func(string), finish func()) {
	queue, last, done := make(chan string, 8), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case message := <-queue:
				_, _ = io.WriteString(out, message)
				continue
			default:
			}
			select {
			case message := <-queue:
				_, _ = io.WriteString(out, message)
			case <-last:
				return
			}
		}
	}()
	return func(message string) {
			select {
			case queue <- message:
			default:
			}
		}, func() {
			close(last)
			select {
			case <-done:
			case <-time.After(200 * time.Millisecond):
			}
		}
}

// route gives reads outside /api/ to the page. The API gets all else, also a
// change with an incorrect path: its reply tells a writer how to correct it.
func route(toAPI, toPage http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		if read && r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/") {
			toPage.ServeHTTP(w, r)
			return
		}
		toAPI.ServeHTTP(w, r)
	})
}

// newServer limits the time of each part of a request.
func newServer(handler http.Handler, limit time.Duration) *http.Server {
	return &http.Server{
		Handler:           limitBody(ownPageOnly(handler), limit),
		ReadHeaderTimeout: limit,
		// This starts with the request, so it includes the time for the body.
		// The other half is for the reply, also when the body was too slow.
		WriteTimeout: 2 * limit,
		IdleTimeout:  idleLimit,
	}
}

// limitBody limits the time to read a body. Server.ReadTimeout is not suitable:
// it also ends a stream.
func limitBody(next http.Handler, limit time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != http.NoBody {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(limit))
		}
		next.ServeHTTP(w, r)
	})
}

// ownPageOnly refuses changes that a web page of another site sends through
// the user's browser. Programs such as curl are not affected.
func ownPageOnly(next http.Handler) http.Handler {
	origin := http.NewCrossOriginProtection()
	origin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "A web page of another site cannot change Stiggle; send the update from a program.",
		})
	}))
	return origin.Handler(next)
}
