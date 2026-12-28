// Package client sends commands to the server (SPEC.md sections 8 and 9.3). It
// never waits longer than its limit and never sends an update two times.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
)

// Limit is the maximum time for one call in the program.
const Limit = time.Second

const (
	maxBody     = 64 << 10 // For a request, as in the server, and for a reply.
	maxText     = 600      // The characters of one text from the server.
	maxWarnings = 20       // More than the server sends.
)

// DownError means that no Stiggle server answered. All other errors are about
// one command, and the next command can be satisfactory.
type DownError struct {
	message string
	// NotSent is true if there was no connection, so the server cannot have
	// the command.
	NotSent bool
}

func (e *DownError) Error() string { return e.message }

func down(format string, args ...any) error {
	return &DownError{message: fmt.Sprintf(format, args...)}
}

// Client sends commands to one server. It uses its connection again. It is safe
// for concurrent use.
type Client struct {
	base  url.URL
	limit time.Duration
	http  *http.Client
}

// New returns a client for the server at base, which can have a path prefix.
// The limit is for one full call: from the look-up of the host to the end of
// the reply. Use Limit, or less in a test.
func New(base *url.URL, limit time.Duration) *Client {
	var protocols http.Protocols
	protocols.SetHTTP1(true) // HTTP/2 has its own rules to send a request again.
	c := &Client{limit: limit, http: &http.Client{
		Transport: &http.Transport{
			// Proxy is not set: the server is in the home network.
			// The transport continues to connect after a call ends, so this
			// needs its own limits.
			DialContext:            (&net.Dialer{Timeout: limit}).DialContext,
			TLSHandshakeTimeout:    limit,
			Protocols:              &protocols,
			DisableCompression:     true,
			MaxResponseHeaderBytes: maxBody,
			// Less than the server, so that the server does not close the
			// connection while an update is on its way.
			IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if base != nil {
		c.base = *base
	}
	c.base.RawQuery, c.base.ForceQuery, c.base.Fragment, c.base.RawFragment = "", false, "", ""
	if c.base.Path == "" {
		c.base.Path = "/"
	}
	return c
}

// Send makes one attempt to send the command. The tab and the source must be
// there. The warnings tell the writer what to correct. An error is one line.
func (c *Client) Send(ctx context.Context, cmd update.Command) ([]string, error) {
	// The names are corrected here with the rules of the server. A path with
	// only correct names cannot go to a different endpoint: "rm .." must not
	// remove the tab, also if a proxy decodes the path.
	tab, warnings, err := name.Tab(cmd.Tab)
	if err != nil {
		return nil, err
	}
	method, path, fields := http.MethodPut, []string{"api", "tabs", tab}, map[string]any{}
	switch cmd.Verb {
	case update.Log:
		method, path = http.MethodPost, append(path, "log")
	case update.End:
		method, path = http.MethodPost, append(path, "end")
	case update.Progress, update.Counter, update.Status, update.Timer, update.Countdown, update.Text, update.Remove:
		register, more, err := name.Register(cmd.Name)
		if err != nil {
			return nil, err
		}
		path, warnings = append(path, "reg", register), append(warnings, more...)
	default:
		return nil, fmt.Errorf("the command %.40q cannot be sent to the server", cmd.Verb)
	}

	var body []byte
	if cmd.Verb == update.Remove {
		method = http.MethodDelete
	} else {
		addFields(fields, cmd)
		if body, err = json.Marshal(fields); err != nil {
			return nil, fmt.Errorf("the update cannot be written as JSON (%s). Send finite numbers", clean(err.Error()))
		}
		if len(body) > maxBody {
			return nil, fmt.Errorf("the update has %d bytes and the maximum is %d. Send a shorter text", len(body), maxBody)
		}
	}

	status, raw, err := c.do(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	var reply struct {
		OK       bool     `json:"ok"`
		Warnings []string `json:"warnings"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &reply) != nil || !reply.OK || reply.Warnings == nil {
		return nil, c.refused(status, raw)
	}
	return cleanAll(append(warnings, reply.Warnings...)), nil
}

// Tabs gets the names of the tabs.
func (c *Client) Tabs(ctx context.Context) ([]string, error) {
	status, raw, err := c.do(ctx, http.MethodGet, []string{"api", "tabs"}, nil)
	if err != nil {
		return nil, err
	}
	var tabs []string
	if status != http.StatusOK || json.Unmarshal(raw, &tabs) != nil || tabs == nil {
		return nil, c.refused(status, raw)
	}
	for _, tab := range tabs {
		if correct, _, err := name.Tab(tab); err != nil || correct != tab {
			return nil, c.refused(status, raw)
		}
	}
	return tabs, nil
}

// addFields adds the fields of the request body. The server knows the defaults
// of the fields that are absent.
func addFields(fields map[string]any, cmd update.Command) {
	text := func(field, value string) {
		if value != "" {
			fields[field] = value
		}
	}
	text("source", cmd.Source)
	switch cmd.Verb {
	case update.End:
		return
	case update.Log:
		fields["text"] = cmd.Text
		text("level", cmd.Level)
		return
	case update.Progress:
		fields["value"] = cmd.Value
		if cmd.Total != nil {
			fields["total"] = *cmd.Total
		}
	case update.Counter:
		if cmd.Set {
			fields["set"] = cmd.Value
		} else {
			fields["inc"] = cmd.Value
		}
	case update.Status:
		fields["state"] = cmd.State
		text("text", cmd.Text)
	case update.Timer:
		fields["action"] = cmd.Action
	case update.Countdown:
		if cmd.Seconds > 0 {
			fields["seconds"] = cmd.Seconds
		} else {
			fields["deadline"] = cmd.Deadline
		}
	case update.Text:
		fields["value"] = cmd.Text
	}
	fields["type"] = cmd.Verb
	text("size", cmd.Size)
}

// do makes one request and reads the full reply in the limit.
func (c *Client) do(ctx context.Context, method string, path []string, body []byte) (int, []byte, error) {
	if (c.base.Scheme != "http" && c.base.Scheme != "https") || c.base.Host == "" {
		// The text is not shown, because it can contain a password.
		return 0, nil, down("the server address is not a correct URL. Set STIGGLE_URL, for example to http://localhost:8470")
	}
	ctx, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})

	request, err := http.NewRequestWithContext(ctx, method, c.base.JoinPath(path...).String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("the request cannot be made. Set STIGGLE_URL, for example to http://localhost:8470")
	}
	// The transport can send a request again only if it can get the body again.
	request.GetBody = nil
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return 0, nil, c.failed(err, connected.Load())
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return 0, nil, c.failed(err, true)
	}
	if len(raw) > maxBody {
		raw = nil // This is not a reply of Stiggle.
	}
	return response.StatusCode, raw, nil
}

// failed describes a request that got no reply.
func (c *Client) failed(err error, connected bool) error {
	if errors.Is(err, context.Canceled) {
		return down("the request to %s was stopped before the reply", c.address())
	}
	if !connected {
		return &DownError{NotSent: true, message: fmt.Sprintf("cannot reach the server at %s (%s). Start it with 'stiggle serve' or set STIGGLE_URL",
			c.address(), c.reason(err))}
	}
	reason := "the connection broke or the reply is not HTTP"
	if isTimeout(err) {
		reason = c.reason(err)
	}
	return down("no full reply from %s (%s). Examine the server, or set STIGGLE_URL if a different program uses that port",
		c.address(), reason)
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

// reason says in a few words why there is no connection.
func (c *Client) reason(err error) string {
	var lookup *net.DNSError
	switch {
	case isTimeout(err):
		return fmt.Sprintf("no answer in %v", c.limit)
	case errors.As(err, &lookup):
		return "the host name was not found"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	}
	// The outer errors repeat the URL and the addresses.
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return strings.TrimRight(clean(err.Error()), ".")
}

// refused describes a reply that does not accept the request.
func (c *Client) refused(status int, raw []byte) error {
	var reply struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.OK == nil || *reply.OK || reply.Error == "" || status == http.StatusOK {
		return down("the reply from %s (code %d) is not from Stiggle. Perhaps a different program uses that port. Set STIGGLE_URL to the address of 'stiggle serve'",
			c.address(), status)
	}
	// The example of the server is an HTTP request. It would not help here.
	message := "the server rejected the update: " + clean(reply.Error)
	if status == http.StatusServiceUnavailable {
		return &DownError{NotSent: true, message: message} // It stops, and did not use the update.
	}
	return errors.New(message)
}

// address is the URL of the server without its user name and password.
func (c *Client) address() string {
	shown := c.base
	shown.User = nil
	return clean(strings.TrimSuffix(shown.String(), "/"))
}

func cleanAll(texts []string) []string {
	more := len(texts) - maxWarnings
	if more > 0 {
		texts = texts[:maxWarnings]
	}
	for i := range texts {
		texts[i] = clean(texts[i])
	}
	if more > 0 {
		texts = append(texts, fmt.Sprintf("%d more warnings are not shown.", more))
	}
	return texts
}

// clean makes one short line of a text from the server. Control and format
// characters could change what a terminal shows.
func clean(raw string) string {
	var line strings.Builder
	n := 0
	for _, r := range raw {
		switch {
		case n == maxText:
			return line.String() + "..."
		case unicode.IsSpace(r):
			r = ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			continue
		}
		line.WriteRune(r)
		n++
	}
	return strings.TrimSpace(line.String())
}
