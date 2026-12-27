package pipe

import (
	"math"
	"slices"
	"time"

	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
)

// maxWaiting limits the memory for the log lines, for the events and for the
// registers of one step.
const maxWaiting = 1024

// plan is all that waits, in steps. Each step but the last ends with an event
// such as status or end, and all in a step is sent before its event. Values are
// combined when they arrive, not when they are sent. Thus a quick writer or a
// slow server cannot make the plan large, and no value is lost.
type plan struct {
	steps []step
	due   map[register]time.Time // when a register can be sent again

	logs       int
	lostLogs   int
	lostEvents int
	lostValues int
}

type step struct {
	values []value
	logs   []update.Command
	event  *update.Command // nil in the last step
}

type value struct {
	register register
	command  update.Command
}

type register struct{ tab, name string }

func registerOf(cmd update.Command) register {
	tab, _, err := name.Tab(cmd.Tab)
	if err != nil {
		tab = cmd.Tab
	}
	reg, _, err := name.Register(cmd.Name)
	if err != nil {
		reg = cmd.Name
	}
	return register{tab, reg}
}

func (p *plan) add(cmd update.Command) {
	if len(p.steps) == 0 {
		p.steps = []step{{}}
	}
	last := &p.steps[len(p.steps)-1]
	switch cmd.Verb {
	case update.Progress, update.Counter, update.Text:
		if !last.combine(value{registerOf(cmd), cmd}) {
			p.lostValues++
		}
	case update.Log:
		if p.logs == maxWaiting {
			p.dropLog()
		}
		last.logs = append(last.logs, cmd)
		p.logs++
	default:
		last.event = &cmd
		p.steps = append(p.steps, step{})
		if len(p.steps) > maxWaiting {
			p.dropEvent()
		}
	}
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

// dropEvent removes the oldest event and joins its step to the next one.
func (p *plan) dropEvent() {
	first, second := p.steps[0], &p.steps[1]
	newer := second.values
	second.values = first.values
	for _, v := range newer {
		if !second.combine(v) {
			p.lostValues++
		}
	}
	second.logs = append(first.logs, second.logs...)
	p.steps = p.steps[1:]
	p.lostEvents++
}

// combine puts a value in the step, together with an older value of the same
// register. It gives false if there is no room.
func (s *step) combine(v value) bool {
	adds := v.command.Verb == update.Counter && !v.command.Set
	if !adds {
		// The new value replaces all that waits for this register.
		s.values = slices.DeleteFunc(s.values, func(old value) bool { return old.register == v.register })
	} else {
		// The sequence of additions has no effect on the result.
		for i, old := range s.values {
			if old.register != v.register {
				continue
			}
			if sum, ok := increase(old.command, v.command); ok {
				s.values[i].command = sum
				return true
			}
		}
	}
	if len(s.values) == maxWaiting {
		return false
	}
	s.values = append(s.values, v)
	return true
}

// increase gives one command with the result of old and then inc. That is not
// possible for two sources, because each must be seen, or for a sum that is too
// large, because the server must reject only the inc.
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
	return inc, !math.IsInf(inc.Value, 0)
}

// next removes the next command to send. If all must wait, it gives the time to
// ask again, or zero if there is nothing.
func (p *plan) next(now time.Time, ended bool) (cmd update.Command, wake time.Time, found bool) {
	if len(p.steps) == 0 {
		return cmd, wake, false
	}
	first := &p.steps[0]
	for i, v := range first.values {
		due := p.due[v.register]
		if ended || first.event != nil || !now.Before(due) {
			first.values = slices.Delete(first.values, i, i+1)
			p.wait(v.register, now)
			return v.command, wake, true
		}
		if wake.IsZero() || due.Before(wake) {
			wake = due
		}
	}
	if len(first.logs) > 0 {
		cmd, first.logs = first.logs[0], first.logs[1:]
		p.logs--
		return cmd, wake, true
	}
	if first.event != nil {
		cmd = *first.event
		p.steps = p.steps[1:]
		return cmd, wake, true
	}
	return cmd, wake, false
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
	n := p.logs
	for _, s := range p.steps {
		n += len(s.values)
		if s.event != nil {
			n++
		}
	}
	return n
}
