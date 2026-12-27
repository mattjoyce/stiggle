package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/mattjoyce/stiggle/internal/serve"
	"github.com/mattjoyce/stiggle/internal/settings"
)

type command struct {
	name      string
	card      string
	arguments []string
}

var commands = [...]command{
	{"progress", "R2.2", []string{"<name> <value>[/<total>]"}},
	{"counter", "R2.2", []string{"<name> inc [<n>]", "<name> set <n>"}},
	{"status", "R2.2", []string{"<name> <state> [<text>]"}},
	{"timer", "R5.1", []string{"<name> start|stop|reset"}},
	{"countdown", "R5.1", []string{"<name> <duration or time>"}},
	{"text", "R2.2", []string{"<name> <value>"}},
	{"log", "R2.2", []string{"<text>"}},
	{"end", "R2.2", nil},
	{"rm", "R2.2", []string{"<name>"}},
	{"use", "R2.1", []string{"<tab>"}},
	{"tabs", "R2.2", nil},
	{"pipe", "R2.4", nil},
	{"serve", "", nil},
}

// Run handles command-line arguments and returns the exit code.
func Run(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if serveArgs, ok := serveArguments(args); ok {
		return runServe(serveArgs, stdout, stderr)
	}

	optionEnd := slices.Index(args, "--")
	if optionEnd == -1 {
		optionEnd = len(args)
	}
	strict := slices.Contains(args[:optionEnd], "--strict")

	for i, arg := range args {
		if i == optionEnd || (i < optionEnd && arg == "--strict") {
			continue
		}
		if i < optionEnd && arg == "-h" {
			writeUsage(stdout)
			return 0
		}

		writeCommandMessage(stderr, arg)
		// A supervisor must not read a mistake before serve as success.
		if strict || (!known(arg) && slices.Contains(args[:optionEnd], "serve")) {
			return 1
		}
		return 0
	}

	writeUsage(stderr)
	if strict {
		return 1
	}
	return 0
}

// serveArguments says if the command is serve, and gives its arguments. An
// option can be before the command, so a value of an option is not a command.
func serveArguments(args []string) ([]string, bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || arg == "-h" {
			return nil, false
		}
		if !strings.HasPrefix(arg, "-") {
			return slices.Concat(args[:i], args[i+1:]), arg == "serve"
		}
		if takesValue(arg) {
			i++
		}
	}
	return nil, false
}

func takesValue(option string) bool {
	switch strings.TrimPrefix(strings.TrimPrefix(option, "-"), "-") {
	case "config", "addr", "db", "stale", "tab", "source", "size", "level", "every":
		return true
	}
	return false
}

// runServe runs the server until the user or a supervisor stops it. The rule
// that a client command ends with 0 is not for the server.
func runServe(args []string, stdout, stderr io.Writer) int {
	workDir, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stiggle: serve: cannot find the work directory: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // A second signal stops the program at once.

	err = serve.Run(ctx, args, os.LookupEnv, workDir, stdout)
	if errors.Is(err, settings.ErrHelp) {
		_, _ = io.WriteString(stdout, serve.Usage)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stiggle: serve: %v\n", err)
		return 1
	}
	return 0
}

func known(name string) bool {
	return slices.ContainsFunc(commands[:], func(c command) bool { return c.name == name })
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	for _, cmd := range commands {
		if len(cmd.arguments) == 0 {
			_, _ = fmt.Fprintf(w, "  stiggle %s\n", cmd.name)
		}
		for _, args := range cmd.arguments {
			_, _ = fmt.Fprintf(w, "  stiggle %-9s %s\n", cmd.name, args)
		}
	}
}

func writeCommandMessage(w io.Writer, name string) {
	for _, cmd := range commands {
		if cmd.name == name {
			_, _ = fmt.Fprintf(w, "stiggle: %s not built yet. See card %s.\n", name, cmd.card)
			return
		}
	}
	_, _ = fmt.Fprintf(w, "stiggle: warning: unknown command %.64q. Run 'stiggle -h' for usage.\n", name)
}
