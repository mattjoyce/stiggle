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
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/settings"
)

const (
	// requestLimit is the time to read a request or to write a reply. The
	// stream sets its own limit for each write.
	requestLimit = 10 * time.Second
	idleLimit    = 2 * time.Minute
	stopLimit    = 5 * time.Second
)

// Usage describes the options of serve.
const Usage = `Usage:
  stiggle serve [--config <file>] [--addr <host:port>] [--db <file>] [--stale <duration>]

  --config  settings file             STIGGLE_CONFIG  default stiggle.yaml, if it exists
  --addr    address to listen on      STIGGLE_ADDR    default 0.0.0.0:8470
  --db      database file (from R4)   STIGGLE_DB      default stiggle.db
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
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", config.Addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s (stop the other program or set --addr): %w", config.Addr, err)
	}

	live := hub.New(config.Stale)
	defer live.Close()
	streams, endStreams := context.WithCancel(context.WithoutCancel(ctx))
	defer endStreams()
	server := &http.Server{
		Handler:           protect(api.New(live)),
		ReadHeaderTimeout: requestLimit,
		WriteTimeout:      requestLimit,
		IdleTimeout:       idleLimit,
		BaseContext:       func(net.Listener) context.Context { return streams },
	}
	// A stream does not end by itself. Only streams use the context of their
	// request, so other requests continue and get the time to finish.
	server.RegisterOnShutdown(endStreams)

	_, _ = fmt.Fprintf(out, "stiggle: listening on http://%s. The data is in memory only and is lost when the server stops.\n", listener.Addr())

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
	if err := server.Shutdown(stopCtx); err != nil {
		if closeErr := server.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		return fmt.Errorf("the server did not stop cleanly: %w", err)
	}
	return nil
}

// protect limits the time of a request body, and refuses changes that a web
// page of another site sends through the user's browser. Programs such as curl
// are not affected.
func protect(next http.Handler) http.Handler {
	origin := http.NewCrossOriginProtection()
	origin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "A web page of another site cannot change Stiggle; send the update from a program.",
		})
	}))
	return origin.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Not Server.ReadTimeout: that would also end a stream.
		if r.Body != http.NoBody {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(requestLimit))
		}
		next.ServeHTTP(w, r)
	}))
}
