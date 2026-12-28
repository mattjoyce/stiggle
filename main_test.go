package main

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const runMainEnv = "STIGGLE_TEST_RUN_MAIN"

// TestMain lets a test start this test binary as the real program. A closed
// pipe kills a process through a signal, which an in-process test cannot see.
func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) != "" {
		main()
	}
	os.Exit(m.Run())
}

func TestClosedOutputDoesNotStopTheWriter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"client command", []string{"progress", "files", "1/2"}},
		{"unknown command", []string{"unknown"}},
		{"help", []string{"-h"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = writer.Close() }()
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], tc.args...)
			// Port 1 has no server. A test must not write to the server of a user.
			cmd.Env = append(os.Environ(), runMainEnv+"=1", "STIGGLE_URL=http://127.0.0.1:1")
			cmd.Stdout, cmd.Stderr = writer, writer
			if err := cmd.Run(); err != nil {
				t.Errorf("stiggle %q with closed output: %v, want exit code 0", tc.args, err)
			}
		})
	}
}

// A killed server loses a maximum of about 2 seconds and starts again.
func TestKilledServer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	serve := func() (address string, kill func()) {
		cmd := exec.Command(os.Args[0], "serve", "--addr", "127.0.0.1:0")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), runMainEnv+"=1")
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		kill = sync.OnceFunc(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		t.Cleanup(kill)
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			t.Fatalf("the server did not start: %v", err)
		}
		return regexp.MustCompile(`http://[0-9.:]*[0-9]`).FindString(line), kill
	}
	request := func(method, url, body string) string {
		request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		reply, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(reply)
	}
	address, kill := serve()
	request("PUT", address+"/api/tabs/t/reg/files", `{"type": "progress", "value": 41, "source": "s"}`)
	time.Sleep(3 * time.Second) // A real process has a real clock.
	kill()
	for range 2 { // The second start is after a kill with no change.
		address, kill = serve()
		if state := request("GET", address+"/api/state", ""); !strings.Contains(state, `"value":41`) {
			t.Errorf("after the kill, the state is %s", state)
		}
		kill()
	}
}
