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
	// lastTries is how long Run continues after the end of the input, or after
	// the last answer, while the server does not answer.
	lastTries = 1400 * time.Millisecond
	// The shell of the writer waits for Run. A server that answers slowly gets
	// this time after the end of the input, first for all, then without the
	// log lines. The caller has 100 ms more to show the messages. The limits
	// for the writer are thus 1.5 and 10 seconds (SPEC.md 9.3 rule 18).
	timeForLogs = 5 * time.Second
	timeForAll  = 9900 * time.Millisecond
)

// Options are the parts that Run does not know. No function can be nil.
type Options struct {
	// Parse gives a command with Tab and Source filled.
	Parse func(line string) (update.Command, error)
	// Send makes one attempt and obeys its context. An error means that the
	// server does not answer: Run then waits before the next command.
	Send func(context.Context, update.Command) error
	// NotSent is true if Send failed before the server could get the command.
	NotSent func(error) bool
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

	e := engine{send: o.Send, notSent: o.NotSent}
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
	send    func(context.Context, update.Command) error
	notSent func(error) bool
	plan    plan

	sending   chan error     // nil if nothing is on its way
	current   update.Command // what is on its way
	ended     time.Time      // the end of the input
	answered  time.Time      // the last answer of the server
	downUntil time.Time      // the server did not answer

	lost         int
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
			if !e.ended.IsZero() && now.Sub(e.ended) >= timeForLogs {
				e.plan.dropAllLogs()
			}
			// This must be after all that makes the plan smaller. With no
			// input and nothing to send, nothing wakes the select below.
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
			e.finish(err, time.Now())
		case <-wake:
		}
	}
}

// finish takes the result of a Send. A command that the server did not get waits
// again. If that is not known, only a command that can be sent twice waits again.
func (e *engine) finish(err error, now time.Time) {
	e.sending = nil
	if err == nil {
		e.answered, e.downUntil = now, time.Time{}
		return
	}
	e.downUntil = now.Add(interval)
	if e.firstFailure == nil {
		e.firstFailure = err
	}
	cmd := e.current
	repeats := increments(cmd) || cmd.Verb == update.Log || cmd.Verb == update.Countdown && cmd.Seconds > 0
	if repeats && !e.notSent(err) {
		e.lost++
		return
	}
	e.plan.putBack(e.current)
}

// outOfTime is true if Run must stop although commands wait.
func (e *engine) outOfTime(now time.Time) bool {
	if e.ended.IsZero() {
		return false
	}
	if now.Sub(e.ended) >= timeForAll {
		return true
	}
	limit := e.lastTry()
	return !e.downUntil.IsZero() && (!now.Before(limit) || !e.downUntil.Before(limit))
}

// lastTry is the time to stop while the server does not answer.
func (e *engine) lastTry() time.Time {
	if e.answered.After(e.ended) {
		return e.answered.Add(lastTries)
	}
	return e.ended.Add(lastTries)
}

func (e *engine) start(ctx context.Context, cmd update.Command, now time.Time) {
	limit := now.Add(interval)
	if last := e.lastTry(); !e.ended.IsZero() && !e.downUntil.IsZero() && last.Before(limit) {
		limit = last
	}
	if last := e.ended.Add(timeForAll); !e.ended.IsZero() && last.Before(limit) {
		limit = last
	}
	result := make(chan error, 1)
	e.sending, e.current = result, cmd
	go func() {
		defer func() {
			// A fault must not stop the writer.
			if fault := recover(); fault != nil {
				result <- fmt.Errorf("internal error: %.200v", fault)
			}
		}()
		ctx, cancel := context.WithDeadline(ctx, limit)
		defer cancel()
		result <- e.send(ctx, cmd)
	}()
}

func (e *engine) warnings() []string {
	var messages []string
	if e.lost > 0 {
		messages = append(messages, fmt.Sprintf("pipe lost %d commands, because the server did not confirm them", e.lost))
	}
	if e.left > 0 {
		messages = append(messages, fmt.Sprintf("pipe did not send the last %d commands, because the server did not answer in time", e.left))
	}
	if n := e.plan.lostLogs; n > 0 {
		messages = append(messages, fmt.Sprintf("pipe discarded %d log lines, because they came too quickly", n))
	}
	if n := e.plan.lostEvents + e.plan.lostValues; n > 0 {
		messages = append(messages, fmt.Sprintf("pipe discarded %d updates, because too many waited for the server", n))
	}
	if len(messages) > 0 && e.firstFailure != nil {
		messages = append(messages, fmt.Sprintf("the first problem of pipe: %v", e.firstFailure))
	}
	return messages
}
