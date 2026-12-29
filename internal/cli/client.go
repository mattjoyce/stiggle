package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/mattjoyce/stiggle/internal/client"
	"github.com/mattjoyce/stiggle/internal/every"
	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
	"github.com/mattjoyce/stiggle/internal/where"
)

// patience is the maximum time for one command. The request has its own limit
// of 1 second. This is for all else that can hold a writer: a work directory on
// a network drive that does not answer, or a standard error stream that nobody
// reads.
const patience = 1500 * time.Millisecond

// process is what a client command uses of the process that it runs in.
type process struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	lookupEnv      func(string) (string, bool)
	workDir        func() (string, error)
	hostname       func() (string, error)
	every          string // the directory for --every
	hookDir        string // the directory for Claude Code waits
	now            func() time.Time
}

// runClient does one client command. The exit code is 0 unless the writer asks
// for --strict, because a script can stop on a different code.
func runClient(args []string, at int, p process) int {
	// The HTTP library writes there when a different program uses the port.
	log.SetOutput(io.Discard)

	verb := ""
	if at >= 0 {
		verb = args[at]
	}
	if verb == "hook" {
		if len(args) == 1 {
			p.runHook()
		}
		return 0
	}
	if verb == "pipe" && !wantsHelp(args, at) {
		return exitCode(args, runPipe(slices.Concat(args[:at], args[at+1:]), p))
	}
	done := make(chan bool, 1)
	go func() {
		ok := false
		defer func() {
			// A fault in Stiggle must not stop the script of a writer.
			if fault := recover(); fault != nil {
				p.warn(fmt.Sprintf("internal error: %.200v", fault))
			}
			done <- ok
		}()
		switch {
		case wantsHelp(args, at):
			_, _ = io.WriteString(p.stdout, usage)
			ok = true
		case len(args) == 0:
			_, _ = io.WriteString(p.stderr, usage)
			ok = true
		case verb == "use":
			ok = p.use(slices.Concat(args[:at], args[at+1:]))
		case verb == "tabs":
			ok = p.tabs(slices.Concat(args[:at], args[at+1:]))
		default:
			ok = p.update(args)
		}
	}()
	select {
	case ok := <-done:
		return exitCode(args, ok)
	case <-time.After(patience):
		return exitCode(args, false)
	}
}

func exitCode(args []string, ok bool) int {
	options, _ := cutText(args)
	if !ok && slices.Contains(options, "--strict") {
		return 1
	}
	return 0
}

func (p process) warn(messages ...string) {
	for _, message := range messages {
		_, _ = fmt.Fprintf(p.stderr, "stiggle: %s\n", message)
	}
}

func (p process) find(tab, source string) (where.Place, []string) {
	in := where.Input{LookupEnv: p.lookupEnv, Hostname: p.hostname, Tab: tab, Source: source}
	if place, all := where.Given(in); all {
		return place, nil // The work directory can be on a drive that does not answer.
	}
	if dir, err := p.workDir(); err == nil {
		in.WorkDir = dir // Without it, Find gives names that do not need it.
	}
	return where.Find(in)
}

// update sends one update. It gives false on a failure.
func (p process) update(args []string) bool {
	cmd, warnings, err := update.Parse(p.now(), args)
	p.warn(warnings...)
	if err != nil {
		p.warn(err.Error())
		return false
	}
	server, err := where.Server(p.lookupEnv)
	if err != nil {
		p.warn(err.Error())
		return false
	}
	place, warnings := p.find(cmd.Tab, cmd.Source)
	p.warn(warnings...)
	cmd.Tab, cmd.Source = place.Tab, place.Source

	if cmd.Every > 0 && !complete(cmd) {
		send, err := every.Allow(p.every, strings.TrimRight(server.Redacted(), "/")+"\x00"+registerKey(cmd), cmd.Every, p.now())
		if err != nil {
			p.warn(err.Error())
		}
		if !send {
			return true
		}
	}
	warnings, err = client.New(server, client.Limit).Send(context.Background(), cmd)
	p.warn(warnings...)
	if err != nil {
		p.warn(err.Error())
		return false
	}
	return true
}

