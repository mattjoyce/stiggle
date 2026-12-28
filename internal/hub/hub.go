// Package hub makes a state.Core safe for concurrent use. It adds the lock,
// the clock, the timer for work that is due, and the subscribers.
package hub

import (
	"errors"
	"sync"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
)

// ErrClosed is the error of each change and each Subscribe after Close.
var ErrClosed = errors.New("the server is closing; send the update again after it starts")

// subscriberBuffer is the number of events that a subscriber can be behind. If
// all expected registers (30 tabs of 32) change at one time, each with its own
// source, that is 1920 events. A page that reads must not be dropped by that.
const subscriberBuffer = 4096

// Hub is the live state. All methods can be called at the same time from many
// goroutines, and none of them waits for a subscriber. Create it with New.
//
// The methods that change something return the warnings for the writer, never
// nil. The error is a *state.RejectedError if the writer must correct the
// update, or ErrClosed. Refer to state.Core for the rules.
type Hub struct {
	mu     sync.Mutex
	core   *state.Core
	subs   map[*Subscription]struct{}
	closed bool

	// timer is not nil while a tick is scheduled or waits for mu. ticks counts
	// it, so that Close can wait for it.
	timer   *time.Timer
	timerAt time.Time
	ticks   sync.WaitGroup
}

// Subscription receives events. Always call Close when you stop reading.
type Subscription struct {
	hub    *Hub
	seq    uint64
	events chan state.Event
}

// New makes a Hub with the tabs that an earlier server stored, or with none.
// The stale time is only reported to the page.
func New(stale time.Duration, stored ...state.Tab) *Hub {
	core := state.New(stale, stored...)
	// There are less than a million events in a second, so this is more than
	// the last number of an earlier server. JavaScript can also count this far.
	core.StartAt(uint64(max(time.Now().UnixMicro(), 0)))
	return &Hub{core: core, subs: map[*Subscription]struct{}{}}
}

// Put creates or updates a register.
func (h *Hub) Put(tab, register string, update state.Update) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.Put(now, tab, register, update)
	})
}

// Log adds a log line.
func (h *Hub) Log(tab string, input state.LogInput) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.Log(now, tab, input)
	})
}

// End records that the work of a source is completed.
func (h *Hub) End(tab, source string) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.End(now, tab, source)
	})
}

// RemoveRegister removes a register. For the removals, seen is the Seq of the
// state that the user saw, or 0. Refer to state.Core.RemoveRegister.
func (h *Hub) RemoveRegister(tab, register string, seen uint64) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.RemoveRegister(now, tab, register, seen)
	})
}

// ClearLog removes all log lines of a tab.
func (h *Hub) ClearLog(tab string, seen uint64) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.ClearLog(now, tab, seen)
	})
}

// RemoveTab removes a tab and its contents.
func (h *Hub) RemoveTab(tab string, seen uint64) ([]string, error) {
	return h.change(func(now time.Time) ([]state.Event, []string, error) {
		return h.core.RemoveTab(now, tab, seen)
	})
}

// Snapshot copies the full state. The caller owns the copy and encodes it
// without a lock. It also operates after Close.
func (h *Hub) Snapshot() state.Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.core.Snapshot(time.Now())
}

// TabNames gives the names of all tabs in sequence. It is never nil.
func (h *Hub) TabNames() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.core.TabNames()
}

// Subscribe starts a subscription. To miss nothing, subscribe first, then get
// a Snapshot, and ignore the events up to the Seq of the snapshot.
func (h *Hub) Subscribe() (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	sub := &Subscription{
		hub:    h,
		seq:    h.core.Seq(),
		events: make(chan state.Event, subscriberBuffer),
	}
	h.subs[sub] = struct{}{}
	return sub, nil
}

// Events gives the events in sequence, with no gaps. The channel closes when
// the subscriber reads too slowly, when the Hub closes and after Close. Events
// that were in the buffer can still be read first.
func (s *Subscription) Events() <-chan state.Event { return s.events }

// Seq is the sequence number when the subscription started. The first event
// has Seq+1.
func (s *Subscription) Seq() uint64 { return s.seq }

// Close ends the subscription. It can be called more than one time.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.drop(s)
}

// Close ends all subscriptions and stops the timer. When it returns, the Hub
// has no goroutine. It can be called more than one time.
func (h *Hub) Close() {
	h.shut()
	h.ticks.Wait()
}

func (h *Hub) shut() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.stopTimer()
	for sub := range h.subs {
		h.drop(sub)
	}
}

// change does one change. The lock also keeps the times in sequence.
func (h *Hub) change(apply func(now time.Time) ([]state.Event, []string, error)) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	now := time.Now()
	events, warnings, err := apply(now)
	if err != nil {
		return nil, err
	}
	h.publish(events)
	h.setTimer(now)
	return warnings, nil
}

// tick runs in the goroutine of the timer.
func (h *Hub) tick() {
	defer h.ticks.Done()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.timer = nil
	if h.closed {
		return
	}
	now := time.Now()
	h.publish(h.core.Tick(now))
	h.setTimer(now)
}

// publish requires mu. It never waits: a subscriber with a full buffer is
// dropped, and its page connects again.
func (h *Hub) publish(events []state.Event) {
	for _, event := range events {
		for sub := range h.subs {
			select {
			case sub.events <- event:
			default:
				h.drop(sub)
			}
		}
	}
}

// drop requires mu, which also prevents a send on the closed channel.
func (h *Hub) drop(sub *Subscription) {
	if _, ok := h.subs[sub]; ok {
		delete(h.subs, sub)
		close(sub.events)
	}
}

// setTimer requires mu. It schedules the next tick.
func (h *Hub) setTimer(now time.Time) {
	due, ok := h.core.NextDue()
	if ok && h.timer != nil && h.timerAt.Equal(due) {
		return
	}
	h.stopTimer()
	if !ok || h.timer != nil {
		return // A tick that already waits for mu calls setTimer again.
	}
	h.ticks.Add(1)
	h.timerAt = due
	h.timer = time.AfterFunc(due.Sub(now), h.tick)
}

// stopTimer requires mu. If the tick already waits for mu, the timer stays.
func (h *Hub) stopTimer() {
	if h.timer != nil && h.timer.Stop() {
		h.timer = nil
		h.ticks.Done()
	}
}
