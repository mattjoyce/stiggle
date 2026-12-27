package serve

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
)

// A writer that sends its body too slowly, or that goes away, gets a reply
// within the limit and changes nothing.
func TestIncompleteBody(t *testing.T) {
	t.Parallel()
	live := hub.New(time.Minute)
	t.Cleanup(live.Close)
	server := newServer(api.New(live), 200*time.Millisecond)
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	// This is correct JSON, but it is shorter than the length in the header.
	const body = `{"type":"text","value":"x","text":"x"}`
	for _, tc := range []struct {
		name, request string
		closeWrite    bool
		want          int
	}{
		{"slow", "PUT /api/tabs/t/reg/r HTTP/1.1\r\nHost: x\r\n", false, http.StatusBadRequest},
		{"cut", "PUT /api/tabs/t/reg/r HTTP/1.1\r\nHost: x\r\n", true, http.StatusBadRequest},
		{"unknown path", "PUT /other HTTP/1.1\r\nHost: x\r\n", false, http.StatusNotFound},
		{"other site", "POST /api/tabs/t/log HTTP/1.1\r\nHost: x\r\nOrigin: http://other.example\r\n", false, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(conn, tc.request+"Content-Length: 100\r\n\r\n"+body); err != nil {
				t.Fatal(err)
			}
			if tc.closeWrite {
				if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
					t.Fatal(err)
				}
			}
			response, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatalf("no reply: %v", err)
			}
			defer func() { _ = response.Body.Close() }()
			if response.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", response.StatusCode, tc.want)
			}
			if names := live.TabNames(); len(names) != 0 {
				t.Errorf("an incomplete request made the tabs %q", names)
			}
		})
	}
}
