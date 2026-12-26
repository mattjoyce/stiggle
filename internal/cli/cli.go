package cli

import (
	"fmt"
	"io"
	"slices"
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
	{"serve", "R1.5", nil},
}

// Run handles command-line arguments and returns the exit code.
func Run(args []string, _ io.Reader, stdout, stderr io.Writer) int {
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
		if strict || arg == "serve" {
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
