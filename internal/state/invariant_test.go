package state

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

type object = map[string]any

// page applies snapshots and events as the web page does: it knows only the
// JSON, and not the Go types.
type page struct {
	seq  float64
	tabs map[string]*pageTab
}

type pageTab struct {
	registers, sources object
	log                []any
}

func decode(t *testing.T, v any) object {
	t.Helper()
	text, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out object
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func newPage(t *testing.T, snapshot Snapshot) *page {
	t.Helper()
	in := decode(t, snapshot)
	p := &page{seq: in["seq"].(float64), tabs: map[string]*pageTab{}}
	for _, item := range in["tabs"].([]any) {
		tab := item.(object)
		out := p.tab(tab["name"].(string))
		for _, r := range tab["registers"].([]any) {
			out.registers[r.(object)["name"].(string)] = r
		}
		for _, s := range tab["sources"].([]any) {
			out.sources[s.(object)["name"].(string)] = s
		}
		out.log = tab["log"].([]any)
	}
	return p
}

func (p *page) tab(name string) *pageTab {
	if p.tabs[name] == nil {
		p.tabs[name] = &pageTab{registers: object{}, sources: object{}, log: []any{}}
	}
	return p.tabs[name]
}

func (p *page) apply(t *testing.T, event object) {
	t.Helper()
	if event["seq"].(float64) != p.seq+1 {
		t.Fatalf("event %v after %v", event["seq"], p.seq)
	}
	p.seq++
	name := event["tab"].(string)
	switch Kind(event["kind"].(string)) {
	case KindRegister:
		r := event["register"].(object)
		p.tab(name).registers[r["name"].(string)] = r
	case KindSource:
		s := event["source"].(object)
		p.tab(name).sources[s["name"].(string)] = s
	case KindLog:
		tab := p.tab(name)
		tab.log = append(tab.log, event["log"])
		if len(tab.log) > MaxLogLines {
			tab.log = tab.log[1:]
		}
	case KindRegisterRemoved:
		delete(p.tab(name).registers, event["name"].(string))
	case KindLogCleared:
		p.tab(name).log = []any{}
	case KindTabRemoved:
		delete(p.tabs, name)
	default:
		t.Fatalf("unknown event %v", event)
	}
}

// run makes one random history. Pages connect at random times, and at each
// quiet moment all of them must agree with a new page.
type run struct {
	*testing.T
	random *rand.Rand
	core   *Core
	now    time.Time
	pages  []*page
	recent []string
	// keepLogs prevents removals of logs and tabs, so that logs become full.
	keepLogs bool
	// sent has the times of the last events for one register or source.
	sent map[string][]time.Time
}

func (r *run) step() {
	r.Helper()
	tab := []string{"a", "a.b", "c"}[r.random.IntN(3)]
	register := []string{"p", "q"}[r.random.IntN(2)]
	source := []string{"x", "y"}[r.random.IntN(2)]
	var events []Event
	var err error
	var what string
	switch n := r.random.IntN(100); {
	case n < 45:
		input := r.input()
		what = fmt.Sprintf("put %s %s %s %#v", tab, register, source, input)
		events, _, err = r.core.Put(r.now, tab, register, Update{Source: source, Input: input})
	case n < 55:
		what = fmt.Sprintf("log %s %s", tab, source)
		events, _, err = r.core.Log(r.now, tab, LogInput{Source: source, Text: "x"})
	case n < 62, n < 72 && r.keepLogs:
		what = fmt.Sprintf("log burst %s %s", tab, source)
		for range r.random.IntN(40) {
			more, _, logErr := r.core.Log(r.now, tab, LogInput{Source: source, Text: "x"})
			events = append(events, more...)
			if logErr != nil {
				err = logErr
			}
		}
	case n < 72:
		what = fmt.Sprintf("end %s %s", tab, source)
		events, _, err = r.core.End(r.now, tab, source)
	case n < 77:
		what = fmt.Sprintf("remove %s %s", tab, register)
		events, _, err = r.core.RemoveRegister(r.now, tab, register, Seen{})
	case n < 79 && !r.keepLogs:
		what = "clear " + tab
		events, _, err = r.core.ClearLog(r.now, tab, Seen{})
	case n < 82 && !r.keepLogs:
		what = "remove " + tab
		events, _, err = r.core.RemoveTab(r.now, tab, Seen{})
	default:
		what = "tick"
		events = r.core.Tick(r.now)
	}
	r.recent = append(r.recent, fmt.Sprintf("%v %s", r.now.Sub(start), what))
	if err != nil {
		r.Fatalf("%s: %v", what, err)
	}
	r.publish(events)
}

func (r *run) input() Input {
	number := float64(r.random.IntN(50))
	choices := []Input{
		SetProgress{Value: number},
		SetCounter{Value: number},
		IncCounter{},
		IncCounter{},
		SetStatus{State: "ok"},
		TimerAction{Action: "start"},
		TimerAction{Action: "stop"},
		TimerAction{Action: "reset"},
		SetCountdown{Deadline: r.now.Add(time.Minute)},
		SetCountdown{Seconds: new(number + 0.125)},
		SetText{Value: fmt.Sprint(number)},
	}
	return choices[r.random.IntN(len(choices))]
}

func (r *run) publish(events []Event) {
	r.Helper()
	for _, event := range events {
		r.checkRate(event)
		decoded := decode(r.T, event)
		for _, p := range r.pages {
			p.apply(r.T, decoded)
		}
	}
}

// checkRate checks the limit of 5 events each second. An item that is removed
// and created again is a new item.
func (r *run) checkRate(event Event) {
	r.Helper()
	var key string
	switch event.Kind {
	case KindRegister:
		key = event.Tab + "/register/" + event.Register.Name
	case KindSource:
		key = event.Tab + "/source/" + event.Source.Name
	case KindRegisterRemoved:
		delete(r.sent, event.Tab+"/register/"+event.Name)
		return
	case KindTabRemoved:
		for _, item := range []string{"register/p", "register/q", "source/x", "source/y"} {
			delete(r.sent, event.Tab+"/"+item)
		}
		return
	default:
		return
	}
	r.sent[key] = append(r.sent[key], r.now)
	if times := r.sent[key]; len(times) == 6 {
		if times[5].Sub(times[0]) < time.Second {
			r.Fatalf("6 events for %s in one second", key)
		}
		r.sent[key] = times[1:]
	}
}

// settle runs all ticks that become due, then compares.
func (r *run) settle() {
	r.Helper()
	for range 100 {
		due, ok := r.core.NextDue()
		if !ok {
			r.compare()
			return
		}
		if due.After(r.now) {
			r.now = due
		}
		r.publish(r.core.Tick(r.now))
	}
	r.Fatal("there is always more work due")
}

func (r *run) compare() {
	r.Helper()
	want := newPage(r.T, r.core.Snapshot(r.now))
	for i, p := range r.pages {
		if !reflect.DeepEqual(p, want) {
			r.Fatalf("page %d does not agree with the state\n got %s\nwant %s\nlast steps: %q",
				i, dump(p), dump(want), r.recent[max(0, len(r.recent)-30):])
		}
	}
}

func dump(p *page) string {
	out := fmt.Sprintf("seq %v", p.seq)
	for name, tab := range p.tabs {
		out += fmt.Sprintf("\n  %s: %v %v log %d", name, tab.registers, tab.sources, len(tab.log))
	}
	return out
}

// TestSnapshotAndEventsAgree is the main promise to the page: a snapshot and
// the events after it give the same data as a later snapshot.
func TestSnapshotAndEventsAgree(t *testing.T) {
	t.Parallel()
	for seed := range uint64(20) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 1))
			r := &run{T: t, random: random, core: New(time.Minute), now: start, sent: map[string][]time.Time{}, keepLogs: seed%4 == 0}
			for range 1500 {
				// Many steps are close together; some leave work late.
				switch random.IntN(10) {
				case 0:
					r.now = r.now.Add(time.Duration(random.IntN(1500)) * time.Millisecond)
				case 1, 2, 3, 4:
					r.now = r.now.Add(time.Duration(random.IntN(60_000)) * time.Microsecond)
				}
				if random.IntN(40) == 0 {
					p := newPage(t, r.core.Snapshot(r.now))
					if len(r.pages) < 4 {
						r.pages = append(r.pages, p)
					} else {
						r.pages[random.IntN(4)] = p
					}
				}
				r.step()
				if random.IntN(60) == 0 {
					r.settle()
				}
			}
			r.settle()
			if r.keepLogs && len(r.core.tabs["a"].log) != MaxLogLines {
				t.Errorf("the log has %d lines; this run must fill it", len(r.core.tabs["a"].log))
			}
		})
	}
}
