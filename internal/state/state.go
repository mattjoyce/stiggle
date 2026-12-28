// Package state holds the tabs, registers, sources and logs of Stiggle and
// the rules that change them (SPEC.md sections 3 to 8).
//
// It is plain data. It has no locks, no goroutines and no clock: the caller
// passes the time in, and one caller at a time uses a Core. Package hub adds
// the clock and the lock.
package state

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mattjoyce/stiggle/internal/name"
)

// Limits on what a tab keeps and sends.
const (
	MaxLogLines      = 500 // For one tab.
	MaxLinesInSecond = 20  // For one source in one tab.
	MaxSamples       = 60  // For one register.

	// These stop a faulty writer that sends a new name each time from filling
	// the memory. They are approximately three times the expected quantities.
	MaxTabs      = 100
	MaxRegisters = 100 // For one tab.
	MaxSources   = 100 // For one tab.

	// eventInterval permits 5 events each second.
	eventInterval = time.Second / 5
)

// Core is the full state. Create it with New.
//
// Names are corrected here, so callers pass them as the writer sent them. The
// methods that change something return the events to publish, in sequence, and
// the warnings for the writer. The warnings are never nil. If the error is not
// nil, it is a *RejectedError, nothing changed and there are no events.
//
// The time must not go backwards from one call to the next.
type Core struct {
	// Run is different each time that a server starts. The owner sets it, because
	// it is random.
	Run string

	stale  time.Duration
	seq    uint64
	lineID uint64
	tabs   map[string]*tab
	events []Event // Made by the current call.

	// due is not later than the first pending work. Zero means that there is
	// none. It can be too early after a removal; Tick then corrects it.
	due time.Time
}

type tab struct {
	name string
	// born is the Seq of the first event of the tab, or 0 for a tab that was
	// stored.
	born      uint64
	order     uint64
	registers map[string]*register
	sources   map[string]*source
	log       []LogLine
}

type register struct {
	Register
	sent throttle
}

type source struct {
	Source
	sent throttle

	// The current second of the log limit.
	windowEnd time.Time
	lines     int
	discarded int
}

// throttle limits the events for one item. Pending means that the item has a
// newer value than its last event.
type throttle struct {
	next    time.Time
	pending bool
}

// New makes a state with the tabs that an earlier server stored, or with none.
// It shares no memory with them. The stale time is only reported to the page.
func New(stale time.Duration, stored ...Tab) *Core {
	c := &Core{stale: stale, tabs: map[string]*tab{}}
	for _, in := range stored {
		t := c.openTab(in.Name)
		t.born = 0
		for _, r := range in.Registers {
			r.Samples = slices.Clone(r.Samples)
			t.registers[r.Name] = &register{Register: r}
			t.order = max(t.order, r.Order)
		}
		for _, s := range in.Sources {
			t.sources[s.Name] = &source{Source: s}
		}
		t.log = slices.Clone(in.Log)
		for _, line := range t.log {
			c.lineID = max(c.lineID, line.ID)
		}
	}
	return c
}

// Put creates or updates a register.
func (c *Core) Put(now time.Time, tabName, registerName string, update Update) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	registerName, err = fix.apply(name.Register, registerName)
	if err != nil {
		return nil, nil, err
	}
	sourceName, err := fix.source(update.Source)
	if err != nil {
		return nil, nil, err
	}
	if update.Input == nil {
		return nil, nil, reject("The update has no value; send a \"type\" and its fields.")
	}
	var old Value
	if t := c.tabs[tabName]; t != nil && t.registers[registerName] != nil {
		old = t.registers[registerName].Value
	}
	value, warnings, err := update.Input.next(now, old)
	if err != nil {
		return nil, nil, err
	}
	fix.warn(warnings...)
	if old != nil && old.typeName() != value.typeName() {
		fix.warn(fmt.Sprintf("The type of register %q was changed from %q to %q; use a different register name if you want to keep both.",
			registerName, old.typeName(), value.typeName()))
	}
	size, warnings := correctSize(update.Size)
	fix.warn(warnings...)
	drop, err := c.room(now, tabName, registerName, sourceName)
	if err != nil {
		return nil, nil, err
	}

	// The update is accepted. Nothing after this line can fail.
	c.runDue(now)
	t := c.openTab(tabName)
	c.makeRoom(now, t, drop)
	r := t.registers[registerName]
	if r == nil {
		t.order++
		r = &register{Register: Register{Name: registerName, Order: t.order}}
		t.registers[registerName] = r
	}
	r.set(now, value)
	r.Size = size
	r.Source = sourceName
	if c.permit(&r.sent, now) {
		c.emitRegister(t, r)
	}
	c.see(now, t, sourceName)
	return c.takeEvents(), fix.result(), nil
}

