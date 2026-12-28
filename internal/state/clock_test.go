package state

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTimerActions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, step := range []struct {
		second time.Duration
		action string
		want   Timer
	}{
		{0, "start", Timer{Running: true, Started: start}},
		{1, "start", Timer{Running: true, Started: start}},
		{3, "stop", Timer{ElapsedMS: 3000}},
		{4, "stop", Timer{ElapsedMS: 3000}},
		{5, "start", Timer{Running: true, Started: at(5 * time.Second), ElapsedMS: 3000}},
		{7, "stop", Timer{ElapsedMS: 5000}},
		{8, "start", Timer{Running: true, Started: at(8 * time.Second), ElapsedMS: 5000}},
		{9, "reset", Timer{}},
	} {
		d := step.second * time.Second
		if d > 0 {
			f.ok(f.core.End(at(d), "t", "s"))()
		}
		f.put(d, "clock", TimerAction{Action: step.action})()
		r := f.register("clock")
		s := f.tab("t").Sources[0]
		if r.Value != step.want || !r.Updated.Equal(at(d)) || len(r.Samples) != 0 ||
			s.Ended || !s.LastSeen.Equal(at(d)) {
			t.Errorf("at %v, %s: register %+v, source %+v, want value %+v", d, step.action, r, s, step.want)
		}
	}
}

func TestTimerTypeChangesAndClockGoesBack(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "clock", SetCounter{Value: 15})()
	first := f.register("clock")
	f.put(time.Second, "clock", TimerAction{Action: "START"})("changed to \"start\"", "from \"counter\" to \"timer\"")
	got := f.register("clock")
	if len(got.Samples) != 0 || got.Order != first.Order {
		t.Errorf("counter to timer: %+v", got)
	}
	f.put(3*time.Second, "clock", TimerAction{Action: "stop"})()
	f.put(4*time.Second, "clock", TimerAction{Action: "start"})()
	f.put(2*time.Second, "clock", TimerAction{Action: "stop"})()
	if got := f.register("clock").Value; got != (Timer{ElapsedMS: 2000}) {
		t.Errorf("clock went back: %+v", got)
	}
	f.put(5*time.Second, "clock", IncCounter{})("from \"timer\" to \"counter\"")
	got = f.register("clock")
	if got.Value != (Counter{Value: 1}) || got.Order != first.Order ||
		!reflect.DeepEqual(got.Samples, []Sample{{at(5 * time.Second), 1}}) {
		t.Errorf("timer to counter: %+v", got)
	}
}

func TestCountdownSeconds(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	const receipt = time.Second + 123456789*time.Nanosecond
	f.put(receipt, "clock", SetCountdown{Seconds: ptr(90.125)})()
	want := Countdown{Deadline: at(receipt + 90*time.Second + 125*time.Millisecond)}
	if got := f.register("clock"); got.Value != want || len(got.Samples) != 0 {
		t.Errorf("countdown = %+v, want %+v", got, want)
	}
	before := f.core.Snapshot(at(receipt))
	for _, seconds := range []float64{-1, 0, math.NaN(), math.Inf(1), 1e-10, 1e300, math.MaxFloat64} {
		input := Update{Source: "new", Input: SetCountdown{Seconds: &seconds}}
		if message := f.rejected(f.core.Put(at(2*time.Second), "t", "clock", input)); !strings.Contains(message, "send a number") {
			t.Errorf("seconds %g: %s", seconds, message)
		}
	}
	equal(t, "unchanged state", f.core.Snapshot(at(receipt)), before)
	// This fits in an RFC 3339 deadline, but not in a time.Duration.
	f.put(3*time.Second, "clock", SetCountdown{Seconds: ptr(1e10)})()
	want = Countdown{Deadline: time.Unix(start.Unix()+3+1e10, 0).UTC()}
	equal(t, "long countdown", f.register("clock").Value, want)
	f.put(4*time.Second, "clock", SetCountdown{Deadline: at(-time.Hour)})()
	equal(t, "past deadline", f.register("clock").Value, Countdown{Deadline: at(-time.Hour)})
}

func TestClockValueShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value Value
		json  string
	}{
		{Timer{Running: true, Started: start, ElapsedMS: 250}, `{"running":true,"started":"2026-12-26T11:00:00Z","elapsed_ms":250}`},
		{Timer{ElapsedMS: 250}, `{"running":false,"elapsed_ms":250}`},
		{Countdown{Deadline: start}, `{"deadline":"2026-12-26T11:00:00Z"}`},
	} {
		got, err := json.Marshal(tc.value)
		if err != nil || string(got) != tc.json {
			t.Errorf("value %+v: got %s, %v, want %s", tc.value, got, err, tc.json)
		}
	}
}
