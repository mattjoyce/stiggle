package client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
	"github.com/mattjoyce/stiggle/internal/update"
)

// patience is the limit for calls that must succeed.
const patience = 10 * time.Second

func newClient(t *testing.T, address string, limit time.Duration) *Client {
	t.Helper()
	base, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	c := New(base, limit)
	t.Cleanup(c.http.CloseIdleConnections)
	return c
}

type stiggle struct {
	*httptest.Server
	hub         *hub.Hub
	connections atomic.Int32

	mu    sync.Mutex
	paths []string
}

func newStiggle(t *testing.T, prefix string) *stiggle {
	t.Helper()
	s := &stiggle{hub: hub.New(time.Minute)}
	handler := http.StripPrefix(prefix, api.New(s.hub))
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.Method+" "+r.URL.EscapedPath())
		s.mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	s.Config.ConnState = func(_ net.Conn, connState http.ConnState) {
		if connState == http.StateNew {
			s.connections.Add(1)
		}
	}
	s.Start()
	t.Cleanup(func() {
		s.hub.Close()
		s.Close()
	})
	return s
}

func send(t *testing.T, c *Client, cmd update.Command) []string {
	t.Helper()
	if cmd.Tab == "" {
		cmd.Tab = "t"
	}
	if cmd.Source == "" {
		cmd.Source = "s"
	}
	warnings, err := c.Send(t.Context(), cmd)
	if err != nil {
		t.Fatalf("%+v: %v", cmd, err)
	}
	return warnings
}

func TestEachVerbReachesTheServer(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"", "/a/stiggle"} {
		s := newStiggle(t, prefix)
		c := newClient(t, s.URL+prefix+"/?a=b#c", patience)
		total := 200.0
		for _, cmd := range []update.Command{
			{Verb: update.Progress, Name: "files", Value: 40, Total: &total, Size: "wide"},
			{Verb: update.Progress, Name: "share", Value: 40},
			{Verb: update.Counter, Name: "items", Set: true, Value: -3},
			{Verb: update.Counter, Name: "items", Value: 2},
			{Verb: update.Counter, Name: "items", Value: 0},
			{Verb: update.Status, Name: "state", State: "blocked", Text: "a <b>\n"},
			{Verb: update.Text, Name: "note", Text: ""},
			{Verb: update.Text, Name: "old", Text: "x"},
			{Verb: update.Remove, Name: "old"},
			{Verb: update.Log, Text: "--it's \"done\"", Level: "warn"},
			{Verb: update.End},
		} {
			if warnings := send(t, c, cmd); len(warnings) != 0 {
				t.Errorf("%+v: warnings = %q", cmd, warnings)
			}
		}

		tab := s.hub.Snapshot().Tabs[0]
		got := map[string]state.Value{}
		for _, register := range tab.Registers {
			got[register.Name] = register.Value
			if register.Source != "s" || (register.Size == "wide") != (register.Name == "files") {
				t.Errorf("register = %+v", register)
			}
		}
		want := map[string]state.Value{
			"files": state.Progress{Value: 40, Total: 200},
			"share": state.Progress{Value: 40, Total: 100},
			"items": state.Counter{Value: -1},
			"state": state.Status{State: "blocked", Text: "a <b>\n"},
			"note":  state.Text{},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("registers = %+v, want %+v", got, want)
		}
		if len(tab.Log) != 1 || tab.Log[0].Text != "--it's \"done\"" || tab.Log[0].Level != "warn" || tab.Log[0].Source != "s" {
			t.Errorf("log = %+v", tab.Log)
		}
		if len(tab.Sources) != 1 || !tab.Sources[0].Ended {
			t.Errorf("sources = %+v", tab.Sources)
		}
		if tabs, err := c.Tabs(t.Context()); err != nil || !slices.Equal(tabs, []string{"t"}) {
			t.Errorf("tabs = %q, %v", tabs, err)
		}
		if n := s.connections.Load(); n != 1 {
			t.Errorf("the client used %d connections, want 1", n)
		}
	}
}