// set replaces the value and keeps the samples correct.
func (r *register) set(now time.Time, value Value) {
	if r.Type != value.typeName() {
		r.Samples = nil
	}
	r.Type = value.typeName()
	r.Value = value
	r.Updated = stamp(now)
	if number, ok := value.sample(); ok {
		if len(r.Samples) == MaxSamples {
			r.Samples = slices.Delete(r.Samples, 0, 1)
		}
		r.Samples = append(r.Samples, Sample{Time: r.Updated, Value: number})
	}
}

// Log adds a log line. A line above the limit is discarded: that is not an
// error, and a warning tells the writer.
func (c *Core) Log(now time.Time, tabName string, input LogInput) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	sourceName, err := fix.source(input.Source)
	if err != nil {
		return nil, nil, err
	}
	level, warnings := correctLevel(input.Level)
	fix.warn(warnings...)
	text, warnings := cut(input.Text, MaxLogText)
	fix.warn(warnings...)
	drop, err := c.room(now, tabName, "", sourceName)
	if err != nil {
		return nil, nil, err
	}

	c.runDue(now) // This ends the previous second before a new one starts.
	t := c.openTab(tabName)
	c.makeRoom(now, t, drop)
	s := c.see(now, t, sourceName)
	if !now.Before(s.windowEnd) {
		s.windowEnd = now.Add(time.Second)
		s.lines = 0
	}
	if s.lines < MaxLinesInSecond {
		s.lines++
		c.addLine(now, t, LogLine{Source: sourceName, Level: level, Text: text})
	} else {
		s.discarded++
		c.schedule(s.windowEnd)
		fix.warn(fmt.Sprintf("The log line was discarded; send a maximum of %d log lines each second from one source.", MaxLinesInSecond))
	}
	return c.takeEvents(), fix.result(), nil
}

// End records that the work of a source is completed, and stops the timers that
// it updated last. It does not change the time of the source's last update.
func (c *Core) End(now time.Time, tabName, sourceName string) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	sourceName, err = fix.source(sourceName)
	if err != nil {
		return nil, nil, err
	}
	c.runDue(now)
	t := c.tabs[tabName]
	switch {
	case t == nil:
		fix.warn(noTab(tabName))
	case t.sources[sourceName] == nil:
		fix.warn(fmt.Sprintf("Tab %q has no source %q and nothing was changed; send the source name that you use in your updates.", tabName, sourceName))
	default:
		for _, r := range t.sortedRegisters() {
			timer, ok := r.Value.(Timer)
			if !ok || !timer.Running || r.Source != sourceName {
				continue
			}
			r.set(now, timer.stop(now))
			if c.permit(&r.sent, now) {
				c.emitRegister(t, r)
			}
		}
		s := t.sources[sourceName]
		c.changeSource(now, t, s, s.LastSeen, true)
	}
	return c.takeEvents(), fix.result(), nil
}

// RemoveRegister removes a register. If it does not exist, there is a warning.
//
// For this and the other removals, seen is the state that the user saw, or its
// zero value. If the tab is perhaps not the one in that state, but a newer one
// with the same name, the error has Replaced set.
func (c *Core) RemoveRegister(now time.Time, tabName, registerName string, seen Seen) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	registerName, err = fix.apply(name.Register, registerName)
	if err != nil {
		return nil, nil, err
	}
	if err := c.checkSeen(tabName, seen); err != nil {
		return nil, nil, err
	}
	c.runDue(now)
	t := c.tabs[tabName]
	switch {
	case t == nil:
		fix.warn(noTab(tabName))
	case t.registers[registerName] == nil:
		fix.warn(fmt.Sprintf("Tab %q has no register %q and nothing was removed; send the name of a register that exists.", tabName, registerName))
	default:
		delete(t.registers, registerName)
		c.emit(Event{Kind: KindRegisterRemoved, Tab: t.name, Name: registerName})
	}
	return c.takeEvents(), fix.result(), nil
}

