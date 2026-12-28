package serve_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/serve"
	"github.com/mattjoyce/stiggle/internal/settings"
)

func noEnv(string) (string, bool) { return "", false }

// start runs the server on a free port and gives its address. stop ends it
// and gives the error of Run.
func start(t *testing.T, args ...string) (address string, stop func() error) {
	t.Helper()
	return startIn(t, t.TempDir(), args...)
}

func startIn(t *testing.T, workDir string, args ...string) (address string, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	reader, writer := io.Pipe()
	result := make(chan error, 1)
	go func() {
		err := serve.Run(ctx, append([]string{"--addr", "127.0.0.1:0"}, args...), noEnv, workDir, writer)
		_ = writer.Close()
		result <- err
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		cancel()
		t.Fatalf("the server did not start: %v", <-result)
	}
	address = regexp.MustCompile(`http://[0-9.:]*[0-9]`).FindString(line)
	stop = func() error {
		cancel()
		select {
		case err := <-result:
			return err
		case <-time.After(3 * time.Second):
			return errors.New("the server did not stop in 3 seconds")
		}
	}
	return address, stop
}

func send(t *testing.T, method, url, body string, header http.Header) (int, map[string]any) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range header {
		request.Header[key] = values
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var reply map[string]any
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		t.Fatalf("%s %s: reply is not a JSON object: %v", method, url, err)
	}
	return response.StatusCode, reply
}

// Acceptance test T16, the examples of SPEC.md section 8.1, and --stale.
func TestServeAnswers(t *testing.T) {
	t.Parallel()
	address, stop := start(t, "--stale", "90s")
	for _, example := range [][3]string{
		{"PUT", "/api/tabs/anam.ingest/reg/files", `{"type": "progress", "value": 40, "total": 200, "source": "ingest-agent"}`},
		{"PUT", "/api/tabs/anam.ingest/reg/state", `{"type": "status", "state": "blocked", "text": "Schema decision necessary", "source": "ingest-agent"}`},
		{"POST", "/api/tabs/anam.ingest/log", `{"text": "Parsed batch 4", "source": "ingest-agent"}`},
		{"POST", "/api/tabs/anam.ingest/end", `{"source": "ingest-agent"}`},
	} {
		code, reply := send(t, example[0], address+example[1], example[2], nil)
		warnings, _ := reply["warnings"].([]any)
		if code != http.StatusOK || reply["ok"] != true || len(warnings) != 0 {
			t.Errorf("%s %s = %d %v, want 200 with no warnings", example[0], example[1], code, reply)
		}
	}
	_, state := send(t, "GET", address+"/api/state", "", nil)
	if state["stale_seconds"] != 90.0 {
		t.Errorf("stale_seconds = %v, want 90", state["stale_seconds"])
	}
	if tabs, _ := state["tabs"].([]any); len(tabs) != 1 {
		t.Errorf("tabs = %v, want one tab", state["tabs"])
	}
	if err := stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
}

// Acceptance test T7. The stop comes at once, so the changes were not stored
// before it, and some wait for their event.
func TestDataStaysAfterARestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	address, stop := startIn(t, dir)
	for i := range 6 {
		for _, name := range []string{"zeta", "alpha", "middle"} {
			send(t, "PUT", address+"/api/tabs/a.b/reg/"+name, fmt.Sprintf(`{"type": "progress", "value": %d, "source": "s"}`, i), nil)
		}
		send(t, "POST", address+"/api/tabs/a.b/log", fmt.Sprintf(`{"text": "line %d", "source": "s"}`, i), nil)
	}
	send(t, "POST", address+"/api/tabs/a.b/end", `{"source": "s"}`, nil)
	tabs := func() any {
		_, reply := send(t, "GET", address+"/api/state", "", nil)
		tab := reply["tabs"].([]any)[0].(map[string]any)
		for _, r := range tab["registers"].([]any) {
			delete(r.(map[string]any), "samples") // They are not stored.
		}
		return reply["tabs"]
	}
	before := tabs()
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	address, stop = startIn(t, dir)
	defer func() { _ = stop() }()
	if after := tabs(); !reflect.DeepEqual(after, before) {
		t.Errorf("after the restart: %v\nbefore: %v", after, before)
	}
}

