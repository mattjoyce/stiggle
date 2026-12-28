package pipe

import (
	"math"
	"slices"
	"time"

	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
)

// maxWaiting limits the memory for each of the log lines, the events and the
// values.
const maxWaiting = 1024

// Below maxExact, each whole number has its own float64. The number after it is
// rounded to it.
const maxExact = 1 << 53

// plan is all that waits, in steps. Each step but the last ends with an event
// such as status or end, and all in a step is sent before its event. Commands
// are combined when they arrive, not when they are sent. Thus a quick writer or
// a slow server cannot make the plan large, and the result stays correct.
type plan struct {
	steps   []step
	due     map[register]time.Time // when a register can be sent again
	logTurn bool                   // a log line goes before the next value

	logs       int
	values     int
	lostLogs   int
	lostEvents int
	lostValues int
}

type step struct {
	values []waiting
	logs   []update.Command
	event  *waiting // nil in the last step
}

// waiting is a command with its corrected register, or with its source if it is
// an end message.
type waiting struct {
	register register
	command  update.Command
}

type register struct{ tab, name string }

func newWaiting(cmd update.Command) waiting {
	tab, _, err := name.Tab(cmd.Tab)
	if err != nil {
		tab = cmd.Tab
	}
	correct, raw := name.Register, cmd.Name
	if cmd.Verb == update.End {
		correct, raw = name.Source, cmd.Source
	}
	own, _, err := correct(raw)
	if err != nil {
		own = raw
	}
	return waiting{register{tab, own}, cmd}
}

func isValue(cmd update.Command) bool {
	return cmd.Verb == update.Progress || cmd.Verb == update.Counter || cmd.Verb == update.Text
}

func increments(cmd update.Command) bool {
	return cmd.Verb == update.Counter && !cmd.Set
}

func (p *plan) add(cmd update.Command) {
	if len(p.steps) == 0 {
		p.steps = []step{{}}
	}
	last := &p.steps[len(p.steps)-1]
	switch {
	case isValue(cmd):
		p.combine(last, newWaiting(cmd))
	case cmd.Verb == update.Log:
		last.logs = append(last.logs, cmd)
		p.logs++
	default:
		event := newWaiting(cmd)
		p.dropReplaced(event)
		// The steps can have moved.
		p.steps[len(p.steps)-1].event = &event
		p.steps = append(p.steps, step{})
	}
	p.keepLimits()
}

// putBack returns a command that was not delivered. It is older than all that
// waits.
func (p *plan) putBack(cmd update.Command) {
	switch {
	case isValue(cmd):
		w := newWaiting(cmd)
		delete(p.due, w.register)
		first := &p.steps[0]
		newer := first.values
		p.values -= len(newer)
		first.values = nil
		p.combine(first, w)
		for _, v := range newer {
			p.combine(first, v)
		}
	case cmd.Verb == update.Log:
		first := &p.steps[0]
		first.logs = slices.Insert(first.logs, 0, cmd)
		p.logs++
	default:
		w := newWaiting(cmd)
		p.steps = slices.Insert(p.steps, 0, step{event: &w})
	}
	p.keepLimits()
}

// keepLimits discards the oldest log lines and events above the limit. combine
// has the limit of the values.
func (p *plan) keepLimits() {
	for p.logs > maxWaiting {
		p.dropLog()
	}
	for len(p.steps)-1 > maxWaiting { // The last step has no event.
		p.dropEvent(0)
		p.lostEvents++
	}
}

// dropReplaced removes the waiting event that the new one makes unnecessary, for
// example an old status of the same register.
func (p *plan) dropReplaced(event waiting) {
	switch event.command.Verb {
	case update.Status, update.Remove, update.End:
	default:
		return
	}
	for i := len(p.steps) - 1; i > 0; i-- {
		old := p.steps[i-1].event
		if old.register == event.register && old.command.Verb == event.command.Verb {
			p.dropEvent(i - 1)
			return
		}
		// An end message stops timers. If it went after a command that uses the
		// time of the server, it would stop them too late.
		if event.command.Verb == update.End && (old.command.Verb == update.Timer || old.command.Verb == update.Countdown) {
			return
		}
	}
}

