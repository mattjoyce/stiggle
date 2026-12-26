package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mattjoyce/stiggle/internal/cli"
)

const usage = `Usage:
  stiggle progress  <name> <value>[/<total>]
  stiggle counter   <name> inc [<n>]
  stiggle counter   <name> set <n>
  stiggle status    <name> <state> [<text>]
  stiggle timer     <name> start|stop|reset
  stiggle countdown <name> <duration or time>
  stiggle text      <name> <value>
  stiggle log       <text>
  stiggle end
  stiggle rm        <name>
  stiggle use       <tab>
  stiggle tabs
  stiggle pipe
  stiggle serve
`

func TestHelp(t *testing.T) {
	t.Parallel()
	checkRun(t, []string{"-h"}, 0, usage, "")
}

func TestNoArguments(t *testing.T) {
	t.Parallel()
	checkRun(t, nil, 0, "", usage)
}

func TestStubs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		card string
		code int
	}{
		{name: "progress", card: "R2.2"},
		{name: "counter", card: "R2.2"},
		{name: "status", card: "R2.2"},
		{name: "timer", card: "R5.1"},
		{name: "countdown", card: "R5.1"},
		{name: "text", card: "R2.2"},
		{name: "log", card: "R2.2"},
		{name: "end", card: "R2.2"},
		{name: "rm", card: "R2.2"},
		{name: "use", card: "R2.1"},
		{name: "tabs", card: "R2.2"},
		{name: "pipe", card: "R2.4"},
		{name: "serve", card: "R1.5", code: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := "stiggle: " + tc.name + " not built yet. See card " + tc.card + ".\n"
			checkRun(t, []string{tc.name}, tc.code, "", message)
			checkRun(t, []string{tc.name, "--strict"}, 1, "", message)
		})
	}
}

func TestUnknownCommand(t *testing.T) {
	t.Parallel()
	const warning = "stiggle: warning: unknown command \"unknown\". Run 'stiggle -h' for usage.\n"
	checkRun(t, []string{"unknown"}, 0, "", warning)
	checkRun(t, []string{"--strict", "unknown"}, 1, "", warning)

	// A long argument is cut, so that the warning cannot fill an unread pipe.
	cut := "stiggle: warning: unknown command \"" + strings.Repeat("x", 64) + "\". Run 'stiggle -h' for usage.\n"
	checkRun(t, []string{strings.Repeat("x", 200_000)}, 0, "", cut)
}

func TestStrictPlacement(t *testing.T) {
	t.Parallel()
	const message = "stiggle: log not built yet. See card R2.2.\n"
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"before command", []string{"--strict", "log", "message"}, 1},
		{"after argument", []string{"log", "message", "--strict"}, 1},
		{"before separator", []string{"log", "--strict", "--", "message"}, 1},
		{"after separator", []string{"log", "--", "--strict"}, 0},
		{"separator before command", []string{"--", "log", "--strict"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkRun(t, tc.args, tc.code, "", message)
		})
	}
}

func checkRun(t *testing.T, args []string, wantCode int, wantStdout, wantStderr string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := cli.Run(args, nil, &stdout, &stderr); code != wantCode {
		t.Errorf("Run(%q) exit code = %d, want %d", args, code, wantCode)
	}
	if got := stdout.String(); got != wantStdout {
		t.Errorf("Run(%q) stdout = %q, want %q", args, got, wantStdout)
	}
	if got := stderr.String(); got != wantStderr {
		t.Errorf("Run(%q) stderr = %q, want %q", args, got, wantStderr)
	}
}