// ClearLog removes all log lines of a tab. The count of discarded lines in the
// current second stays, and its line is added when that second ends.
func (c *Core) ClearLog(now time.Time, tabName string, seen Seen) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	if err := c.checkSeen(tabName, seen); err != nil {
		return nil, nil, err
	}
	c.runDue(now)
	if t := c.tabs[tabName]; t == nil {
		fix.warn(noTab(tabName))
	} else if len(t.log) > 0 {
		t.log = nil
		c.emit(Event{Kind: KindLogCleared, Tab: t.name})
	}
	return c.takeEvents(), fix.result(), nil
}

// RemoveTab removes a tab with all its contents and all its pending work.
func (c *Core) RemoveTab(now time.Time, tabName string, seen Seen) ([]Event, []string, error) {
	var fix correction
	tabName, err := fix.apply(name.Tab, tabName)
	if err != nil {
		return nil, nil, err
	}
	if err := c.checkSeen(tabName, seen); err != nil {
		return nil, nil, err
	}
	c.runDue(now)
	if c.tabs[tabName] == nil {
		fix.warn(noTab(tabName))
	} else {
		delete(c.tabs, tabName)
		c.emit(Event{Kind: KindTabRemoved, Tab: tabName})
	}
	return c.takeEvents(), fix.result(), nil
}

func (c *Core) checkSeen(tabName string, seen Seen) error {
	if t := c.tabs[tabName]; t == nil || seen == (Seen{}) || (seen.Run == c.Run && seen.Seq >= t.born) {
		return nil
	}
	return &RejectedError{Replaced: true, Reason: fmt.Sprintf(
		"Tab %q is perhaps not the one that you saw, and nothing was removed; get the state again and look at the tab.", tabName)}
}

// NextDue says when to call Tick. It is false if nothing is pending. After a
// removal the time can be too early; that Tick then gives no events.
func (c *Core) NextDue() (time.Time, bool) {
	return c.due, !c.due.IsZero()
}

// Tick does the work that is due without input: it sends the newest value of
// registers and sources, and adds the lines with the number discarded.
func (c *Core) Tick(now time.Time) []Event {
	c.runDue(now)
	return c.takeEvents()
}

// Seq is the sequence number of the last event, or 0.
func (c *Core) Seq() uint64 { return c.seq }

// Snapshot copies the full state.
func (c *Core) Snapshot(now time.Time) Snapshot {
	snapshot := Snapshot{
		Run:          c.Run,
		Seq:          c.seq,
		ServerTime:   stamp(now),
		StaleSeconds: c.stale.Seconds(),
		Tabs:         make([]Tab, 0, len(c.tabs)),
	}
	for _, t := range c.sortedTabs() {
		out := Tab{
			Name:      t.name,
			Sources:   make([]Source, 0, len(t.sources)),
			Registers: make([]Register, 0, len(t.registers)),
			Log:       append([]LogLine{}, t.log...),
		}
		for _, s := range t.sortedSources() {
			out.Sources = append(out.Sources, s.Source)
		}
		for _, r := range t.sortedRegisters() {
			out.Registers = append(out.Registers, r.copy())
		}
		snapshot.Tabs = append(snapshot.Tabs, out)
	}
	return snapshot
}

// TabNames gives the names of all tabs in sequence. It is never nil.
func (c *Core) TabNames() []string {
	names := slices.AppendSeq(make([]string, 0, len(c.tabs)), maps.Keys(c.tabs))
	slices.Sort(names)
	return names
}

// abandoned is how long a source is silent before it counts as finished: its
// writer was killed and cannot send an end message.
const abandoned = 7 * 24 * time.Hour

