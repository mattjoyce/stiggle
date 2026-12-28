package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mattjoyce/stiggle/internal/every"
	"github.com/mattjoyce/stiggle/internal/serve"
	"github.com/mattjoyce/stiggle/internal/settings"
	"github.com/mattjoyce/stiggle/internal/tempstate"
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
  stiggle use       [<tab>]
  stiggle tabs
  stiggle pipe
  stiggle hook      (reads a Claude Code hook event from stdin)
  stiggle serve
  stiggle version

States: idle, running, ok, warn, error, blocked.
Countdowns: a positive duration (90s, 5m, 1h30m), an RFC 3339 time,
or the next local clock time (14:30).

Options for the update commands:
  --tab <tab>         default: STIGGLE_TAB, a .stiggle file, the directory name
  --source <name>     default: STIGGLE_SOURCE, the computer and the project
  --size <size>
  --level <level>     info, warn or error, for log
  --every <duration>  for progress and counter set: send less often
  --strict            exit code 1 on a failure, for tests

Put -- before text from a variable: stiggle log -- "$MESSAGE"
STIGGLE_URL is the address of the server. Default: http://localhost:8470
`

// Run handles command-line arguments and returns the exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	at := commandIndex(args)
	if at >= 0 && args[at] == "serve" && !fromWriter(args[:at]) {
		return runServe(slices.Concat(args[:at], args[at+1:]), stdout, stderr)
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		tell(stdout, version()+"\n")
		return 0
	}
	// A supervisor must not read a mistake in an option before serve as success.
	// With a different first word, this can be the script of a writer.
	options, _ := cutText(args)
	if len(options) > 0 && strings.HasPrefix(options[0], "-") && (at < 0 || !known(args[at])) && asksForServer(options) {
		// This can still be a writer.
		tell(stderr, fmt.Sprintf("stiggle: unknown word %.64q before serve. Run 'stiggle -h' for usage.\n", args[0]))
		return 1
	}
	return runClient(args, at, process{
		stdin: stdin, stdout: stdout, stderr: stderr,
		lookupEnv: os.LookupEnv, workDir: workDir, hostname: os.Hostname,
		every: every.Dir(), hookDir: tempstate.Dir("stiggle-hook"), now: time.Now,
	})
}

// tell writes a last message. Perhaps nobody reads it, and the program must end
// also then.
func tell(out io.Writer, message string) {
	written := make(chan struct{})
	go func() {
		defer close(written)
		_, _ = io.WriteString(out, message)
	}()
	select {
	case <-written:
	case <-time.After(patience):
	}
}

// version is what Go recorded when it built the program: the release, or the
// commit for a program that is not from a release.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "unknown"
	}
	return info.Main.Version
}

// wantsHelp finds -h as the first word or directly after the command. In all
// other places it can be the text of a writer.
func wantsHelp(args []string, at int) bool {
	isHelp := func(i int) bool { return i < len(args) && (args[i] == "-h" || args[i] == "--help") }
	return isHelp(0) || (at >= 0 && isHelp(at+1)) || (at == 0 && args[0] == "help" && len(args) == 1)
}

func known(name string) bool {
	switch name {
	case "progress", "counter", "status", "timer", "countdown", "text", "log", "end", "rm", "use", "tabs", "pipe", "hook":
		return true
	}
	return false
}

// commandIndex finds the command, or gives -1. An option can be before the
// command, so the value of an option is not a command.
func commandIndex(args []string) int {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || arg == "-h" {
			return -1
		}
		if !strings.HasPrefix(arg, "-") {
			return i
		}
		// The next option is not a value. The parser has the same rule.
		if takesValue(arg) && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			i++
		}
	}
	return -1
}

// asksForServer finds the word serve in a command with a mistake.
func asksForServer(options []string) bool {
	i := slices.Index(options, "serve")
	return i >= 0 && !fromWriter(options[:i])
}

// fromWriter is true if there is an option that serve does not have. The word
// serve after it is then text or a name, perhaps because a variable was empty.
func fromWriter(before []string) bool {
	return slices.ContainsFunc(before, func(word string) bool {
		option, _, _ := strings.Cut(word, "=")
		return option == "--strict" || clientOption(option)
	})
}

func clientOption(option string) bool {
	switch option {
	case "--tab", "--source", "--size", "--level", "--every":
		return true
	}
	return false
}

func takesValue(option string) bool {
	switch strings.TrimPrefix(strings.TrimPrefix(option, "-"), "-") {
	case "config", "addr", "db", "stale":
		return true
	}
	return clientOption(option)
}

// runServe runs the server until the user or a supervisor stops it. The rule
// that a client command ends with 0 is not for the server.
func runServe(args []string, stdout, stderr io.Writer) int {
	workDir, err := os.Getwd()
	if err != nil {
		tell(stderr, fmt.Sprintf("stiggle: serve: cannot find the work directory: %v\n", err))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // A second signal stops the program at once.

	err = serve.Run(ctx, args, os.LookupEnv, workDir, stdout)
	if errors.Is(err, settings.ErrHelp) {
		tell(stdout, serve.Usage)
		return 0
	}
	if err != nil {
		tell(stderr, fmt.Sprintf("stiggle: serve: %v\n", err))
		return 1
	}
	return 0
}
