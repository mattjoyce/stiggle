package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return start.Add(d) }

func ptr(f float64) *float64 { return &f }

// fixture is a Core that keeps all its events.
type fixture struct {
	*testing.T
	core   *Core
	events []Event
}

func newFixture(t *testing.T) *fixture {
	return &fixture{T: t, core: New(10 * time.Minute)}
}

// ok checks that a change was accepted and that its warnings contain the
// given parts, in sequence and with no others.
func (f *fixture) ok(events []Event, warnings []string, err error) func(parts ...string) {
	f.Helper()
	if err != nil {
		f.Fatalf("rejected: %v", err)
	}
	if warnings == nil {
		f.Error("the warnings are nil; they must encode as []")
	}
	f.events = append(f.events, events...)
	return func(parts ...string) {
		f.Helper()
		if len(warnings) != len(parts) {
			f.Fatalf("warnings = %q, want %d: %q", warnings, len(parts), parts)
		}
		for i, part := range parts {
			if !strings.Contains(warnings[i], part) || !strings.HasSuffix(warnings[i], ".") {
				f.Errorf("warning %q does not contain %q as one sentence", warnings[i], part)
			}
		}
	}
}

func (f *fixture) put(d time.Duration, register string, input Input) func(...string) {
	f.Helper()
	return f.ok(f.core.Put(at(d), "t", register, Update{Source: "s", Input: input}))
}

func (f *fixture) log(d time.Duration, text string) func(...string) {
	f.Helper()
	return f.ok(f.core.Log(at(d), "t", LogInput{Source: "s", Text: text}))
}

func (f *fixture) rejected(events []Event, warnings []string, err error) string {
	f.Helper()
	var rejected *RejectedError
	if !errors.As(err, &rejected) {
		f.Fatalf("error = %v, want a RejectedError", err)
	}
	if events != nil || warnings != nil {
		f.Errorf("a rejected update gave events %v and warnings %q", events, warnings)
	}
	return err.Error()
}

func (f *fixture) tab(name string) Tab {
	f.Helper()
	for _, tab := range f.core.Snapshot(start).Tabs {
		if tab.Name == name {
			return tab
		}
	}
	f.Fatalf("there is no tab %q", name)
	return Tab{}
}

func (f *fixture) register(name string) Register {
	f.Helper()
	for _, r := range f.tab("t").Registers {
		if r.Name == name {
			return r
		}
	}
	f.Fatalf("there is no register %q", name)
	return Register{}
}

// take returns the events since the last call, as short text.
func (f *fixture) take() []string {
	short := []string{}
	for _, e := range f.events {
		text := string(e.Kind) + " " + e.Tab
		switch e.Kind {
		case KindRegister:
			text += fmt.Sprintf(" %s %v", e.Register.Name, e.Register.Value)
		case KindRegisterRemoved:
			text += " " + e.Name
		case KindLog:
			text += " " + e.Log.Text
		case KindSource:
			text += fmt.Sprintf(" %s %v %v", e.Source.Name, e.Source.LastSeen.Sub(start), e.Source.Ended)
		}
		short = append(short, text)
	}
	f.events = nil
	return short
}

func (f *fixture) tick(d time.Duration) { f.events = append(f.events, f.core.Tick(at(d))...) }

func equal(t *testing.T, label string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", label, got, want)
	}
}