// drops are the names of what must go so that an update has room, or "".
type drops struct{ register, source string }

// room checks the limits without changing the state. A full tab gives the place
// of its oldest finished register or source to a new one. An empty register
// name is a log line.
func (c *Core) room(now time.Time, tabName, registerName, sourceName string) (drops, error) {
	var drop drops
	t := c.tabs[tabName]
	if t == nil {
		if len(c.tabs) >= MaxTabs {
			return drop, reject("There are already %d tabs, which is the limit; send updates to a tab that exists, or remove one.", MaxTabs)
		}
		return drop, nil
	}
	if registerName != "" && t.registers[registerName] == nil && len(t.registers) >= MaxRegisters {
		if drop.register = t.oldestFinishedRegister(now, sourceName); drop.register == "" {
			return drop, reject("Tab %q already has %d registers, which is the limit; use the same register name for each update, or remove one.", tabName, MaxRegisters)
		}
	}
	if t.sources[sourceName] == nil && len(t.sources) >= MaxSources {
		if drop.source = t.oldestFinishedSource(now, drop.register); drop.source == "" {
			return drop, reject("Tab %q already has %d sources, which is the limit; use the same source name for each update, or remove the tab.", tabName, MaxSources)
		}
	}
	return drop, nil
}

func (s *source) finished(now time.Time) bool {
	return s.Ended || now.Sub(s.LastSeen) > abandoned
}

// oldestFinishedRegister gives the register with the oldest update whose source
// is finished. The source of the update works again, so its registers stay. For
// equal times, the name decides.
func (t *tab) oldestFinishedRegister(now time.Time, updating string) string {
	var oldest *register
	for _, r := range t.registers {
		if s := t.sources[r.Source]; r.Source == updating || (s != nil && !s.finished(now)) {
			continue
		}
		if oldest == nil || cmp.Or(r.Updated.Compare(oldest.Updated), cmp.Compare(r.Name, oldest.Name)) < 0 {
			oldest = r
		}
	}
	if oldest == nil {
		return ""
	}
	return oldest.Name
}

// oldestFinishedSource gives the finished source with the oldest update that
// has no register, apart from one that goes too.
func (t *tab) oldestFinishedSource(now time.Time, without string) string {
	used := make(map[string]bool, len(t.registers))
	for _, r := range t.registers {
		if r.Name != without {
			used[r.Source] = true
		}
	}
	var oldest *source
	for _, s := range t.sources {
		if used[s.Name] || !s.finished(now) {
			continue
		}
		if oldest == nil || cmp.Or(s.LastSeen.Compare(oldest.LastSeen), cmp.Compare(s.Name, oldest.Name)) < 0 {
			oldest = s
		}
	}
	if oldest == nil {
		return ""
	}
	return oldest.Name
}

func (c *Core) makeRoom(now time.Time, t *tab, drop drops) {
	if drop.register != "" {
		delete(t.registers, drop.register)
		c.emit(Event{Kind: KindRegisterRemoved, Tab: t.name, Name: drop.register})
	}
	if s := t.sources[drop.source]; s != nil {
		// The source has no more log window after this update.
		c.addDiscarded(now, t, s)
		delete(t.sources, drop.source)
	}
}

func (c *Core) openTab(tabName string) *tab {
	t := c.tabs[tabName]
	if t == nil {
		t = &tab{name: tabName, born: c.seq + 1, registers: map[string]*register{}, sources: map[string]*source{}}
		c.tabs[tabName] = t
	}
	return t
}

// see records an update from a source.
func (c *Core) see(now time.Time, t *tab, sourceName string) *source {
	s := t.sources[sourceName]
	if s == nil {
		s = &source{Source: Source{Name: sourceName, LastSeen: stamp(now)}}
		t.sources[sourceName] = s
		c.sourceChanged(now, t, s)
		return s
	}
	c.changeSource(now, t, s, stamp(now), false)
	return s
}

