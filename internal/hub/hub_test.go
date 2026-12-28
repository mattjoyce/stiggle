package hub

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
)

func counter(value float64) state.Update {
	return state.Update{Source: "s", Input: state.SetCounter{Value: value}}
}

func put(t *testing.T, h *Hub, register string, value float64) {
	t.Helper()
	if warnings, err := h.Put("t", register, counter(value)); err != nil || len(warnings) != 0 {
		t.Fatalf("Put: %q, %v", warnings, err)
	}
}

func subscribe(t *testing.T, h *Hub) *Subscription {
	t.Helper()
	sub, err := h.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// buffered reads what is in the buffer now. open is false if the channel was
// closed after it.
func buffered(sub *Subscription) (events []state.Event, open bool) {
	for {
		select {
		case event, ok := <-sub.Events():
			if !ok {
				return events, false
			}
			events = append(events, event)
		default:
			return events, true
		}
	}
}

// synctest.Test also fails if a goroutine of the Hub is left at the end.

func TestNewestValueArrivesWithoutInput(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		defer h.Close()
		first := h.Snapshot().Seq
		put(t, h, "r", 1)
		sub := subscribe(t, h)
		if sub.Seq() != first+2 {
			t.Errorf("Seq = %d, want %d", sub.Seq(), first+2)
		}
		put(t, h, "r", 2)
		put(t, h, "r", 3)
		time.Sleep(200*time.Millisecond - 1)
		synctest.Wait()
		if events, _ := buffered(sub); len(events) != 0 {
			t.Errorf("events before the limit ended: %v", events)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		events, _ := buffered(sub)
		// The time of the source did not change, so it has no event.
		if len(events) != 1 || events[0].Seq != first+3 || events[0].Register.Value != (state.Counter{Value: 3}) {
			t.Errorf("events = %+v, want the value 3", events)
		}
	})
}

func TestAnEarlierTickReplacesTheTimer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		defer h.Close()
		for range state.MaxLinesInSecond + 1 { // The summary is due after 1 s.
			if _, err := h.Log("t", state.LogInput{Source: "s"}); err != nil {
				t.Fatal(err)
			}
		}
		put(t, h, "r", 1)
		put(t, h, "r", 2) // Due after 200 ms.
		sub := subscribe(t, h)
		time.Sleep(200 * time.Millisecond)
		synctest.Wait()
		if events, _ := buffered(sub); len(events) != 1 || events[0].Kind != state.KindRegister {
			t.Errorf("events after 200 ms = %+v", events)
		}
		time.Sleep(800 * time.Millisecond)
		synctest.Wait()
		if events, _ := buffered(sub); len(events) != 1 || events[0].Kind != state.KindLog {
			t.Errorf("events after 1 s = %+v", events)
		}
	})
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		defer h.Close()
		slow, fast := subscribe(t, h), subscribe(t, h)
		received := 0
		for range subscriberBuffer / 2 { // Two events each time.
			put(t, h, "r", 1)
			if _, err := h.RemoveRegister("t", "r", state.Seen{}); err != nil {
				t.Fatal(err)
			}
			events, open := buffered(fast)
			if !open {
				t.Fatal("the fast subscriber was dropped")
			}
			received += len(events)
		}
		if received != subscriberBuffer+1 { // One source event.
			t.Errorf("the fast subscriber got %d events", received)
		}
		if events, open := buffered(slow); open || len(events) != subscriberBuffer {
			t.Errorf("the slow subscriber got %d events, open = %v", len(events), open)
		}
		slow.Close() // After the drop, this does nothing.
	})
}

func TestClose(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		sub, left := subscribe(t, h), subscribe(t, h)
		left.Close()
		left.Close()
		if _, open := buffered(left); open {
			t.Error("the channel is open after Subscription.Close")
		}
		put(t, h, "r", 1)
		put(t, h, "r", 2) // A tick is pending.
		h.Close()
		h.Close()
		if events, open := buffered(sub); open || len(events) != 2 {
			t.Errorf("after Close: %d events, open = %v", len(events), open)
		}
		sub.Close()
		if _, err := h.Subscribe(); !errors.Is(err, ErrClosed) {
			t.Errorf("Subscribe after Close: %v", err)
		}
		if _, err := h.Put("t", "r", counter(3)); !errors.Is(err, ErrClosed) {
			t.Errorf("Put after Close: %v", err)
		}
		if got := h.Snapshot().Tabs[0].Registers[0].Value; got != (state.Counter{Value: 2}) {
			t.Errorf("value after Close = %v", got)
		}
	})
}

