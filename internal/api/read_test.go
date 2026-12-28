package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
)

// readPatience is how long a test waits for something that must happen.
const readPatience = 5 * time.Second

type readServer struct {
	*httptest.Server
	hub *hub.Hub
	// ended gets a value each time a stream handler returns.
	ended chan struct{}
}

// newReadServer starts a real server. configure can change it before the start.
func newReadServer(t *testing.T, timing streamTiming, configure func(*http.Server)) *readServer {
	t.Helper()
	s := &readServer{hub: hub.New(10 * time.Minute), ended: make(chan struct{}, 16)}
	mux := http.NewServeMux()
	registerReadsTimed(mux, s.hub, timing)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
		if r.URL.Path == "/api/stream" {
			s.ended <- struct{}{}
		}
	}))
	if configure != nil {
		configure(s.Config)
	}
	s.Start()
	t.Cleanup(func() {
		s.hub.Close() // This ends the streams, so that Close does not wait.
		s.Close()
	})
	return s
}

func (s *readServer) waitForEnd(t *testing.T) {
	t.Helper()
	select {
	case <-s.ended:
	case <-time.After(readPatience):
		t.Fatal("the stream handler did not end")
	}
}

func (s *readServer) request(ctx context.Context, t *testing.T, method, path string) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, s.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := s.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func (s *readServer) get(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	response := s.request(t.Context(), t, http.MethodGet, path)
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

// open starts a stream. It ends with the test or after readPatience.
func (s *readServer) open(t *testing.T) (*http.Response, *bufio.Reader) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), readPatience)
	t.Cleanup(cancel)
	response := s.request(ctx, t, http.MethodGet, "/api/stream")
	if got := response.Header.Get("Stiggle-Run"); got == "" || got != s.hub.Snapshot().Run {
		t.Errorf("the run of the stream is %q", got)
	}
	return response, bufio.NewReader(response.Body)
}

// readBlock reads the lines up to the next empty line.
func readBlock(t *testing.T, stream *bufio.Reader) []string {
	t.Helper()
	var lines []string
	for {
		line, err := stream.ReadString('\n')
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		if line == "\n" {
			return lines
		}
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}
}

// readEvent reads the next event, and ignores comments.
func readEvent(t *testing.T, stream *bufio.Reader) map[string]any {
	t.Helper()
	for {
		lines := readBlock(t, stream)
		if len(lines) == 1 && strings.HasPrefix(lines[0], ":") {
			continue
		}
		if len(lines) != 2 {
			t.Fatalf("event = %q", lines)
		}
		kind, hasKind := strings.CutPrefix(lines[0], "event: ")
		data, hasData := strings.CutPrefix(lines[1], "data: ")
		event := readObject(t, data)
		if !hasKind || !hasData || event["kind"] != kind {
			t.Fatalf("event = %q", lines)
		}
		return event
	}
}

func readObject(t *testing.T, text string) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(text), &object); err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	return object
}

func readNumber(object map[string]any, key string) int {
	number, _ := object[key].(float64)
	return int(number)
}

func readPut(t *testing.T, h *hub.Hub, tab, register string, input state.Input) {
	t.Helper()
	if _, err := h.Put(tab, register, state.Update{Source: "s", Input: input}); err != nil {
		t.Error(err)
	}
}

