package cli

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/serve"
	"github.com/mattjoyce/stiggle/internal/state"
)

func TestHelp(t *testing.T) {
	t.Parallel()
	checkRun(t, []string{"-h"}, 0, usage, "")
	checkRun(t, []string{"--help"}, 0, usage, "")
	checkRun(t, []string{"help"}, 0, usage, "")
	checkRun(t, []string{"log", "-h"}, 0, usage, "")
	checkRun(t, []string{"pipe", "--help"}, 0, usage, "")
	checkRun(t, []string{"serve", "-h"}, 0, serve.Usage, "")
	checkRun(t, nil, 0, "", usage)
}

func TestVersion(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"version", "--version"} {
		var stdout, stderr bytes.Buffer
		if code := Run([]string{word}, nil, &stdout, &stderr); code != 0 || strings.TrimSpace(stdout.String()) == "" || stderr.Len() != 0 {
			t.Errorf("%s: %d, stdout %q, stderr %q", word, code, stdout.String(), stderr.String())
		}
	}
}

// These must end with 1: a supervisor reads 0 as a correct stop.
func TestServeMistakes(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"serve", "--unknown"},
		{"serve", "extra"},
		{"serve", "--addr", "not-an-address"},
		{"--addr", "not-an-address", "serve"},
		{"--addr=not-an-address", "serve"},
		{"--config", "missing.yaml", "serve"},
		{"--adr", "127.0.0.1:0", "serve"},
		{"--addr", "serve"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(args, nil, &stdout, &stderr); code != 1 || stderr.Len() == 0 {
			t.Errorf("Run(%q) = %d, stderr %q, want 1 and a message", args, code, stderr.String())
		}
	}
}

// Nobody reads the output. The program must still end.
func TestOutputNotRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want int
	}{{[]string{"serve", "extra"}, 1}, {[]string{"version"}, 0}, {[]string{"serve", "-h"}, 0}} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			reader, writer := io.Pipe()
			defer func() { _ = reader.Close() }()
			code := make(chan int, 1)
			go func() { code <- Run(tc.args, nil, writer, writer) }()
			select {
			case got := <-code:
				if got != tc.want {
					t.Errorf("code %d, want %d", got, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Error("the program did not end")
			}
		})
	}
}

func checkRun(t *testing.T, args []string, wantCode int, wantStdout, wantStderr string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := Run(args, nil, &stdout, &stderr); code != wantCode || stdout.String() != wantStdout || stderr.String() != wantStderr {
		t.Errorf("Run(%q) = %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
	}
}

// writer is a script in one directory, with the server that it uses.
type writer struct {
	t   *testing.T
	hub *hub.Hub
	dir string
	env map[string]string
	now time.Time
	tmp string
}

func newWriter(t *testing.T) *writer {
	t.Helper()
	h := hub.New(10 * time.Minute)
	server := httptest.NewServer(api.New(h))
	t.Cleanup(server.Close)
	dir := filepath.Join(t.TempDir(), "My_Project")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return &writer{
		t: t, hub: h, dir: dir, env: map[string]string{"STIGGLE_URL": server.URL},
		now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), tmp: filepath.Join(t.TempDir(), "every"),
	}
}

func (w *writer) process(input string, stdout, stderr io.Writer) process {
	return process{
		stdin: strings.NewReader(input), stdout: stdout, stderr: stderr,
		lookupEnv: func(key string) (string, bool) { v, found := w.env[key]; return v, found },
		workDir:   func() (string, error) { return w.dir, nil },
		hostname:  func() (string, error) { return "box.example", nil },
		every:     w.tmp,
		hookDir:   filepath.Join(filepath.Dir(w.tmp), "hook"),
		now:       func() time.Time { return w.now },
	}
}

// run does one command and gives the exit code and all output.
func (w *writer) run(input string, args ...string) (int, string) {
	w.t.Helper()
	var out bytes.Buffer
	code := runClient(args, commandIndex(args), w.process(input, &out, &out))
	return code, out.String()
}

// ok does commands that must have no output and exit code 0 with --strict.
func (w *writer) ok(args ...string) {
	w.t.Helper()
	if code, out := w.run("", append([]string{"--strict"}, args...)...); code != 0 || out != "" {
		w.t.Errorf("%q = %d, %q", args, code, out)
	}
}

func (w *writer) tab(name string) state.Tab {
	w.t.Helper()
	for _, tab := range w.hub.Snapshot().Tabs {
		if tab.Name == name {
			return tab
		}
	}
	w.t.Fatalf("no tab %q in %+v", name, w.hub.Snapshot().Tabs)
	return state.Tab{}
}

func (w *writer) value(tab, register string) state.Value {
	w.t.Helper()
	for _, r := range w.tab(tab).Registers {
		if r.Name == register {
			return r.Value
		}
	}
	w.t.Fatalf("no register %q", register)
	return nil
}