// dropEvent removes the event of step i and joins the step to the next one.
func (p *plan) dropEvent(i int) {
	first, second := &p.steps[i], p.steps[i+1]
	first.event = second.event
	first.logs = append(first.logs, second.logs...)
	p.values -= len(second.values)
	for _, v := range second.values {
		p.combine(first, v)
	}
	p.steps = slices.Delete(p.steps, i+1, i+2)
}

// dropLog removes the oldest line. The newest tells how the work ended.
func (p *plan) dropLog() {
	for i := range p.steps {
		if s := &p.steps[i]; len(s.logs) > 0 {
			s.logs = s.logs[1:]
			p.logs--
			p.lostLogs++
			return
		}
	}
}

func (p *plan) dropAllLogs() {
	for i := range p.steps {
		p.steps[i].logs = nil
	}
	p.lostLogs += p.logs
	p.logs = 0
}

// combine puts a value in the step, together with an older value of the same
// register. The register keeps its place, so that a busy one also gets a turn.
func (p *plan) combine(s *step, v waiting) {
	place := -1
	if increments(v.command) {
		last := -1
		for i, old := range s.values {
			if old.register == v.register {
				last = i
			}
		}
		for i, old := range s.values {
			// The sequence of additions has no effect on the result, so an old
			// one can move to the last place. The page shows the source of the
			// last command, and that must be the source of this one.
			if old.register != v.register || i != last && !increments(old.command) {
				continue
			}
			if sum, ok := increase(old.command, v.command); ok {
				copy(s.values[i:last], s.values[i+1:last+1])
				s.values[last] = waiting{v.register, sum}
				return
			}
		}
	} else {
		place = slices.IndexFunc(s.values, func(old waiting) bool { return old.register == v.register })
	}
	if place >= 0 {
		// The new value replaces all that waits for this register.
		s.values[place] = v
		before := len(s.values)
		rest := slices.DeleteFunc(s.values[place+1:], func(old waiting) bool { return old.register == v.register })
		s.values = s.values[:place+1+len(rest)]
		p.values -= before - len(s.values)
		return
	}
	if p.values == maxWaiting {
		p.lostValues++
		return
	}
	s.values = append(s.values, v)
	p.values++
}

// increase gives one command with the result of old and then inc. That is not
// possible for two sources, because each must be seen, or for a sum that is too
// large to be exact.
func increase(old, inc update.Command) (update.Command, bool) {
	if old.Source != inc.Source {
		return old, false
	}
	if old.Verb != update.Counter {
		inc.Set = true // A register that was not a counter starts from 0.
		return inc, true
	}
	inc.Set = old.Set
	inc.Value += old.Value
	return inc, math.Abs(inc.Value) < maxExact
}

// next removes the next command to send. If all must wait, it gives the time to
// ask again, or zero if there is nothing.
func (p *plan) next(now time.Time, ended bool) (cmd update.Command, wake time.Time, found bool) {
	if len(p.steps) == 0 {
		return cmd, wake, false
	}
	first := &p.steps[0]
	if len(first.logs) > 0 && p.logTurn {
		return p.takeLog(first), wake, true
	}
	for i, v := range first.values {
		due := p.due[v.register]
		if ended || first.event != nil || !now.Before(due) {
			first.values = slices.Delete(first.values, i, i+1)
			p.values--
			p.logTurn = true
			p.wait(v.register, now)
			return v.command, wake, true
		}
		if wake.IsZero() || due.Before(wake) {
			wake = due
		}
	}
	if len(first.logs) > 0 {
		return p.takeLog(first), wake, true
	}
	if first.event != nil {
		cmd = first.event.command
		p.steps = p.steps[1:]
		return cmd, wake, true
	}
	return cmd, wake, false
}

func (p *plan) takeLog(s *step) update.Command {
	cmd := s.logs[0]
	s.logs = s.logs[1:]
	p.logs--
	p.logTurn = false
	return cmd
}

// wait records that a register was sent now.
func (p *plan) wait(r register, now time.Time) {
	if p.due == nil {
		p.due = map[register]time.Time{}
	}
	if len(p.due) >= maxWaiting {
		for old, due := range p.due {
			if !now.Before(due) {
				delete(p.due, old)
			}
		}
	}
	p.due[r] = now.Add(interval)
}

func (p *plan) size() int {
	return p.logs + p.values + max(len(p.steps)-1, 0)
}
