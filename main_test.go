package main

import (
	"os"
	"os/exec"
	"testing"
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