func (c *Core) changeSource(now time.Time, t *tab, s *source, lastSeen time.Time, ended bool) {
	if s.LastSeen.Equal(lastSeen) && s.Ended == ended {
		return
	}
	s.LastSeen, s.Ended = lastSeen, ended
	c.sourceChanged(now, t, s)
}

func (c *Core) sourceChanged(now time.Time, t *tab, s *source) {
	if c.permit(&s.sent, now) {
		c.emitSource(t, s)
	}
}

func (c *Core) addLine(now time.Time, t *tab, line LogLine) {
	c.lineID++
	line.ID = c.lineID
	line.Time = stamp(now)
	if len(t.log) == MaxLogLines {
		t.log = slices.Delete(t.log, 0, 1)
	}
	t.log = append(t.log, line)
	c.emit(Event{Kind: KindLog, Tab: t.name, Log: &line})
}

// permit says if an event can go now. If not, the item becomes pending.
func (c *Core) permit(sent *throttle, now time.Time) bool {
	if now.Before(sent.next) {
		sent.pending = true
		c.schedule(sent.next)
		return false
	}
	sent.next = now.Add(eventInterval)
	sent.pending = false
	return true
}

func (c *Core) schedule(at time.Time) {
	if c.due.IsZero() || at.Before(c.due) {
		c.due = at
	}
}

// runDue does all work that is due and finds the time of the next work.
func (c *Core) runDue(now time.Time) {
	if c.due.IsZero() || now.Before(c.due) {
		return
	}
	c.due = time.Time{}
	for _, t := range c.sortedTabs() {
		for _, r := range t.sortedRegisters() {
			if r.sent.pending && c.permit(&r.sent, now) {
				c.emitRegister(t, r)
			}
		}
		for _, s := range t.sortedSources() {
			if s.sent.pending && c.permit(&s.sent, now) {
				c.emitSource(t, s)
			}
			c.reportDiscarded(now, t, s)
		}
	}
}

func (c *Core) reportDiscarded(now time.Time, t *tab, s *source) {
	if s.discarded == 0 {
		return
	}
	if now.Before(s.windowEnd) {
		c.schedule(s.windowEnd)
		return
	}
	c.addDiscarded(now, t, s)
}

func (c *Core) addDiscarded(now time.Time, t *tab, s *source) {
	if s.discarded == 0 {
		return
	}
	text := fmt.Sprintf("Log lines discarded: %d. The limit is %d lines each second.", s.discarded, MaxLinesInSecond)
	s.discarded = 0
	c.addLine(now, t, LogLine{Source: s.Name, Level: "warn", Text: text})
}

func (c *Core) emitRegister(t *tab, r *register) {
	register := r.copy()
	c.emit(Event{Kind: KindRegister, Tab: t.name, Register: &register})
}

func (c *Core) emitSource(t *tab, s *source) {
	source := s.Source
	c.emit(Event{Kind: KindSource, Tab: t.name, Source: &source})
}

func (c *Core) emit(event Event) {
	c.seq++
	event.Seq = c.seq
	c.events = append(c.events, event)
}

func (c *Core) takeEvents() []Event {
	events := c.events
	c.events = nil
	return events
}

func (c *Core) sortedTabs() []*tab {
	return slices.SortedFunc(maps.Values(c.tabs), func(a, b *tab) int { return cmp.Compare(a.name, b.name) })
}

func (t *tab) sortedRegisters() []*register {
	return slices.SortedFunc(maps.Values(t.registers), func(a, b *register) int { return cmp.Compare(a.Order, b.Order) })
}

func (t *tab) sortedSources() []*source {
	return slices.SortedFunc(maps.Values(t.sources), func(a, b *source) int { return cmp.Compare(a.Name, b.Name) })
}

// copy shares no memory with the register. All values are immutable.
func (r *register) copy() Register {
	out := r.Register
	out.Samples = append([]Sample{}, r.Samples...)
	return out
}

// stamp makes a time that can leave the Core: UTC, in milliseconds.
func stamp(now time.Time) time.Time {
	return now.UTC().Truncate(time.Millisecond)
}

func noTab(tabName string) string {
	return fmt.Sprintf("There is no tab %q and nothing was changed; send the name of a tab that exists.", tabName)
}