func TestNamesDoNotChangeTheEndpoint(t *testing.T) {
	t.Parallel()
	s := newStiggle(t, "")
	c := newClient(t, s.URL, patience)
	for raw, fixed := range map[string]string{
		"a/b": "ab", "x/../..": "x", "%2e": "2e", "%2F..": "2f", "a?b#c": "abc", "A b": "a-b", "a\r\nb": "ab", "é/log": "log",
	} {
		s.paths = nil
		warnings := send(t, c, update.Command{Verb: update.Remove, Tab: "t", Name: raw})
		// One is about the name and one says that there is no such register.
		if want := []string{"DELETE /api/tabs/t/reg/" + fixed}; !slices.Equal(s.paths, want) || len(warnings) != 2 {
			t.Errorf("name %q went to %q with %q, want %q", raw, s.paths, warnings, want)
		}
	}
	send(t, c, update.Command{Verb: update.Log, Tab: "a/reg/b", Text: "x"})
	if got := s.hub.TabNames(); !slices.Equal(got, []string{"aregb"}) {
		t.Errorf("tabs = %q", got)
	}

	s.paths = nil
	for _, raw := range []string{"", ".", "..", "/", "../..", "é"} {
		for _, cmd := range []update.Command{
			{Verb: update.Remove, Tab: "t", Name: raw}, {Verb: update.End, Tab: raw}, {Verb: update.Remove, Tab: raw, Name: "x"},
		} {
			if _, err := c.Send(t.Context(), cmd); err == nil {
				t.Errorf("%+v was accepted", cmd)
			}
		}
	}
	if s.paths != nil {
		t.Errorf("empty names were sent to %q", s.paths)
	}
}

func TestLocalErrors(t *testing.T) {
	t.Parallel()
	s := newStiggle(t, "")
	c := newClient(t, s.URL, patience)
	for _, cmd := range []update.Command{
		{Verb: "serve", Tab: "t"},
		{Verb: update.Counter, Tab: "t", Name: "n", Value: math.NaN()},
		{Verb: update.Log, Tab: "t", Text: strings.Repeat("x", maxBody)},
	} {
		if warnings, err := c.Send(t.Context(), cmd); err == nil || len(err.Error()) > 200 {
			t.Errorf("%.20q: %q, %v", cmd.Verb, warnings, err)
		}
	}
	if s.paths != nil {
		t.Errorf("sent %q", s.paths)
	}
	for _, base := range []*url.URL{nil, {}, {Scheme: "user", Opaque: "secret@host"}, {Scheme: "ftp", Host: "h"}, {Scheme: "http"}} {
		_, err := New(base, patience).Tabs(t.Context())
		if err == nil || !strings.Contains(err.Error(), "STIGGLE_URL") || strings.Contains(err.Error(), "secret") {
			t.Errorf("base %v: %v", base, err)
		}
	}
}

func TestRejectedUpdate(t *testing.T) {
	t.Parallel()
	c := newClient(t, newStiggle(t, "").URL, patience)
	_, err := c.Send(t.Context(), update.Command{Verb: update.Status, Tab: "t", Name: "n", State: "odd"})
	if err == nil || !strings.Contains(err.Error(), "blocked") || strings.Contains(err.Error(), "PUT") {
		t.Errorf("err = %v", err)
	}
}

func TestNoServer(t *testing.T) {
	t.Parallel()
	listener := listen(t)
	address := listener.Addr().String()
	_ = listener.Close()
	c := newClient(t, "http://user:secret@"+address+"/p/?key=secret", patience)
	_, err := c.Send(t.Context(), update.Command{Verb: update.End, Tab: "t"})
	if err == nil {
		t.Fatal("no error")
	}
	reason := "connection refused"
	if runtime.GOOS == "windows" { // Windows gives a different text.
		_, reason, _ = strings.Cut(err.Error(), "(")
		reason, _, _ = strings.Cut(reason, ")")
	}
	want := "cannot reach the server at http://" + address + "/p (" + reason + "). Start it with 'stiggle serve' or set STIGGLE_URL"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// rawServer gives each connection to serve and then closes it.
func rawServer(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	listener := listen(t)
	var group sync.WaitGroup
	t.Cleanup(func() {
		_ = listener.Close()
		group.Wait()
	})
	group.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			group.Go(func() {
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(patience))
				serve(conn)
			})
		}
	})
	return "http://" + listener.Addr().String()
}

