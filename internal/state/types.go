package state

import (
	"encoding/json"
	"fmt"
	"time"
)

// Snapshot is the full state, in the JSON shape of SPEC.md section 8.3. It
// contains all changes up to Seq. It shares no memory with the Core.
type Snapshot struct {
	Run          string    `json:"run"`
	Seq          uint64    `json:"seq"`
	ServerTime   time.Time `json:"server_time"`
	StaleSeconds float64   `json:"stale_seconds"`
	Tabs         []Tab     `json:"tabs"`
}

// Seen says which Snapshot a user saw. Seq alone is not sufficient, because it
// starts again when the server does.
type Seen struct {
	Run string
	Seq uint64
}

// Tab is one tab of a Snapshot.
type Tab struct {
	Name      string     `json:"name"`
	Sources   []Source   `json:"sources"`   // In the sequence of their names.
	Registers []Register `json:"registers"` // In the sequence of Order.
	Log       []LogLine  `json:"log"`       // In the sequence of ID.
}

// Source is a writer in one tab.
type Source struct {
	Name     string    `json:"name"`
	LastSeen time.Time `json:"last_seen"`
	Ended    bool      `json:"ended"`
}

// Register is a named value in a tab.
type Register struct {
	Name    string    `json:"name"`
	Type    string    `json:"type"`
	Order   uint64    `json:"order"`
	Size    Size      `json:"size"`
	Source  string    `json:"source"`
	Updated time.Time `json:"updated"`
	Value   Value     `json:"value"`
	Samples []Sample  `json:"samples"` // Oldest first; only progress and counter have samples.
}

// LogLine is one line in the log of a tab. While the server operates, an ID is
// never used again, also not in a different tab. After a restart, the IDs
// continue from the newest line that was stored.
type LogLine struct {
	ID     uint64    `json:"id"`
	Time   time.Time `json:"time"`
	Source string    `json:"source"`
	Level  string    `json:"level"`
	Text   string    `json:"text"`
}

// Size is the size of a register. The empty size encodes as null.
type Size string

// MarshalJSON implements json.Marshaler.
func (s Size) MarshalJSON() ([]byte, error) {
	if s == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(s))
}

// Sample is one earlier value of a register. It encodes as [time, value].
type Sample struct {
	Time  time.Time
	Value float64
}

// MarshalJSON implements json.Marshaler.
func (s Sample) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{s.Time, s.Value})
}

// Value is the value of a register.
type Value interface {
	typeName() string
	// sample gives the number to keep as a sample, if the type has samples.
	sample() (float64, bool)
}

// Progress is the value of a progress register.
type Progress struct {
	Value float64 `json:"value"`
	Total float64 `json:"total"`
}

// Counter is the value of a counter register.
type Counter struct {
	Value float64 `json:"value"`
}

// Status is the value of a status register.
type Status struct {
	State string `json:"state"`
	Text  string `json:"text"`
}

// Timer is an elapsed time with a start time while it runs.
type Timer struct {
	Running   bool      `json:"running"`
	Started   time.Time `json:"started,omitzero"`
	ElapsedMS int64     `json:"elapsed_ms"`
}

// Countdown is a deadline.
type Countdown struct {
	Deadline time.Time `json:"deadline"`
}

// Text is the value of a text register.
type Text struct {
	Value string `json:"value"`
}

// ParseValue reads the JSON of a Value of the given register type.
func ParseValue(typeName string, raw []byte) (Value, error) {
	switch typeName {
	case Progress{}.typeName():
		return parse[Progress](raw)
	case Counter{}.typeName():
		return parse[Counter](raw)
	case Status{}.typeName():
		return parse[Status](raw)
	case Timer{}.typeName():
		return parse[Timer](raw)
	case Countdown{}.typeName():
		return parse[Countdown](raw)
	case Text{}.typeName():
		return parse[Text](raw)
	}
	return nil, fmt.Errorf("the register type %q is not known", typeName)
}

func parse[V Value](raw []byte) (Value, error) {
	var value V
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func (Progress) typeName() string  { return "progress" }
func (Counter) typeName() string   { return "counter" }
func (Status) typeName() string    { return "status" }
func (Timer) typeName() string     { return "timer" }
func (Countdown) typeName() string { return "countdown" }
func (Text) typeName() string      { return "text" }

func (v Progress) sample() (float64, bool) { return v.Value, true }
func (v Counter) sample() (float64, bool)  { return v.Value, true }
func (Status) sample() (float64, bool)     { return 0, false }
func (Timer) sample() (float64, bool)      { return 0, false }
func (Countdown) sample() (float64, bool)  { return 0, false }
func (Text) sample() (float64, bool)       { return 0, false }

// Kind is the kind of an Event.
type Kind string

// The event kinds of SPEC.md section 8.4.
const (
	KindRegister        Kind = "register"
	KindRegisterRemoved Kind = "register_removed"
	KindLog             Kind = "log"
	KindLogCleared      Kind = "log_cleared"
	KindSource          Kind = "source"
	KindTabRemoved      Kind = "tab_removed"
)

// Event is one change. Seq increases by 1 for each event.
//
// A reader applies it like this. An event for a tab that the reader does not
// have creates the tab. A register or a source replaces the one with the same
// name. A log line goes to the end, and only the last MaxLogLines stay.
//
// All subscribers get the same Event, so treat it as read-only. It shares no
// memory with the Core.
type Event struct {
	Seq      uint64    `json:"seq"`
	Kind     Kind      `json:"kind"`
	Tab      string    `json:"tab"`
	Name     string    `json:"name,omitempty"`     // KindRegisterRemoved: the register name.
	Register *Register `json:"register,omitempty"` // KindRegister.
	Log      *LogLine  `json:"log,omitempty"`      // KindLog.
	Source   *Source   `json:"source,omitempty"`   // KindSource.
}
