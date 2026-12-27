// Package pipe sends the commands of a loop without a wait for the server
// (SPEC.md section 9.3, rules 11 to 14).
package pipe

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/mattjoyce/stiggle/internal/update"
)

const (
	// interval is the minimum time between two updates of one register, the
	// maximum time of one Send, and the pause after a failure.
	interval = time.Second
	// lastTries is how long Run continues after the end of the input while the
	// server does not answer. If it answers, Run sends all.
	lastTries = 1500 * time.Millisecond
)

// Options are the parts that Run does not know. No function can be nil.
type Options struct {
	// Parse gives a command with Tab and Source filled.
	Parse func(line string) (update.Command, error)
	// Send makes one attempt and obeys its context. An error means that the
	// server does not answer: Run then waits before the next command.
	Send func(context.Context, update.Command) error
	// Warn must not wait. It gets a small number of messages at the end.
	Warn func(string)
}

// Run reads commands from r until its end and sends them in sequence. It
// always continues to read, so that the writer never waits. It reports if
// something failed or was discarded.
//
// If ctx ends, Run returns also when a read is blocked. The caller can close r
// to stop that read.
func Run(ctx context.Context, r io.Reader, o Options) (failed bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	in := &input{commands: make(chan update.Command)}
	go in.read(ctx, r, o.Parse)

	e := engine{send: o.Send}
	if !e.run(ctx, in.commands) {
		return true // The reader can still use the fields of in.
	}
	messages := append(in.warnings(), e.warnings()...)
	for _, message := range messages {
		o.Warn(message)
	}
	return len(messages) > 0
}

// engine is the one owner of all that waits.
type engine struct {
	send func(context.Context, update.Command) error
	plan plan

	sending   chan error // nil if nothing is on its way
	ended     time.Time  // the end of the input
	downUntil time.Time  // the server did not answer

	failures     int
	firstFailure error
	left         int
}

// run gives false if ctx ended.
func (e *engine) run(ctx context.Context, commands <-chan update.Command) bool {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		var wake <-chan time.Time
		if e.sending == nil {
			now := time.Now()
			if commands == nil && e.plan.size() == 0 {
				return true
			}
			if e.outOfTime(now) {
				e.left = e.plan.size()
				return true
			}
			at := e.downUntil
			if !now.Before(at) {
				var cmd update.Command
				var found bool
				if cmd, at, found = e.plan.next(now, commands == nil); found {
					e.start(ctx, cmd, now)
				}
			}
			if e.sending == nil && !at.IsZero() {
				timer.Reset(at.Sub(now))
				wake = timer.C
			}
		}
		select {
		case <-ctx.Done():
			return false
		case cmd, open := <-commands:
			if open {
				e.plan.add(cmd)
			} else {
				commands, e.ended = nil, time.Now()
			}
		case err := <-e.sending:
			e.sending = nil
			e.downUntil = time.Time{}
			if err != nil {
				e.downUntil = time.Now().Add(interval)
				e.failures++
				if e.firstFailure == nil {
					e.firstFailure = err
				}
			}
		case <-wake:
		}
	}
}

// outOfTime is true if the server does not answer and the next attempt would
// be too late.
func (e *engine) outOfTime(now time.Time) bool {
	if e.ended.IsZero() || e.downUntil.IsZero() {
		return false
	}
	limit := e.ended.Add(lastTries)
	return !now.Before(limit) || !e.downUntil.Before(limit)
}

func (e *engine) start(ctx context.Context, cmd update.Command, now time.Time) {
	limit := now.Add(interval)
	if last := e.ended.Add(lastTries); !e.ended.IsZero() && !e.downUntil.IsZero() && last.Before(limit) {
		limit = last
	}
	result := make(chan error, 1)
	e.sending = result
	go func() {
		ctx, cancel := context.WithDeadline(ctx, limit)
		defer cancel()
		result <- e.send(ctx, cmd)
	}()
}

func (e *engine) warnings() []string {
	var messages []string
	if e.failures > 0 {
		messages = append(messages, fmt.Sprintf("pipe lost %d updates. The first error: %v", e.failures, e.firstFailure))
	}
	if e.left > 0 {
		messages = append(messages, fmt.Sprintf("pipe did not send the last %d updates, because the server does not answer", e.left))
	}
	if n := e.plan.lostLogs; n > 0 {
		messages = append(messages, fmt.Sprintf("pipe discarded %d log lines, because they came too quickly", n))
	}
	if n := e.plan.lostEvents + e.plan.lostValues; n > 0 {
		messages = append(messages, fmt.Sprintf("pipe discarded %d updates, because too many waited for the server", n))
	}
	return messages
}
