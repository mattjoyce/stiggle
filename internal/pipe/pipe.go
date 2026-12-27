// Package pipe reads client commands without waiting for the server.
package pipe

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/mattjoyce/stiggle/internal/update"
)

const (
	interval     = time.Second
	drainLimit   = 2 * time.Second
	warningGrace = 50 * time.Millisecond
	queueLimit   = 1024
)

// Options provides the parser, the sender and an optional warning callback.
type Options struct {
	Parse func(line string) (update.Command, error)
	Send  func(context.Context, update.Command) error
	Warn  func(string)
}

// Run drains in, sends commands in sequence and reports whether anything failed
// or was discarded. Parse must fill Tab and Source. Send makes one attempt,
// observes its context and writes any server warnings. Warn receives a bounded
// set of diagnostics on exit. On failure or cancellation, Run can return
// while a callback finishes. The caller owns in and can close it to release
// a blocked Read after cancellation.
func Run(ctx context.Context, in io.Reader, o Options) (failed bool) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	input := newInput()
	go input.read(runCtx, in, o.Parse)

	p := engine{
		lines: input.lines,
		eof:   input.done,
		registers: registers{
			next: make(map[registerKey]time.Time),
		},
	}
	p.run(runCtx, input, o.Send)
	cancel()
	if ctx.Err() != nil {
		return true
	}
	messages := p.warnings(input)
	if o.Warn != nil && len(messages) > 0 {
		report(ctx, o.Warn, messages, p.sendErrors != 0 || p.expired)
	}
	return len(messages) != 0 || ctx.Err() != nil
}

type engine struct {
	lines <-chan queued
	eof   <-chan struct{}
	eofAt time.Time

	registers registers
	event     *update.Command
	sending   <-chan error
	started   time.Time
	downUntil time.Time
	degraded  bool

	sendErrors int
	firstError error
	full       int
	duringDown int
	expired    bool
}

func (p *engine) run(ctx context.Context, input *input, send func(context.Context, update.Command) error) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for ctx.Err() == nil {
		// Check EOF and results even when the input is always ready.
		select {
		case <-p.eof:
			p.finishInput(input)
		default:
		}
		select {
		case err := <-p.sending:
			p.sent(err)
		default:
		}

		now := time.Now()
		limit := p.deadline()
		if !limit.IsZero() && !now.Before(limit) {
			p.expired = true
			return
		}
		wake := p.dispatch(ctx, now, send)
		if p.lines == nil && p.event == nil && p.sending == nil && len(p.registers.held) == 0 {
			return
		}
		lines := p.lines
		// Keep folding updates during a send until the next event or a value
		// that is ready to send.
		if p.event != nil || p.sending != nil && p.registers.ready(now) {
			lines = nil
		}
		// dispatch can start a send, which has its own deadline.
		timer.Stop()
		var tick <-chan time.Time
		if at := earlier(wake, p.deadline()); !at.IsZero() {
			timer.Reset(at.Sub(now))
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-p.eof:
			p.finishInput(input)
		case err := <-p.sending:
			p.sent(err)
		case line, ok := <-lines:
			if ok {
				p.accept(line, time.Now())
			} else {
				p.lines = nil
			}
		case <-tick:
		}
	}
}

func (p *engine) finishInput(input *input) {
	p.eofAt = input.finished
	p.eof = nil
}

func (p *engine) deadline() time.Time {
	if p.eofAt.IsZero() {
		return time.Time{}
	}
	limit := p.eofAt.Add(drainLimit)
	if p.degraded {
		return limit
	}
	if p.sending != nil {
		// A healthy queue can take longer than the EOF limit to drain.
		if end := p.started.Add(interval + warningGrace); end.After(limit) {
			return end
		}
		return limit
	}
	return time.Time{}
}

func (p *engine) accept(line queued, now time.Time) {
	cmd := line.command
	switch cmd.Verb {
	case update.Progress, update.Counter, update.Text:
		if !p.registers.add(cmd, now) {
			p.full++
		}
	default:
		if line.at.Before(p.downUntil) {
			p.duringDown++
		} else {
			p.event = &cmd
		}
	}
}

func (p *engine) dispatch(ctx context.Context, now time.Time, send func(context.Context, update.Command) error) time.Time {
	if p.sending != nil {
		return time.Time{}
	}
	if now.Before(p.downUntil) {
		return p.downUntil
	}
	flush := p.lines == nil || p.event != nil && p.event.Verb != update.Log
	cmd, wake, ok := p.registers.take(now, flush)
	if !ok {
		if p.event == nil {
			return wake
		}
		cmd = *p.event
		p.event = nil
	}
	result := make(chan error, 1)
	p.sending = result
	p.started = now
	go func() {
		attempt, cancel := context.WithTimeout(ctx, interval)
		defer cancel()
		result <- send(attempt, cmd)
	}()
	return time.Time{}
}

func (p *engine) sent(err error) {
	p.sending = nil
	p.degraded = err != nil
	if err == nil {
		return
	}
	p.downUntil = time.Now().Add(interval)
	p.sendErrors++
	if p.firstError == nil {
		p.firstError = err
	}
	if p.event != nil {
		p.duringDown++
		p.event = nil
	}
}

func (p *engine) warnings(input *input) []string {
	messages := input.warnings()
	if n := input.full + p.full; n != 0 {
		messages = append(messages, fmt.Sprintf("Pipe discarded %d updates because its queue was full.", n))
	}
	if p.sendErrors != 0 {
		messages = append(messages, fmt.Sprintf("Pipe could not send every update (%d failed). First error was %v", p.sendErrors, p.firstError))
	}
	if p.duringDown != 0 {
		messages = append(messages, fmt.Sprintf("Pipe discarded %d events while the server was down.", p.duringDown))
	}
	if p.expired {
		n := len(p.lines) + len(p.registers.held)
		if p.event != nil {
			n++
		}
		if p.sending != nil {
			n++
		}
		messages = append(messages, fmt.Sprintf("Pipe stopped waiting for the server at end of input. Pending updates (%d) may be lost.", n))
	}
	return messages
}

func report(ctx context.Context, warn func(string), messages []string, degraded bool) {
	if degraded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, warningGrace)
		defer cancel()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, message := range messages {
			if ctx.Err() != nil {
				return
			}
			warn(message)
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func earlier(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}
