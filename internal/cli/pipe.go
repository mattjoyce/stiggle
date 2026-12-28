package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sync/atomic"
	"time"

	"github.com/mattjoyce/stiggle/internal/client"
	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/pipe"
	"github.com/mattjoyce/stiggle/internal/update"
	"github.com/mattjoyce/stiggle/internal/where"
)

// pipeSetup is what each line needs. It is found one time only: a look at the
// disk for each line would delay the writer.
type pipeSetup struct {
	server *url.URL
	place  where.Place
}

// setUpPipe gives nil if pipe cannot send, after a warning.
func (p process) setUpPipe(args []string) *pipeSetup {
	// The options of pipe are those of end: a tab and a source.
	defaults, warnings, err := update.Parse(p.now(), slices.Concat([]string{string(update.End)}, args))
	p.warn(warnings...)
	if err != nil {
		p.warn("pipe reads commands from standard input. Its only options are --tab, --source and --strict, " +
			"each with a correct value. Example: stiggle pipe --tab anam.ingest")
		return nil
	}
	server, err := where.Server(p.lookupEnv)
	if err != nil {
		p.warn(err.Error())
		return nil
	}
	place, warnings := p.find(defaults.Tab, defaults.Source)
	p.warn(warnings...)
	return &pipeSetup{server, place}
}

// runPipe sends the commands on standard input. It gives false if something
// failed. Whatever occurs, it reads the input to its end: if it stopped before
// that, the next write of the writer would fail or would wait.
func runPipe(args []string, p process) (ok bool) {
	messages := newMessages(p.stderr)
	defer messages.flush()
	p.stderr = messages
	defer func() {
		if fault := recover(); fault != nil {
			p.warn(fmt.Sprintf("internal error: %.200v", fault))
			drain(p.stdin)
			ok = false
		}
	}()

	// The writer must not wait for a work directory that answers slowly.
	p.stdin = readAhead(p.stdin)
	found := make(chan *pipeSetup, 1)
	go func() {
		var setup *pipeSetup
		defer func() {
			if fault := recover(); fault != nil {
				p.warn(fmt.Sprintf("internal error: %.200v", fault))
			}
			found <- setup
		}()
		setup = p.setUpPipe(args)
	}()
	var setup *pipeSetup
	select {
	case setup = <-found:
	case <-time.After(patience):
		p.warn("pipe sends nothing, because the work directory does not answer")
	}
	if setup == nil {
		drain(p.stdin)
		return false
	}

	var refused atomic.Bool
	connection := client.New(setup.server, client.Limit)
	failed := pipe.Run(context.Background(), p.stdin, pipe.Options{
		Parse: func(line string) (update.Command, error) { return p.pipeLine(line, setup.place) },
		Send: func(ctx context.Context, cmd update.Command) error {
			warnings, err := connection.Send(ctx, cmd)
			p.warn(warnings...)
			var down *client.DownError
			if err == nil || errors.As(err, &down) {
				return err
			}
			// The server answers, so the next commands must not wait.
			refused.Store(true)
			p.warn(fmt.Sprintf("%s %.64s: %v", cmd.Verb, cmd.Name, err))
			return nil
		},
		NotSent: func(err error) bool {
			var down *client.DownError
			return errors.As(err, &down) && down.NotSent
		},
		Warn: messages.last,
	})
	return !failed && !refused.Load()
}

// pipeLine reads one line. The place is for a line that does not give one.
func (p process) pipeLine(line string, place where.Place) (update.Command, error) {
	words, err := update.Split(line)
	if err != nil {
		return update.Command{}, err
	}
	if len(words) > 0 && words[0] == "stiggle" {
		words = words[1:]
	}
	cmd, warnings, err := update.Parse(p.now(), words)
	p.warn(warnings...)
	if err != nil {
		return cmd, err
	}
	if cmd.Every > 0 {
		p.warn("--every has no function in pipe, which has its own limit of one update each second")
	}
	if cmd.Tab == "" {
		cmd.Tab = place.Tab
	}
	if cmd.Source == "" {
		cmd.Source = place.Source
	}
	// A command that the server must reject must not replace a good one that
	// waits.
	if _, _, err := name.Tab(cmd.Tab); err != nil {
		return cmd, err
	}
	if _, _, err := name.Source(cmd.Source); err != nil {
		return cmd, err
	}
	if cmd.Verb != update.Log && cmd.Verb != update.End {
		_, _, err = name.Register(cmd.Name)
	}
	return cmd, err
}

func drain(in io.Reader) { _, _ = io.Copy(io.Discard, in) }

// flushTime is how long pipe waits at its end for all its messages to be read.
// The time limits of package pipe leave room for it.
const flushTime = 100 * time.Millisecond

// maxMessages limits what pipe writes. A loop with a mistake makes the same
// mistake in each line, and an agent must read the result.
const maxMessages = 100

// endOfMessages stops the writer of messages. All other messages have text.
const endOfMessages = ""

// messages is a standard error stream that never holds the writer. Each write
// is one message. A message that was already shown is not shown again.
type messages struct {
	queue chan message
	done  chan struct{}
	end   time.Time // Refer to left.
}

type message struct {
	text   string
	always bool // It has no part in the limit: it tells what was lost.
}

func newMessages(out io.Writer) *messages {
	m := &messages{queue: make(chan message, 1000), done: make(chan struct{})}
	go func() {
		defer close(m.done)
		seen := map[string]bool{}
		for next := range m.queue {
			if next.text == endOfMessages {
				return
			}
			if !next.always {
				if seen[next.text] || len(seen) > maxMessages {
					continue
				}
				seen[next.text] = true
				if len(seen) > maxMessages {
					next.text = "stiggle: more messages are not shown\n"
				}
			}
			_, _ = io.WriteString(out, next.text)
		}
	}()
	return m
}

// Write never waits. If nobody reads the stream, messages are lost.
func (m *messages) Write(p []byte) (int, error) {
	select {
	case m.queue <- message{text: string(p)}:
	default:
	}
	return len(p), nil
}

// last adds a message at the end of the work. It waits a short time for room.
func (m *messages) last(text string) {
	select {
	case m.queue <- message{"stiggle: " + text + "\n", true}:
	case <-time.After(m.left()):
	}
}

// flush waits a short time for the messages that are in the queue.
func (m *messages) flush() {
	timeout := time.After(m.left())
	select {
	case m.queue <- message{text: endOfMessages}:
	case <-timeout:
		return
	}
	select {
	case <-m.done:
	case <-timeout:
	}
}

// left gives what is left of flushTime. The first call starts it. Only the
// goroutine that ends pipe calls it.
func (m *messages) left() time.Duration {
	if m.end.IsZero() {
		m.end = time.Now().Add(flushTime)
	}
	return time.Until(m.end)
}
