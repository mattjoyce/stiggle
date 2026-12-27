package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync/atomic"
	"time"

	"github.com/mattjoyce/stiggle/internal/client"
	"github.com/mattjoyce/stiggle/internal/pipe"
	"github.com/mattjoyce/stiggle/internal/update"
	"github.com/mattjoyce/stiggle/internal/where"
)

// runPipe sends the commands on standard input. It gives false if something
// failed.
func runPipe(args []string, p process) bool {
	messages := newMessages(p.stderr)
	defer messages.flush(flushTime)
	p.stderr = messages

	// The options of pipe are those of end: a tab and a source.
	defaults, warnings, err := update.Parse(slices.Concat([]string{string(update.End)}, args))
	p.warn(warnings...)
	if err != nil {
		p.warn("pipe reads commands from standard input. Its only options are --tab, --source and --strict, " +
			"each with a correct value. Example: stiggle pipe --tab anam.ingest")
		drain(p.stdin)
		return false
	}
	server, err := where.Server(p.lookupEnv)
	if err != nil {
		p.warn(err.Error())
		drain(p.stdin)
		return false
	}
	// One time only: a look at the disk for each line would delay the writer.
	place, warnings := p.find(defaults.Tab, defaults.Source)
	p.warn(warnings...)

	var refused atomic.Bool
	connection := client.New(server, client.Limit)
	failed := pipe.Run(context.Background(), p.stdin, pipe.Options{
		Parse: func(line string) (update.Command, error) { return p.pipeLine(line, place) },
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
		Warn: func(message string) { p.warn(message) },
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
	cmd, warnings, err := update.Parse(words)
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
	return cmd, nil
}

// drain reads all input. If pipe stopped before that, the next write of the
// writer would fail or would wait.
func drain(in io.Reader) { _, _ = io.Copy(io.Discard, in) }

// flushTime is how long pipe waits at its end for its messages to be read.
const flushTime = 300 * time.Millisecond

// maxMessages limits what pipe writes. A loop with a mistake makes the same
// mistake in each line, and an agent must read the result.
const maxMessages = 100

// lastMessage stops the writer of messages. All other messages have text.
const lastMessage = ""

// messages is a standard error stream that never holds the writer. Each write
// is one message. A message that was already shown is not shown again.
type messages struct {
	queue chan string
	done  chan struct{}
}

func newMessages(out io.Writer) *messages {
	m := &messages{queue: make(chan string, 1000), done: make(chan struct{})}
	go func() {
		defer close(m.done)
		seen := map[string]bool{}
		for message := range m.queue {
			if message == lastMessage {
				return
			}
			if seen[message] || len(seen) > maxMessages {
				continue
			}
			seen[message] = true
			if len(seen) > maxMessages {
				message = "stiggle: more messages are not shown\n"
			}
			_, _ = io.WriteString(out, message)
		}
	}()
	return m
}

// Write never waits. If nobody reads the stream, messages are lost.
func (m *messages) Write(p []byte) (int, error) {
	select {
	case m.queue <- string(p):
	default:
	}
	return len(p), nil
}

// flush waits a short time for the messages that are in the queue.
func (m *messages) flush(limit time.Duration) {
	timeout := time.After(limit)
	select {
	case m.queue <- lastMessage:
	case <-timeout:
		return
	}
	select {
	case <-m.done:
	case <-timeout:
	}
}