func TestCloseWaitsForATickThatStarted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		put(t, h, "r", 1)
		put(t, h, "r", 2)
		h.mu.Lock()
		time.Sleep(200 * time.Millisecond) // The tick fires now and waits for mu. A longer sleep hangs synctest.
		h.mu.Unlock()
		h.Close()
		if h.timer != nil { // Without the wait, this is also a data race.
			t.Error("Close returned before the tick ended")
		}
	})
}

func TestEachMethodReachesTheState(t *testing.T) {
	t.Parallel()
	h := New(time.Minute)
	defer h.Close()
	sub := subscribe(t, h)
	put(t, h, "r", 1)
	for _, change := range []func() ([]string, error){
		func() ([]string, error) { return h.Log("t", state.LogInput{Source: "s"}) },
		func() ([]string, error) { return h.End("t", "s") },
		func() ([]string, error) { return h.RemoveRegister("t", "r", state.Seen{}) },
		func() ([]string, error) { return h.ClearLog("t", state.Seen{}) },
	} {
		if warnings, err := change(); err != nil || warnings == nil || len(warnings) != 0 {
			t.Errorf("warnings = %#v, err = %v", warnings, err)
		}
	}
	if got := h.TabNames(); !reflect.DeepEqual(got, []string{"t"}) {
		t.Errorf("TabNames = %q", got)
	}
	tab := h.Snapshot().Tabs[0]
	if !tab.Sources[0].Ended || len(tab.Registers) != 0 || len(tab.Log) != 0 {
		t.Errorf("tab = %+v", tab)
	}
	if _, err := h.RemoveTab("t", state.Seen{}); err != nil || len(h.TabNames()) != 0 {
		t.Errorf("RemoveTab: %v", err)
	}
	var rejected *state.RejectedError
	if _, err := h.RemoveTab("", state.Seen{}); !errors.As(err, &rejected) {
		t.Errorf("error = %v, want a RejectedError", err)
	}
	if events, open := buffered(sub); !open || len(events) < 6 {
		t.Errorf("%d events, open = %v", len(events), open)
	}
}

// TestConcurrentUse is for the race detector. It also closes the Hub while
// writers, readers and the timer operate.
func TestConcurrentUse(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := New(time.Minute)
		var group sync.WaitGroup
		var received atomic.Int64
		for w := range 8 {
			group.Go(func() {
				for i := range 500 {
					_, err := h.Put("t", fmt.Sprintf("r%d", i%3), counter(float64(i)))
					if errors.Is(err, ErrClosed) {
						return
					}
					if w == 0 && i%50 == 0 {
						_, _ = h.RemoveTab("t", state.Seen{})
					}
					time.Sleep(time.Duration(w+1) * 10 * time.Millisecond)
				}
			})
			group.Go(func() {
				sub, err := h.Subscribe()
				if err != nil {
					return
				}
				defer sub.Close()
				last := sub.Seq()
				for event := range sub.Events() {
					if event.Seq != last+1 {
						t.Errorf("event %d after %d", event.Seq, last)
					}
					last = event.Seq
					received.Add(1)
					if event.Seq%20 == 0 {
						_ = h.Snapshot()
					}
				}
			})
		}
		time.Sleep(4 * time.Second) // Some timers fire at this moment.
		h.Close()
		group.Wait()
		if received.Load() == 0 {
			t.Error("no subscriber received an event")
		}
	})
}

// A page can keep a state from before the server started again. Its Seq says
// nothing then: here the new server gives the same one to a different tab.
func TestRemovalAfterARestart(t *testing.T) {
	t.Parallel()
	saw := func(h *Hub) state.Seen {
		now := h.Snapshot()
		return state.Seen{Run: now.Run, Seq: now.Seq}
	}
	before := New(time.Minute)
	defer before.Close()
	put(t, before, "r", 1)
	old, stored := saw(before), before.Snapshot().Tabs
	for name, after := range map[string]*Hub{"stored": New(time.Minute, stored...), "made again": New(time.Minute)} {
		defer after.Close()
		if name == "made again" {
			put(t, after, "r", 2)
		}
		var rejected *state.RejectedError
		if _, err := after.RemoveTab("t", old); !errors.As(err, &rejected) || !rejected.Replaced {
			t.Errorf("%s: removal of what was seen before = %v", name, err)
		}
		if _, err := after.RemoveTab("t", saw(after)); err != nil || len(after.TabNames()) != 0 {
			t.Errorf("%s: removal of what is seen now = %v", name, err)
		}
	}
	// A state with no events has Seq 0. A tab that comes later was not in it.
	h := New(time.Minute)
	defer h.Close()
	empty := saw(h)
	put(t, h, "r", 1)
	if _, err := h.RemoveTab("t", empty); err == nil {
		t.Error("a tab was removed that was not in the state")
	}
}
