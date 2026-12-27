package pipe

import (
	"math"
	"slices"
	"time"

	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
)

type registerKey struct{ tab, name string }

type held struct {
	key     registerKey
	command update.Command
	split   bool
}

type registers struct {
	next map[registerKey]time.Time
	held []held
}

func keyFor(cmd update.Command) registerKey {
	tab, _, tabErr := name.Tab(cmd.Tab)
	if tabErr != nil {
		tab = cmd.Tab
	}
	register, _, registerErr := name.Register(cmd.Name)
	if registerErr != nil {
		register = cmd.Name
	}
	return registerKey{tab, register}
}

func (r *registers) add(cmd update.Command, now time.Time) bool {
	key := keyFor(cmd)
	split := false
	if cmd.Verb != update.Counter || cmd.Set {
		r.held = slices.DeleteFunc(r.held, func(h held) bool { return h.key == key })
	} else {
		for i := len(r.held) - 1; i >= 0; i-- {
			last := &r.held[i]
			if last.key != key {
				continue
			}
			if last.merge(cmd) {
				return true
			}
			split = last.split
			break
		}
	}
	if len(r.held) == queueLimit || !r.track(key, now) {
		return false
	}
	r.held = append(r.held, held{key: key, command: cmd, split: split})
	return true
}

func (r *registers) track(key registerKey, now time.Time) bool {
	if _, ok := r.next[key]; ok {
		return true
	}
	if len(r.next) == queueLimit {
		for key, next := range r.next {
			if !now.Before(next) {
				delete(r.next, key)
			}
		}
		for _, h := range r.held {
			if _, ok := r.next[h.key]; !ok {
				r.next[h.key] = time.Time{}
			}
		}
	}
	if len(r.next) == queueLimit {
		return false
	}
	r.next[key] = time.Time{}
	return true
}

func (h *held) merge(cmd update.Command) bool {
	if h.split || h.command.Source != cmd.Source {
		return false
	}
	cmd.Set = true
	if h.command.Verb == update.Counter {
		cmd.Set = h.command.Set
		cmd.Value += h.command.Value
		if math.IsInf(cmd.Value, 0) || math.IsNaN(cmd.Value) {
			// Let the server apply these in order and judge each result.
			h.split = true
			return false
		}
	}
	h.command = cmd
	return true
}

func (r *registers) ready(now time.Time) bool {
	for _, h := range r.held {
		if !now.Before(r.next[h.key]) {
			return true
		}
	}
	return false
}

func (r *registers) take(now time.Time, flush bool) (update.Command, time.Time, bool) {
	var wake time.Time
	for i, h := range r.held {
		next := r.next[h.key]
		if flush || !now.Before(next) {
			r.held = slices.Delete(r.held, i, i+1)
			r.next[h.key] = now.Add(interval)
			return h.command, time.Time{}, true
		}
		wake = earlier(wake, next)
	}
	return update.Command{}, wake, false
}