// repeat writes text until the client goes away.
func repeat(conn net.Conn, text string, pause time.Duration) {
	for {
		if _, err := io.WriteString(conn, text); err != nil {
			return
		}
		time.Sleep(pause)
	}
}

func TestBadServersEndInTime(t *testing.T) {
	t.Parallel()
	const head = "HTTP/1.1 200 OK\r\n"
	for title, tc := range map[string]struct {
		want  string
		serve func(net.Conn)
	}{
		"no answer":    {"no answer in 300ms", func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) }},
		"not HTTP":     {"not HTTP", func(conn net.Conn) { _, _ = io.WriteString(conn, "SSH-2.0-x\x1b\r\n") }},
		"closes":       {"connection broke", func(net.Conn) {}},
		"slow headers": {"no answer in 300ms", func(conn net.Conn) { repeat(conn, "H", 100*time.Millisecond) }},
		"slow body":    {"no answer in 300ms", func(conn net.Conn) { repeat(conn, head+"\r\n", 100*time.Millisecond) }},
		"no body": {"no answer in 300ms", func(conn net.Conn) {
			_, _ = io.WriteString(conn, head+"Content-Length: 9\r\n\r\n")
			_, _ = io.Copy(io.Discard, conn)
		}},
		"endless body": {"not from Stiggle", func(conn net.Conn) {
			_, _ = io.WriteString(conn, head+"\r\n")
			repeat(conn, strings.Repeat("x", 4096), 0)
		}},
		"endless heads": {"not HTTP", func(conn net.Conn) {
			_, _ = io.WriteString(conn, head)
			repeat(conn, "A: "+strings.Repeat("x", 4096)+"\r\n", 0)
		}},
	} {
		t.Run(title, func(t *testing.T) {
			t.Parallel()
			address := rawServer(t, func(conn net.Conn) {
				// Data before the request is a different fault.
				if _, err := conn.Read(make([]byte, 4096)); err == nil {
					tc.serve(conn)
				}
			})
			c := newClient(t, address, 300*time.Millisecond)
			start := time.Now()
			_, err := c.Send(t.Context(), update.Command{Verb: update.Log, Tab: "t", Text: "x"})
			// Much more than the limit, because the test computer can be slow.
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("the call took %v", took)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(err.Error()) > 400 {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// The look-up of a host name can ignore its context.
func TestConnectThatHangsEndsInTime(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	c := New(&url.URL{Scheme: "http", Host: "example.invalid"}, 50*time.Millisecond)
	c.http.Transport.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) {
		<-release
		return nil, errors.New("released")
	}
	start := time.Now()
	_, err := c.Tabs(t.Context())
	if err == nil || !strings.HasPrefix(err.Error(), "cannot reach the server at http://example.invalid (no answer in 50ms)") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the call took %v", took)
	}
}

func TestCallerCanStop(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	c := newClient(t, rawServer(t, func(conn net.Conn) { cancel(); _, _ = io.Copy(io.Discard, conn) }), patience)
	if _, err := c.Tabs(ctx); err == nil || !strings.Contains(err.Error(), "was stopped") {
		t.Errorf("err = %v", err)
	}
}

// A transport can send a request again when a connection that it uses again
// closes. This server closes each connection after it gets the second request.
func TestUpdateIsNeverSentTwoTimes(t *testing.T) {
	t.Parallel()
	for _, cmd := range []update.Command{
		{Verb: update.Counter, Tab: "t", Name: "n", Value: 1},
		{Verb: update.Log, Tab: "t", Text: "x"},
		{Verb: update.Remove, Tab: "t", Name: "n"},
	} {
		for _, reset := range []bool{false, true} {
			var requests atomic.Int32
			c := newClient(t, rawServer(t, func(conn net.Conn) {
				reader := bufio.NewReader(conn)
				for i := range 2 {
					request, err := http.ReadRequest(reader)
					if err != nil {
						return
					}
					_, _ = io.Copy(io.Discard, request.Body)
					requests.Add(1)
					if i == 0 {
						_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 25\r\n\r\n{\"ok\":true,\"warnings\":[]}")
					}
				}
				if reset {
					_ = conn.(*net.TCPConn).SetLinger(0)
				}
			}), patience)
			if _, err := c.Send(t.Context(), cmd); err != nil {
				t.Fatal(err)
			}
			// A second attempt on a new connection would be a success.
			_, err := c.Send(t.Context(), cmd)
			if n := requests.Load(); err == nil || n != 2 {
				t.Errorf("%s, reset %v: %d requests for 2 calls, err = %v", cmd.Verb, reset, n, err)
			}
		}
	}
}

func TestStrangeReplies(t *testing.T) {
	t.Parallel()
	for title, tc := range map[string]struct {
		status     int
		body, want string
	}{
		"web page":       {200, "<html>", "is not from Stiggle"},
		"other JSON":     {200, `{"status":"up"}`, "is not from Stiggle"},
		"only ok":        {200, `{"ok":true}`, "is not from Stiggle"},
		"other tabs":     {200, `["wrong tab"]`, "is not from Stiggle"},
		"null":           {200, "null", "is not from Stiggle"},
		"empty":          {200, "", "is not from Stiggle"},
		"not found":      {404, "404 page not found", "(code 404) is not from Stiggle"},
		"foreign 400":    {400, `{"error":"x"}`, "is not from Stiggle"},
		"closed":         {503, `{"ok":false,"error":"The server stops."}`, "rejected the update: The server stops"},
		"terminal codes": {400, `{"ok":false,"error":"a\u001b[2J\u202e\nb` + strings.Repeat("x", 9000) + `","example":"c\u0007"}`, "a[2J bxx"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		c := newClient(t, server.URL, patience)
		_, sendErr := c.Send(t.Context(), update.Command{Verb: update.End, Tab: "t"})
		_, tabsErr := c.Tabs(t.Context())
		for _, err := range []error{sendErr, tabsErr} {
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(err.Error()) > 800 || strings.ContainsAny(err.Error(), "\x1b\u202e\n\a") {
				t.Errorf("%s: err = %q", title, err)
			}
		}
		server.Close()
	}
}

func TestWarningsAreLimited(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"ok":true,"warnings":["a\u001b[1m%s"%s]}`, strings.Repeat("é", 1000), strings.Repeat(`,"b"`, 100))
	}))
	t.Cleanup(server.Close)
	warnings := send(t, newClient(t, server.URL, patience), update.Command{Verb: update.End})
	if len(warnings) != maxWarnings+1 || !strings.HasPrefix(warnings[0], "a[1mé") || len([]rune(warnings[0])) != maxText+3 ||
		warnings[maxWarnings] != "81 more warnings are not shown." {
		t.Errorf("%d warnings: %.700q", len(warnings), warnings)
	}
}

func TestNoRedirectAndNoProxy(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	c := newClient(t, server.URL, patience)
	_, err := c.Send(t.Context(), update.Command{Verb: update.End, Tab: "t"})
	_, tabsErr := c.Tabs(t.Context())
	err = errors.Join(err, tabsErr)
	if err == nil || strings.Count(err.Error(), "code 307") != 2 || requests.Load() != 2 {
		t.Errorf("%d requests, err = %v", requests.Load(), err)
	}
	// The standard library never uses a proxy for localhost, so a request
	// cannot show this.
	if c.http.Transport.(*http.Transport).Proxy != nil {
		t.Error("the client uses a proxy")
	}
}