func readHeaders(t *testing.T, response *http.Response, status int, contentType string) {
	t.Helper()
	if response.StatusCode != status {
		t.Errorf("status = %d, want %d", response.StatusCode, status)
	}
	for key, want := range map[string]string{"Content-Type": contentType, "Cache-Control": "no-store"} {
		if got := response.Header.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestReadEmpty(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	response, body := s.get(t, "/api/tabs")
	readHeaders(t, response, http.StatusOK, "application/json")
	if body != "[]\n" {
		t.Errorf("tabs = %q", body)
	}
	_, body = s.get(t, "/api/state")
	if !strings.HasSuffix(body, `"stale_seconds":600,"tabs":[]}`+"\n") {
		t.Errorf("state = %q", body)
	}

	// A tab that has no registers, sources or log lines left.
	if _, err := s.hub.Log("a", state.LogInput{Source: "s"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.ClearLog("a", state.Seen{}); err != nil {
		t.Fatal(err)
	}
	_, body = s.get(t, "/api/state")
	for _, want := range []string{`"registers":[]`, `"log":[]`} {
		if !strings.Contains(body, want) {
			t.Errorf("state = %q, want %s", body, want)
		}
	}
}

func TestReadStateShape(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	total := 200.0
	put := func(register, size string, input state.Input) {
		if _, err := s.hub.Put("anam.ingest", register, state.Update{Source: "ingest-agent", Size: size, Input: input}); err != nil {
			t.Fatal(err)
		}
	}
	put("files", "", state.SetProgress{Value: 40, Total: &total})
	put("errors", "wide", state.SetCounter{Value: 3})
	put("state", "", state.SetStatus{State: "blocked", Text: "<b>Schema & decision</b>"})
	put("note", "", state.SetText{Value: "a\nb"})
	if _, err := s.hub.Log("anam.ingest", state.LogInput{Source: "ingest-agent", Text: "Parsed <batch> 4"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.Put("zed", "n", state.Update{Source: "s", Input: state.SetCounter{}}); err != nil {
		t.Fatal(err)
	}

	response, body := s.get(t, "/api/state")
	readHeaders(t, response, http.StatusOK, "application/json")
	times := regexp.MustCompile(`"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,3})?Z"`)
	const source = `"source":"ingest-agent","updated":T,`
	want := `{"run":"RUN","seq":SEQ,"server_time":T,"stale_seconds":600,"tabs":[` +
		`{"name":"anam.ingest","sources":[{"name":"ingest-agent","last_seen":T,"ended":false}],"registers":[` +
		`{"name":"files","type":"progress","order":1,"size":null,` + source + `"value":{"value":40,"total":200},"samples":[[T,40]]},` +
		`{"name":"errors","type":"counter","order":2,"size":"wide",` + source + `"value":{"value":3},"samples":[[T,3]]},` +
		`{"name":"state","type":"status","order":3,"size":null,` + source + `"value":{"state":"blocked","text":"<b>Schema & decision</b>"},"samples":[]},` +
		`{"name":"note","type":"text","order":4,"size":null,` + source + `"value":{"value":"a\nb"},"samples":[]}],` +
		`"log":[{"id":1,"time":T,"source":"ingest-agent","level":"info","text":"Parsed <batch> 4"}]},` +
		`{"name":"zed","sources":[{"name":"s","last_seen":T,"ended":false}],"registers":[` +
		`{"name":"n","type":"counter","order":1,"size":null,"source":"s","updated":T,"value":{"value":0},"samples":[[T,0]]}],"log":[]}]}` + "\n"
	now := s.hub.Snapshot()
	want = strings.NewReplacer("RUN", now.Run, "SEQ", fmt.Sprint(now.Seq)).Replace(want)
	if got := times.ReplaceAllString(body, "T"); got != want {
		t.Errorf("state =\n%s\nwant\n%s", got, want)
	}

	if _, body = s.get(t, "/api/tabs"); body != `["anam.ingest","zed"]`+"\n" {
		t.Errorf("tabs = %q", body)
	}
}

func TestReadEncodeErrorLeavesNoHalfReply(t *testing.T) {
	t.Parallel()
	recorder := httptest.NewRecorder()
	reply(recorder, http.StatusOK, []float64{1, math.NaN()})
	body := readObject(t, recorder.Body.String())
	if recorder.Code != http.StatusInternalServerError || body["ok"] != false || body["error"] == "" {
		t.Errorf("%d %q", recorder.Code, recorder.Body)
	}
}

func TestStreamEvents(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	first := int(s.hub.Snapshot().Seq)
	response, stream := s.open(t)
	readHeaders(t, response, http.StatusOK, "text/event-stream")
	readPut(t, s.hub, "t", "r", state.SetText{Value: "<i>\r\n\u2028"})
	if _, err := s.hub.Log("t", state.LogInput{Source: "s", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.ClearLog("t", state.Seen{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.RemoveRegister("t", "r", state.Seen{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.RemoveTab("t", state.Seen{}); err != nil {
		t.Fatal(err)
	}
	var kinds []any
	for seq := first + 1; len(kinds) == 0 || kinds[len(kinds)-1] != "tab_removed"; seq++ {
		event := readEvent(t, stream)
		if readNumber(event, "seq") != seq || event["tab"] != "t" {
			t.Fatalf("event %d = %v", seq, event)
		}
		kinds = append(kinds, event["kind"])
	}
	want := []any{"register", "source", "log", "log_cleared", "register_removed", "tab_removed"}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
}

// readPage applies events to a state, as the page does.
type readPage struct {
	seq  int
	tabs map[string]map[string]any
}

func newReadPage(snapshot map[string]any) *readPage {
	page := &readPage{seq: readNumber(snapshot, "seq"), tabs: map[string]map[string]any{}}
	for _, tab := range snapshot["tabs"].([]any) {
		tab := tab.(map[string]any)
		page.tabs[tab["name"].(string)] = tab
	}
	return page
}

// readReplace replaces the item with the same name, and keeps the sequence.
func readReplace(list []any, item map[string]any, less func(a, b map[string]any) int) []any {
	list = readRemove(list, item["name"])
	list = append(list, item)
	slices.SortFunc(list, func(a, b any) int { return less(a.(map[string]any), b.(map[string]any)) })
	return list
}

func readRemove(list []any, name any) []any {
	return slices.DeleteFunc(list, func(old any) bool { return old.(map[string]any)["name"] == name })
}

func (p *readPage) apply(t *testing.T, event map[string]any) {
	t.Helper()
	seq := readNumber(event, "seq")
	if seq <= p.seq {
		return
	}
	if seq != p.seq+1 {
		t.Fatalf("event %d after %d", seq, p.seq)
	}
	p.seq = seq
	name := event["tab"].(string)
	if event["kind"] == "tab_removed" {
		delete(p.tabs, name)
		return
	}
	tab := p.tabs[name]
	if tab == nil {
		tab = map[string]any{"name": name, "sources": []any{}, "registers": []any{}, "log": []any{}}
		p.tabs[name] = tab
	}
	switch event["kind"] {
	case "register":
		tab["registers"] = readReplace(tab["registers"].([]any), event["register"].(map[string]any),
			func(a, b map[string]any) int { return readNumber(a, "order") - readNumber(b, "order") })
	case "register_removed":
		tab["registers"] = readRemove(tab["registers"].([]any), event["name"])
	case "source":
		tab["sources"] = readReplace(tab["sources"].([]any), event["source"].(map[string]any),
			func(a, b map[string]any) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
	case "log":
		tab["log"] = append(tab["log"].([]any), event["log"])
	case "log_cleared":
		tab["log"] = []any{}
	default:
		t.Fatalf("unknown event %v", event)
	}
}

// differs compares the page with a state, without server_time.
func (p *readPage) differs(snapshot map[string]any) bool {
	fresh := newReadPage(snapshot)
	return p.seq != fresh.seq || !reflect.DeepEqual(p.tabs, fresh.tabs)
}

func TestStreamThenStateMissesNothing(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	_, stream := s.open(t)

	const writers, rounds = 4, 60
	var group sync.WaitGroup
	underway := make(chan struct{})
	var once sync.Once
	for w := range writers {
		group.Go(func() {
			source := fmt.Sprintf("s%d", w)
			for i := range rounds {
				tab := fmt.Sprintf("t%d", (w+i/20)%3)
				update := state.Update{Source: source, Input: state.SetCounter{Value: float64(i)}}
				_, err := s.hub.Put(tab, fmt.Sprintf("r%d", i%5), update)
				switch {
				case err != nil:
				case i%10 == 3:
					_, err = s.hub.Log(tab, state.LogInput{Source: source, Text: fmt.Sprint(i)})
				case i%17 == 5:
					_, err = s.hub.RemoveRegister(tab, "r1", state.Seen{})
				case w == 0 && i == 25:
					_, err = s.hub.ClearLog(tab, state.Seen{})
				case w == 1 && i == 45:
					_, err = s.hub.RemoveTab(tab, state.Seen{})
				}
				if err != nil {
					t.Error(err)
				}
				if i == rounds/3 {
					once.Do(func() { close(underway) })
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
	<-underway
	_, body := s.get(t, "/api/state")
	page := newReadPage(readObject(t, body))
	group.Wait()

	// Some events come later, because of the limit of 5 each second.
	deadline := time.Now().Add(readPatience)
	for {
		_, body = s.get(t, "/api/state")
		fresh := readObject(t, body)
		for page.seq < readNumber(fresh, "seq") {
			page.apply(t, readEvent(t, stream))
		}
		if !page.differs(fresh) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the page = %v\nfresh state = %s", page.tabs, body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestStreamLimitsOneRegister(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	_, stream := s.open(t)
	start := time.Now()
	last := 0
	for time.Since(start) < 500*time.Millisecond {
		last++
		readPut(t, s.hub, "t", "r", state.SetCounter{Value: float64(last)})
		time.Sleep(time.Millisecond)
	}
	registers, value := 0, 0
	for value != last {
		event := readEvent(t, stream)
		if event["kind"] != "register" {
			continue
		}
		registers++
		value = readNumber(event["register"].(map[string]any)["value"].(map[string]any), "value")
	}
	// One at the start, then one for each 200 ms.
	if most := int(time.Since(start)/(200*time.Millisecond)) + 1; registers > most {
		t.Errorf("%d events for %d updates, want a maximum of %d", registers, last, most)
	}
}

func TestStreamCommentsOutliveWriteTimeout(t *testing.T) {
	t.Parallel()
	const writeTimeout = 100 * time.Millisecond
	// The time between comments is longer than the limit of one write.
	s := newReadServer(t, streamTiming{beat: 60 * time.Millisecond, limit: 40 * time.Millisecond, stop: time.Second},
		func(server *http.Server) { server.WriteTimeout = writeTimeout })
	_, stream := s.open(t)
	start := time.Now()
	for time.Since(start) < 3*writeTimeout {
		if lines := readBlock(t, stream); !reflect.DeepEqual(lines, []string{":"}) {
			t.Fatalf("block = %q, want a comment", lines)
		}
	}
	readPut(t, s.hub, "t", "r", state.SetCounter{})
	if event := readEvent(t, stream); event["kind"] != "register" {
		t.Errorf("event = %v", event)
	}
}

func smallWriteBuffer(conn net.Conn, connState http.ConnState) {
	if tcp, ok := conn.(*net.TCPConn); ok && connState == http.StateNew {
		_ = tcp.SetWriteBuffer(4096)
	}
}

// openStalled opens a stream, waits for the reply to start, then reads no more.
func openStalled(t *testing.T, s *readServer) {
	t.Helper()
	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.(*net.TCPConn).SetReadBuffer(4096); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET /api/stream HTTP/1.1\r\nHost: stiggle\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}

func TestStreamReaderThatStops(t *testing.T) {
	t.Parallel()
	// Small socket buffers make the server's write block soon.
	s := newReadServer(t, streamTiming{beat: time.Hour, limit: 200 * time.Millisecond, stop: time.Second}, func(server *http.Server) {
		server.ConnState = smallWriteBuffer
	})
	openStalled(t, s)

	// Much data, but fewer events than the Hub buffers: the Hub does not drop
	// the subscription, so only the write limit can end the handler.
	large := state.SetText{Value: strings.Repeat("\U0001F600", state.MaxValueText)}
	start := time.Now()
	for i := range 900 {
		readPut(t, s.hub, fmt.Sprintf("t%d", i/state.MaxRegisters), fmt.Sprintf("r%d", i), large)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the updates took %v", took)
	}
	s.waitForEnd(t)
}

func TestStreamEndsWhenTheClientGoes(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamTiming{beat: time.Hour, limit: time.Second, stop: time.Second}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.request(ctx, t, http.MethodGet, "/api/stream")
	cancel()
	s.waitForEnd(t)
}

func TestStreamEndsWhenTheHubCloses(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamTiming{beat: time.Hour, limit: time.Second, stop: time.Second}, nil)
	_, stream := s.open(t)
	readPut(t, s.hub, "t", "r", state.SetCounter{})
	s.hub.Close()
	rest, err := io.ReadAll(stream)
	if err != nil || !strings.Contains(string(rest), "event: register\n") {
		t.Errorf("rest = %q, err = %v", rest, err)
	}
	s.waitForEnd(t)

	response, body := s.get(t, "/api/stream")
	readHeaders(t, response, http.StatusServiceUnavailable, "application/json")
	if reply := readObject(t, body); reply["ok"] != false || reply["error"] != hub.ErrClosed.Error() {
		t.Errorf("reply = %q", body)
	}
}

func TestStreamHeadEnds(t *testing.T) {
	t.Parallel()
	s := newReadServer(t, streamDefaults, nil)
	response := s.request(t.Context(), t, http.MethodHead, "/api/stream")
	readHeaders(t, response, http.StatusOK, "text/event-stream")
	s.waitForEnd(t)
}

// pipeListener gives one connection that has no buffers.
type pipeListener struct{ conns chan net.Conn }

func (l pipeListener) Accept() (net.Conn, error) {
	conn, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return conn, nil
}
func (pipeListener) Close() error   { return nil }
func (pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// A reader that stopped reading must not hold the stop of the server for the
// full write limit.
func TestStoppedReaderEndsSoonWhenTheRequestEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := hub.New(time.Minute)
	defer h.Close()
	ended := make(chan struct{})
	server := &http.Server{
		ReadHeaderTimeout: time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(ended)
			streamEvents(w, r, h, streamTiming{beat: time.Hour, limit: time.Hour, stop: time.Millisecond})
		}),
	}
	client, conn := net.Pipe()
	listener := pipeListener{make(chan net.Conn, 1)}
	listener.conns <- conn
	go func() { _ = server.Serve(listener) }()
	defer func() {
		close(listener.conns)
		_ = client.Close()
		_ = server.Close()
	}()

	if _, err := io.WriteString(client, "GET /api/stream HTTP/1.1\r\nHost: stiggle\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	var got []byte
	readUntil := func(end string) {
		for one := make([]byte, 1); !strings.HasSuffix(string(got), end); got = append(got, one...) {
			if _, err := client.Read(one); err != nil {
				t.Fatal(err)
			}
		}
	}
	readUntil(":\n\n")
	readPut(t, h, "t", "r", state.SetCounter{})
	readUntil("event") // The write of the event is now in progress and waits.
	cancel()
	select {
	case <-ended:
	case <-time.After(readPatience):
		t.Fatal("the stream handler did not end")
	}
}