// complete is true for the update that shows that the work is done. --every
// must not skip it.
func complete(cmd update.Command) bool {
	total := 100.0
	if cmd.Total != nil {
		total = *cmd.Total
	}
	return cmd.Verb == update.Progress && cmd.Value >= total
}

// registerKey is the same for all spellings of one register.
func registerKey(cmd update.Command) string {
	tab, _, err := name.Tab(cmd.Tab)
	if err != nil {
		tab = cmd.Tab
	}
	register, _, err := name.Register(cmd.Name)
	if err != nil {
		register = cmd.Name
	}
	return tab + "\x00" + register
}

// workDir gives the work directory. The path can be of a new directory with the
// name of the old one, which was removed. It then belongs to a different
// writer, so it is an error.
func workDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	byName, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	here, err := os.Stat(".")
	if err != nil {
		return "", err
	}
	if !os.SameFile(byName, here) {
		return "", errors.New("the work directory was removed")
	}
	return dir, nil
}

func (p process) use(args []string) bool {
	options, _ := cutText(args)
	words := positional(args)
	isOption := func(arg string) bool { return strings.HasPrefix(arg, "-") && arg != "--strict" }
	if len(words) == 0 && !slices.ContainsFunc(options, isOption) {
		return p.showTab()
	}
	if len(words) != 1 || slices.ContainsFunc(options, isOption) {
		p.warn("use needs one tab name. Example: stiggle use anam.ingest")
		return false
	}
	dir, err := p.workDir()
	if err != nil {
		p.warn("use cannot find the work directory. Go to a directory that exists")
		return false
	}
	saved, warnings, err := where.Use(dir, words[0])
	p.warn(warnings...)
	if err != nil {
		p.warn(err.Error())
		return false
	}
	if tab, _ := p.lookupEnv("STIGGLE_TAB"); strings.TrimSpace(tab) != "" {
		p.warn(fmt.Sprintf("STIGGLE_TAB is set to %.64q and has priority over the .stiggle file", tab))
	}
	_, _ = fmt.Fprintf(p.stdout, "Updates from this directory go to tab %s.\n", saved)
	return true
}

// showTab tells which tab and source the work directory has, and changes
// nothing. An agent uses it to decide if it must ask the user, and if hooks
// report for it.
func (p process) showTab() bool {
	in := where.Input{LookupEnv: p.lookupEnv, Hostname: p.hostname}
	if dir, err := p.workDir(); err == nil {
		in.WorkDir = dir
	}
	place, chosen, warnings := where.FindWithChoice(in)
	p.warn(warnings...)
	switch fromEnv, _ := p.lookupEnv("STIGGLE_TAB"); {
	case strings.TrimSpace(fromEnv) != "":
		_, _ = fmt.Fprintf(p.stdout, "Tab %s is chosen by STIGGLE_TAB.\n", place.Tab)
	case chosen:
		_, _ = fmt.Fprintf(p.stdout, "Tab %s is chosen for this directory by a .stiggle file.\n", place.Tab)
	default:
		_, _ = fmt.Fprintf(p.stdout, "No tab is chosen for this directory. Updates go to tab %s. To choose one: stiggle use <tab>\n", place.Tab)
	}
	_, _ = fmt.Fprintf(p.stdout, "The source is %s.\n", place.Source)
	return true
}

func (p process) tabs(args []string) bool {
	if words := positional(args); len(words) != 0 {
		p.warn(fmt.Sprintf("tabs ignored %.64q. It has no arguments", words[0]))
	}
	server, err := where.Server(p.lookupEnv)
	if err != nil {
		p.warn(err.Error())
		return false
	}
	tabs, err := client.New(server, client.Limit).Tabs(context.Background())
	if err != nil {
		p.warn(err.Error())
		return false
	}
	for _, tab := range tabs {
		_, _ = fmt.Fprintln(p.stdout, tab)
	}
	return true
}

// positional removes --strict and the first --.
func positional(args []string) []string {
	words, text := cutText(args)
	words = slices.DeleteFunc(slices.Clone(words), func(arg string) bool { return arg == "--strict" })
	return append(words, text...)
}

// cutText divides the arguments at the first --. After it, all is text.
func cutText(args []string) (options, text []string) {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i], args[i+1:]
	}
	return args, nil
}