func TestSnapshotShape(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Put(at(0), "b", "files", Update{Source: "z", Size: "wide", Input: SetProgress{Value: 38, Total: ptr(200)}}))()
	f.ok(f.core.Put(at(time.Second), "b", "files", Update{Source: "z", Input: SetProgress{Value: 40, Total: ptr(200)}}))()
	f.ok(f.core.Put(at(time.Second), "b", "count", Update{Source: "a", Size: "wide", Input: SetCounter{Value: 3}}))()
	f.ok(f.core.Put(at(time.Second), "b", "state", Update{Source: "a", Input: SetStatus{State: "blocked", Text: "x"}}))()
	f.ok(f.core.Put(at(time.Second), "a", "note", Update{Source: "a", Input: SetText{Value: "<b>"}}))()
	f.ok(f.core.Log(at(time.Second), "b", LogInput{Source: "a", Text: "Parsed"}))()

	got, err := json.Marshal(f.core.Snapshot(at(2 * time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"run":"","seq":10,"server_time":"2026-12-26T11:00:02Z","stale_seconds":600,"tabs":[
{"name":"a","sources":[{"name":"a","last_seen":"2026-12-26T11:00:01Z","ended":false}],
"registers":[{"name":"note","type":"text","order":1,"size":null,"source":"a","updated":"2026-12-26T11:00:01Z","value":{"value":"\u003cb\u003e"},"samples":[]}],
"log":[]},
{"name":"b","sources":[{"name":"a","last_seen":"2026-12-26T11:00:01Z","ended":false},{"name":"z","last_seen":"2026-12-26T11:00:01Z","ended":false}],
"registers":[
{"name":"files","type":"progress","order":1,"size":null,"source":"z","updated":"2026-12-26T11:00:01Z","value":{"value":40,"total":200},"samples":[["2026-12-26T11:00:00Z",38],["2026-12-26T11:00:01Z",40]]},
{"name":"count","type":"counter","order":2,"size":"wide","source":"a","updated":"2026-12-26T11:00:01Z","value":{"value":3},"samples":[["2026-12-26T11:00:01Z",3]]},
{"name":"state","type":"status","order":3,"size":null,"source":"a","updated":"2026-12-26T11:00:01Z","value":{"state":"blocked","text":"x"},"samples":[]}],
"log":[{"id":1,"time":"2026-12-26T11:00:01Z","source":"a","level":"info","text":"Parsed"}]}]}`
	equal(t, "snapshot", string(got), strings.ReplaceAll(want, "\n", ""))
	equal(t, "tab names", f.core.TabNames(), []string{"a", "b"})

	empty, err := json.Marshal(New(time.Second).Snapshot(start))
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "empty", string(empty), `{"run":"","seq":0,"server_time":"2026-12-26T11:00:00Z","stale_seconds":1,"tabs":[]}`)
	if New(0).TabNames() == nil {
		t.Error("TabNames is nil; it must encode as []")
	}
}

func TestEventShapes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "r", SetText{Value: "v"})()
	f.log(0, "line")()
	f.ok(f.core.RemoveRegister(at(0), "t", "r", Seen{}))()
	f.ok(f.core.ClearLog(at(0), "t", Seen{}))()
	f.ok(f.core.RemoveTab(at(0), "t", Seen{}))()
	want := []string{
		`{"seq":1,"kind":"register","tab":"t","register":{"name":"r","type":"text","order":1,"size":null,"source":"s","updated":"2026-12-26T11:00:00Z","value":{"value":"v"},"samples":[]}}`,
		`{"seq":2,"kind":"source","tab":"t","source":{"name":"s","last_seen":"2026-12-26T11:00:00Z","ended":false}}`,
		`{"seq":3,"kind":"log","tab":"t","log":{"id":1,"time":"2026-12-26T11:00:00Z","source":"s","level":"info","text":"line"}}`,
		`{"seq":4,"kind":"register_removed","tab":"t","name":"r"}`,
		`{"seq":5,"kind":"log_cleared","tab":"t"}`,
		`{"seq":6,"kind":"tab_removed","tab":"t"}`,
	}
	got := []string{}
	for _, e := range f.events {
		text, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(text))
	}
	equal(t, "events", got, want)
}

func TestValueRules(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 501)
	for _, tc := range []struct {
		rule  string
		input Input
		want  Value
		warn  []string
	}{
		{"total default", SetProgress{Value: 40}, Progress{40, 100}, nil},
		{"value at total", SetProgress{Value: 200, Total: ptr(200)}, Progress{200, 200}, nil},
		{"value above total", SetProgress{Value: 101}, Progress{100, 100}, []string{"101"}},
		{"value below 0", SetProgress{Value: -1}, Progress{0, 100}, []string{"-1"}},
		{"total 0", SetProgress{Total: ptr(0)}, Progress{0, 0}, nil},
		{"total 0 with a value", SetProgress{Value: 5, Total: ptr(0)}, Progress{0, 0}, []string{"value 5"}},
		{"total below 0", SetProgress{Value: 5, Total: ptr(-3)}, Progress{0, 0}, []string{"total -3", "value 5"}},
		{"counter set", SetCounter{Value: -2}, Counter{-2}, nil},
		{"counter inc from 0", IncCounter{By: ptr(2)}, Counter{2}, nil},
		{"counter inc default", IncCounter{}, Counter{1}, nil},
		{"status", SetStatus{State: "ok"}, Status{"ok", ""}, nil},
		{"status case", SetStatus{State: "Blocked"}, Status{"blocked", ""}, []string{`send "blocked"`}},
		{"status text", SetStatus{State: "ok", Text: long}, Status{"ok", long[:1000]}, []string{"501 to 500"}},
		{"text at limit", SetText{Value: long[:1000]}, Text{long[:1000]}, nil},
		{"text cut", SetText{Value: long}, Text{long[:1000]}, []string{"501 to 500"}},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.put(0, "r", tc.input)(tc.warn...)
			equal(t, "value", f.register("r").Value, tc.want)
			equal(t, "type", f.register("r").Type, tc.want.typeName())
		})
	}
}

func TestEachStateIsPermitted(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, state := range []string{"idle", "running", "ok", "warn", "error", "blocked"} {
		f.put(0, "r", SetStatus{State: state})()
	}
}

func TestRejectedUpdatesChangeNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "count", SetCounter{Value: math.MaxFloat64})()
	f.put(time.Millisecond, "count", SetCounter{Value: math.MaxFloat64})()
	before := f.core.Snapshot(start)
	put := func(tab, register, source string, input Input) string {
		t.Helper()
		// The time is late, so pending events are due. They must stay pending.
		return f.rejected(f.core.Put(at(time.Hour), tab, register, Update{Source: source, Input: input}))
	}
	nan, inf := math.NaN(), math.Inf(1)
	for _, input := range []Input{
		SetProgress{Value: nan},
		SetProgress{Value: inf},
		SetProgress{Total: &nan},
		SetProgress{Total: &inf},
		SetCounter{Value: nan},
		SetCounter{Value: -inf},
		IncCounter{By: &nan},
		IncCounter{By: &inf},
		SetStatus{},
		nil,
	} {
		put("t", "count", "s", input)
		put("new", "count", "s", input)
	}
	put("t", "count", "s", IncCounter{By: ptr(math.MaxFloat64)})
	message := put("t", "count", "s", SetStatus{State: "Done"})
	if !strings.Contains(message, "idle, running, ok, warn, error, blocked") {
		t.Errorf("%q does not give the permitted states", message)
	}
	put("/", "r", "s", SetText{})
	put("t", "..", "s", SetText{})
	put("t", "r", " ", SetText{})
	f.rejected(f.core.Log(at(time.Hour), "", LogInput{Source: "s"}))
	f.rejected(f.core.Log(at(time.Hour), "t", LogInput{Source: "é"}))
	f.rejected(f.core.End(at(time.Hour), "", "s"))
	f.rejected(f.core.End(at(time.Hour), "t", "é"))
	f.rejected(f.core.RemoveRegister(at(time.Hour), "", "r", Seen{}))
	f.rejected(f.core.RemoveRegister(at(time.Hour), "t", "", Seen{}))
	f.rejected(f.core.ClearLog(at(time.Hour), "", Seen{}))
	f.rejected(f.core.RemoveTab(at(time.Hour), "", Seen{}))
	equal(t, "state", f.core.Snapshot(start), before)
}

func TestCorrectedNamesAreOneRegister(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Put(at(0), "My Tab", "My_Reg", Update{Source: "Me", Input: IncCounter{}}))(`"my-tab"`, `"my-reg"`, `"me"`)
	f.ok(f.core.Put(at(0), "my-tab", "my-reg", Update{Source: "me", Input: IncCounter{}}))()
	equal(t, "value", f.tab("my-tab").Registers[0].Value, Value(Counter{2}))
	f.ok(f.core.RemoveRegister(at(0), "My Tab", "My Reg", Seen{}))(`"my-tab"`, `"my-reg"`)
	equal(t, "registers", len(f.tab("my-tab").Registers), 0)
}

func TestT15LongTabName(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Put(at(0), strings.Repeat("x", 80), "r", Update{Source: "s", Input: SetText{}}))("64")
	equal(t, "tabs", f.core.TabNames(), []string{strings.Repeat("x", 64)})
}

func TestT4TypeChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "r", SetProgress{Value: 5})()
	f.put(0, "other", SetText{})()
	f.put(time.Second, "r", IncCounter{})(`from "progress" to "counter"`)
	r := f.register("r")
	equal(t, "an inc after a type change starts from 0", r.Value, Value(Counter{1}))
	equal(t, "order", r.Order, uint64(1))
	equal(t, "samples", r.Samples, []Sample{{at(time.Second), 1}})
	f.put(2*time.Second, "r", SetText{Value: "x"})(`from "counter" to "text"`)
	equal(t, "samples of text", f.register("r").Samples, []Sample{})
	f.put(3*time.Second, "r", SetText{Value: "y"})()
}

func TestUpdateReplacesOptionalFields(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Put(at(0), "t", "r", Update{Source: "a", Size: "large", Input: SetProgress{Value: 150, Total: ptr(200)}}))()
	equal(t, "size", f.register("r").Size, Size("large"))
	f.ok(f.core.Put(at(time.Second), "t", "r", Update{Source: "b", Input: SetProgress{Value: 50}}))()
	r := f.register("r")
	equal(t, "size", r.Size, Size(""))
	equal(t, "source", r.Source, "b")
	equal(t, "updated", r.Updated, at(time.Second))
	equal(t, "value", r.Value, Value(Progress{50, 100}))
	f.ok(f.core.Put(at(time.Second), "t", "r", Update{Source: "b", Size: "Huge", Input: SetProgress{}}))(`"Huge"`)
	equal(t, "unknown size", f.register("r").Size, Size(""))
	for _, size := range []string{"small", "medium", "large", "wide"} {
		f.ok(f.core.Put(at(time.Second), "t", "r", Update{Source: "b", Size: size, Input: SetProgress{}}))()
	}
}

func TestSamples(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for i := range 65 {
		f.put(time.Duration(i)*time.Second, "r", SetCounter{Value: float64(i)})()
	}
	samples := f.register("r").Samples
	equal(t, "length", len(samples), 60)
	equal(t, "first", samples[0], Sample{at(5 * time.Second), 5})
	equal(t, "last", samples[59], Sample{at(64 * time.Second), 64})
}

func TestSnapshotAndEventsShareNoMemory(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "r", SetCounter{Value: 1})()
	f.log(0, "x")()
	want := f.core.Snapshot(start)
	got := f.core.Snapshot(start)
	got.Tabs[0].Registers[0].Samples[0].Value = 9
	got.Tabs[0].Registers[0].Name = "changed"
	got.Tabs[0].Log[0].Text = "changed"
	got.Tabs[0].Sources[0].Name = "changed"
	for _, e := range f.events {
		switch e.Kind {
		case KindRegister:
			e.Register.Samples[0].Value = 9
			e.Register.Name = "changed"
		case KindLog:
			e.Log.Text = "changed"
		case KindSource:
			e.Source.Name = "changed"
		}
	}
	equal(t, "state", f.core.Snapshot(start), want)
}

func TestSources(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Put(at(0), "t", "r", Update{Input: SetText{}}))(`"unknown"`)
	f.ok(f.core.Log(at(time.Second), "t", LogInput{}))(`"unknown"`)
	f.log(2*time.Second, "x")()
	f.ok(f.core.Log(at(3*time.Second), "u", LogInput{Source: "s"}))()
	equal(t, "sources", f.tab("t").Sources, []Source{{"s", at(2 * time.Second), false}, {"unknown", at(time.Second), false}})
	equal(t, "one time for each tab", f.tab("u").Sources, []Source{{"s", at(3 * time.Second), false}})
}

func TestEndThenUpdate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "r", SetText{})()
	f.log(time.Second, "x")()
	f.take()
	f.ok(f.core.End(at(2*time.Second), "t", "s"))()
	equal(t, "end", f.take(), []string{"source t s 1s true"})
	f.ok(f.core.End(at(3*time.Second), "t", "s"))()
	equal(t, "a second end changes nothing", f.take(), []string{})
	f.put(4*time.Second, "r", SetText{})()
	equal(t, "update", f.take(), []string{"register t r {}", "source t s 4s false"})

	// The end and the next line are in one interval: only the newest goes.
	f.ok(f.core.End(at(4*time.Second), "t", "s"))()
	f.log(4*time.Second, "y")()
	equal(t, "pending", f.take(), []string{"log t y"})
	f.tick(4*time.Second + eventInterval)
	equal(t, "newest", f.take(), []string{"source t s 4s false"})
}

func TestEndFromUnknownSource(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.End(at(0), "t", "s"))(`no tab "t"`)
	equal(t, "tabs", f.core.TabNames(), []string{})
	f.put(0, "r", SetText{})()
	f.take()
	f.ok(f.core.End(at(0), "t", "other"))(`no source "other"`)
	f.ok(f.core.End(at(0), "t", ""))(`send a "source"`, `no source "unknown"`)
	equal(t, "events", f.take(), []string{})
	equal(t, "sources", len(f.tab("t").Sources), 1)
}

func TestLogRules(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.Log(at(0), "t", LogInput{Source: "s", Text: strings.Repeat("é", 2001)}))("2001 to 2000")
	for _, level := range []string{"info", "warn", "error"} {
		f.ok(f.core.Log(at(0), "t", LogInput{Source: "s", Level: level, Text: strings.Repeat("é", 2000)}))()
	}
	f.ok(f.core.Log(at(0), "t", LogInput{Source: "s", Level: "debug"}))(`"debug"`)
	levels := []string{}
	for i, line := range f.tab("t").Log {
		levels = append(levels, line.Level)
		equal(t, "id", line.ID, uint64(i+1))
		if i < 4 {
			equal(t, "bytes", len(line.Text), 4000)
		}
	}
	equal(t, "levels", levels, []string{"info", "info", "warn", "error", "info"})
}

func TestLogKeeps500Lines(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for i := range 510 {
		f.log(time.Duration(i)*time.Second, "x")()
	}
	lines := f.tab("t").Log
	equal(t, "length", len(lines), 500)
	equal(t, "first", lines[0].ID, uint64(11))
	equal(t, "last", lines[499].ID, uint64(510))
}

const (
	discardWarning = "The log line was discarded"
	discardLine    = "Log lines discarded: %d. The limit is 20 lines each second."
)

func (f *fixture) flood(d time.Duration, discarded int) {
	f.Helper()
	for range MaxLinesInSecond {
		f.log(d, "x")()
	}
	for range discarded {
		f.log(d, "lost")(discardWarning)
	}
}

func TestLogLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.flood(0, 2)
	f.log(time.Second-1, "lost")(discardWarning)
	f.ok(f.core.Log(at(0), "t", LogInput{Source: "other", Text: "x"}))()
	f.ok(f.core.Log(at(0), "u", LogInput{Source: "s", Text: "x"}))()
	f.take()

	f.tick(time.Second - 1)
	if got := f.take(); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "log") }) {
		t.Errorf("a line was added before the second ended: %q", got)
	}
	f.tick(time.Second)
	equal(t, "summary", slices.DeleteFunc(f.take(), func(s string) bool { return strings.HasPrefix(s, "source") }),
		[]string{"log t " + fmt.Sprintf(discardLine, 3)})
	lines := f.tab("t").Log
	last := lines[len(lines)-1]
	equal(t, "level and source", last.Level+" "+last.Source, "warn s")
	equal(t, "time", last.Time, at(time.Second))

	// The summary is not counted in the limit of the next second.
	f.flood(time.Second, 1)
	// A new line that comes before the tick goes after the summary.
	f.take()
	f.log(2*time.Second, "next")()
	equal(t, "sequence", slices.DeleteFunc(f.take(), func(s string) bool { return strings.HasPrefix(s, "source") }),
		[]string{"log t " + fmt.Sprintf(discardLine, 1), "log t next"})
}

func TestLogSecondStartsWithItsFirstLine(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.log(0, "x")()
	f.flood(1900*time.Millisecond, 0)
	f.log(2800*time.Millisecond, "lost")(discardWarning)
	f.log(2900*time.Millisecond, "x")()
}

func TestClearLogKeepsTheDiscardedCount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.flood(0, 1)
	f.ok(f.core.ClearLog(at(0), "t", Seen{}))()
	equal(t, "log", len(f.tab("t").Log), 0)
	f.tick(time.Second)
	equal(t, "log", len(f.tab("t").Log), 1)
}

func TestCoalescing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if _, ok := f.core.NextDue(); ok {
		t.Error("an empty state has work that is due")
	}
	f.put(0, "r", SetCounter{Value: 0})()
	f.take()
	for i := 1; i <= 100; i++ { // One update each millisecond.
		f.put(time.Duration(i)*time.Millisecond, "r", SetCounter{Value: float64(i)})()
	}
	equal(t, "held", f.take(), []string{})
	due, ok := f.core.NextDue()
	equal(t, "due", due, at(eventInterval))
	equal(t, "ok", ok, true)
	f.tick(eventInterval - 1)
	equal(t, "early", f.take(), []string{})
	f.tick(eventInterval)
	equal(t, "newest", f.take(), []string{"register t r {100}", "source t s 100ms false"})
	if due, ok := f.core.NextDue(); ok {
		t.Errorf("work is due at %v after all events were sent", due)
	}
	// A different register has its own limit.
	f.put(eventInterval, "q", SetText{})()
	equal(t, "own limit", f.take(), []string{"register t q {}"})
}

func TestFiveEventsEachSecond(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	times := []time.Duration{}
	for d := time.Duration(0); d < 3*time.Second; d += 7 * time.Millisecond {
		f.tick(d)
		f.put(d, "r", SetCounter{Value: 1})()
		for _, event := range f.take() {
			if strings.HasPrefix(event, "source") {
				times = append(times, d)
			}
		}
	}
	for i := 5; i < len(times); i++ {
		if times[i]-times[i-5] < time.Second {
			t.Errorf("6 events from %v to %v", times[i-5], times[i])
		}
	}
	if len(times) < 14 {
		t.Errorf("only %d events in 3 seconds", len(times))
	}
}

func TestRemoveRegisterWhileAnEventIsPending(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "r", SetCounter{Value: 1})()
	f.put(0, "q", SetText{})()
	f.put(0, "r", SetCounter{Value: 2})()
	f.take()
	f.ok(f.core.RemoveRegister(at(1), "t", "r", Seen{}))()
	equal(t, "removed", f.take(), []string{"register_removed t r"})
	f.tick(eventInterval)
	equal(t, "no event for a removed register", f.take(), []string{})

	f.put(eventInterval, "r", IncCounter{})()
	equal(t, "created again", f.take()[0], "register t r {1}")
	r := f.register("r")
	equal(t, "a new order", r.Order, uint64(3))
	equal(t, "samples", len(r.Samples), 1)
	f.ok(f.core.RemoveRegister(at(time.Second), "t", "no", Seen{}))(`no register "no"`)
	f.ok(f.core.RemoveRegister(at(time.Second), "no", "r", Seen{}))(`no tab "no"`)
}

func TestRemoveTabWithPendingWork(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.flood(0, 3)
	f.put(0, "r", SetCounter{Value: 1})()
	f.put(0, "r", SetCounter{Value: 2})()
	f.take()
	f.ok(f.core.RemoveTab(at(1), "t", Seen{}))()
	equal(t, "removed", f.take(), []string{"tab_removed t"})
	f.tick(time.Second)
	equal(t, "no more events", f.take(), []string{})
	equal(t, "tabs", f.core.TabNames(), []string{})
	if due, ok := f.core.NextDue(); ok {
		t.Errorf("work is due at %v for a removed tab", due)
	}

	f.put(time.Second, "r", IncCounter{})()
	equal(t, "created again", f.take(), []string{"register t r {1}", "source t s 1s false"})
	equal(t, "order", f.register("r").Order, uint64(1))
	f.log(time.Second, "x")()
	equal(t, "ids are not used again", f.tab("t").Log[0].ID, uint64(21))
}

func TestRemovalOfNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.ok(f.core.RemoveTab(at(0), "t", Seen{}))(`no tab "t"`)
	f.ok(f.core.ClearLog(at(0), "t", Seen{}))(`no tab "t"`)
	f.put(0, "r", SetText{})()
	f.take()
	f.ok(f.core.ClearLog(at(0), "t", Seen{}))()
	equal(t, "an empty log gives no event", f.take(), []string{})
}

func TestCapitalLettersInLevelAndSize(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{"ERROR": "error", "Warn": "warn", "INFO": "info", "FATAL": "info"} {
		if got, warnings := correctLevel(raw); got != want || len(warnings) != 1 {
			t.Errorf("correctLevel(%q) = %q, %q, want %q and one warning", raw, got, warnings, want)
		}
	}
	for raw, want := range map[string]Size{"Wide": "wide", "HUGE": ""} {
		if got, warnings := correctSize(raw); got != want || len(warnings) != 1 {
			t.Errorf("correctSize(%q) = %q, %q, want %q and one warning", raw, got, warnings, want)
		}
	}
}

func TestLimitsOnNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	put := func(tab, register, source string) ([]Event, []string, error) {
		return f.core.Put(at(0), tab, register, Update{Source: source, Input: SetText{Value: "x"}})
	}
	for i := range MaxRegisters {
		f.ok(put("t", fmt.Sprintf("r%d", i), "s"))()
	}
	for i := range MaxSources - 1 {
		f.ok(f.core.Log(at(0), "t", LogInput{Source: fmt.Sprintf("s%d", i), Text: "x"}))()
	}
	for i := range MaxTabs - 1 {
		f.ok(put(fmt.Sprintf("t%d", i), "r", "s"))()
	}
	for want, change := range map[string]func() ([]Event, []string, error){
		"registers": func() ([]Event, []string, error) { return put("t", "more", "s") },
		"sources":   func() ([]Event, []string, error) { return put("t", "r1", "more") },
		"tabs":      func() ([]Event, []string, error) { return put("more", "r", "s") },
		"already":   func() ([]Event, []string, error) { return f.core.Log(at(0), "t", LogInput{Source: "more"}) },
	} {
		before := f.core.Snapshot(at(0))
		if message := f.rejected(change()); !strings.Contains(message, want) {
			t.Errorf("message = %q, want %q", message, want)
		}
		if !reflect.DeepEqual(before, f.core.Snapshot(at(0))) {
			t.Errorf("a rejected update changed the state (%s)", want)
		}
	}
	// What exists always continues, and a removal makes room.
	f.ok(put("t", "r1", "s1"))()
	f.ok(f.core.RemoveRegister(at(0), "t", "r1", Seen{}))()
	f.ok(put("t", "more", "s"))()
}

func TestFirstSourceEventAtTimeZero(t *testing.T) {
	t.Parallel()
	events, _, err := New(time.Minute).Put(time.Time{}, "t", "r", Update{Source: "s", Input: SetCounter{}})
	if err != nil || len(events) != 2 || events[1].Kind != KindSource {
		t.Errorf("events = %+v, err = %v, want a register and a source event", events, err)
	}
}

func TestSourceEviction(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.put(0, "keep", SetText{})()
	f.ok(f.core.End(at(0), "t", "s"))()
	putLog := func(d time.Duration, source string) {
		f.Helper()
		f.ok(f.core.Log(at(d), "t", LogInput{Source: source, Text: "keep the log"}))()
	}
	putLog(0, "active")
	for _, source := range []string{"z", "a"} {
		putLog(time.Millisecond, source)
		f.ok(f.core.End(at(time.Millisecond), "t", source))()
	}
	putLog(2*time.Millisecond, "newer")
	f.ok(f.core.End(at(2*time.Millisecond), "t", "newer"))()
	for i := range MaxSources - 5 {
		putLog(2*time.Millisecond, fmt.Sprintf("fill-%d", i))
	}
	for i := range MaxRegisters - 1 {
		f.put(2*time.Millisecond, fmt.Sprintf("r%d", i), SetText{})()
	}
	f.ok(f.core.End(at(2*time.Millisecond), "t", "s"))()
	f.take()

	now := at(3 * time.Millisecond)
	before := f.core.Snapshot(now)
	f.rejected(f.core.Put(now, "t", "keep", Update{Source: "incoming", Input: TimerAction{Action: "bad"}}))
	equal(t, "rejected updates leave the sources alone", f.core.Snapshot(now), before)

	f.ok(f.core.Put(now, "t", "keep", Update{Source: "incoming", Input: SetText{}}))()
	// s was still a register's source when the update needed room.
	var removed []string
	after := f.tab("t")
	for _, s := range before.Tabs[0].Sources {
		if !slices.ContainsFunc(after.Sources, func(current Source) bool { return current.Name == s.Name }) {
			removed = append(removed, s.Name)
		}
	}
	equal(t, "eviction", removed, []string{"a"})
	equal(t, "number of sources", len(after.Sources), MaxSources)
	equal(t, "log stays", after.Log, before.Tabs[0].Log)

	f.take()
	f.tick(time.Second)
	if events := f.take(); slices.ContainsFunc(events, func(event string) bool { return strings.HasPrefix(event, "source t a ") }) {
		t.Errorf("a dropped source still sent its pending end: %v", events)
	}
}

func TestSourceEvictionKeepsDiscardedLogCount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.flood(0, 3)
	f.ok(f.core.End(at(0), "t", "s"))()
	for i := range MaxSources {
		f.ok(f.core.Log(at(1), "t", LogInput{Source: fmt.Sprintf("fill-%d", i), Text: "fill"}))()
	}
	log := f.tab("t").Log
	equal(t, "discarded count before the new log", log[len(log)-2].Text, fmt.Sprintf(discardLine, 3))
	equal(t, "warning source and level", log[len(log)-2].Source+"/"+log[len(log)-2].Level, "s/warn")
	f.take()
	f.tick(time.Second)
	equal(t, "no second warning", f.take(), []string{})
}

func TestFullTabMakesRoomForARegister(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	put := func(d time.Duration, register, source string) ([]Event, []string, error) {
		return f.core.Put(at(d), "t", register, Update{Source: source, Input: SetText{}})
	}
	f.ok(put(0, "live", "live"))()
	f.ok(put(1*time.Second, "killed", "killed"))()
	f.ok(put(2*time.Second, "done", "done"))()
	f.ok(f.core.End(at(2*time.Second), "t", "done"))()
	for i := range MaxRegisters - 3 {
		f.ok(put(3*time.Second, fmt.Sprintf("r%d", i), "live"))()
	}
	has := func(name string) bool {
		return slices.ContainsFunc(f.tab("t").Registers, func(r Register) bool { return r.Name == name })
	}

	f.rejected(put(4*time.Second, "new0", "done")) // It works again and keeps what it has.
	f.take()
	f.ok(put(4*time.Second, "new1", "live"))()
	if has("done") || !has("killed") || !has("live") {
		t.Error("the register of the source that ended must go, and no other")
	}
	if events := f.take(); !slices.ContainsFunc(events, func(e string) bool { return strings.Contains(e, "done") }) {
		t.Errorf("no event for the removal: %v", events)
	}
	f.rejected(put(5*time.Second, "new2", "live"))
	week := abandoned + 2*time.Second
	f.ok(put(week, "live", "live"))() // live is not silent.
	f.ok(put(week, "new2", "live"))()
	if has("killed") || !has("new2") {
		t.Error("the register of a source that is silent for a week must go")
	}
	f.rejected(put(week, "new3", "live"))
}