// The page and the API share one address. A writer with an incorrect path still
// gets a reply that it can understand.
func TestPageAndAPI(t *testing.T) {
	t.Parallel()
	address, stop := start(t)
	defer func() { _ = stop() }()
	for _, tc := range []struct {
		method, path string
		code         int
		contentType  string
	}{
		{"GET", "/", 200, "text/html; charset=utf-8"},
		{"HEAD", "/", 200, "text/html; charset=utf-8"},
		{"GET", "/nothing", 404, "text/plain; charset=utf-8"},
		{"GET", "/api/tabs", 200, "application/json"},
		{"GET", "/api", 404, "application/json"},
		{"GET", "/api/nothing", 404, "application/json"},
		{"PUT", "/tabs/a/reg/b", 404, "application/json"},
		{"POST", "/", 404, "application/json"},
	} {
		request, err := http.NewRequestWithContext(t.Context(), tc.method, address+tc.path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if got := response.Header.Get("Content-Type"); response.StatusCode != tc.code || got != tc.contentType {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.path, response.StatusCode, got, tc.code, tc.contentType)
		}
	}
}

func TestOpenStreamDoesNotHoldTheStop(t *testing.T) {
	t.Parallel()
	address, stop := start(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+"/api/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := stop(); err != nil {
		t.Errorf("stop with an open stream: %v", err)
	}
	if _, err := io.ReadAll(response.Body); err != nil {
		t.Errorf("the stream did not end cleanly: %v", err)
	}
}

// Another web site must not write through the user's browser. The page of
// Stiggle, and programs, can write.
func TestOnlyOwnPageCanWrite(t *testing.T) {
	t.Parallel()
	address, stop := start(t)
	defer func() { _ = stop() }()
	for origin, want := range map[string]int{
		"http://other.example": http.StatusForbidden,
		address:                http.StatusOK,
		"":                     http.StatusOK,
	} {
		header := http.Header{}
		if origin != "" {
			header.Set("Origin", origin)
		}
		code, reply := send(t, "POST", address+"/api/tabs/t/log", `{"text": "x", "source": "s"}`, header)
		if code != want || reply["ok"] != (want == http.StatusOK) {
			t.Errorf("write with origin %q = %d %v, want %d", origin, code, reply, want)
		}
	}
}

func TestStartFailures(t *testing.T) {
	t.Parallel()
	address, stop := start(t)
	defer func() { _ = stop() }()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stiggle.yaml"), []byte("stale: 1m\ncolour: blue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	used := t.TempDir()
	_, stopUsed := startIn(t, used)
	defer func() { _ = stopUsed() }()
	for _, tc := range []struct {
		name, workDir string
		args          []string
		want          []string
	}{
		{"T17 unknown key", dir, nil, []string{"stiggle.yaml:2:", "colour"}},
		{"missing file", t.TempDir(), []string{"--config", "missing.yaml"}, []string{"missing.yaml"}},
		{"address in use", t.TempDir(), []string{"--addr", strings.TrimPrefix(address, "http://")}, []string{"cannot listen", "--addr"}},
		{"database in use", used, []string{"--addr", "127.0.0.1:0"}, []string{"stiggle.db", "a different program uses it", "--db"}},
	} {
		err := serve.Run(t.Context(), tc.args, noEnv, tc.workDir, io.Discard)
		if err == nil {
			t.Errorf("%s: the server started", tc.name)
			continue
		}
		for _, part := range tc.want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: error %q does not contain %q", tc.name, err, part)
			}
		}
	}
	if err := serve.Run(t.Context(), []string{"--help"}, noEnv, dir, io.Discard); !errors.Is(err, settings.ErrHelp) {
		t.Errorf("--help gave %v, want ErrHelp", err)
	}
}

type stuck struct{ release chan struct{} }

func (s stuck) Write(p []byte) (int, error) { <-s.release; return len(p), nil }

// Nobody reads the output: the server must still serve and stop.
func TestOutputNotRead(t *testing.T) {
	t.Parallel()
	free, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	if err := free.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := stuck{make(chan struct{})}
	defer close(out.release)
	result := make(chan error, 1)
	workDir := t.TempDir()
	go func() { result <- serve.Run(ctx, []string{"--addr", address}, noEnv, workDir, out) }()

	deadline := time.Now().Add(3 * time.Second)
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/api/tabs", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			_ = response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server does not answer: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("the server did not stop")
	}
}
