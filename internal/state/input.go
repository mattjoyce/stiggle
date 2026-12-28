package state

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattjoyce/stiggle/internal/name"
)

// Limits on the text of a writer, in characters.
const (
	MaxValueText = 500
	MaxLogText   = 2000
)

const (
	defaultTotal = 100
	noSource     = "unknown"
)

// RejectedError says that an update was not accepted and that nothing
// changed. Its message is one sentence for the writer. Test for it with
// errors.As.
type RejectedError struct {
	Reason string
	// Replaced is true for a removal of a tab that the user did not see.
	Replaced bool
}

func (e *RejectedError) Error() string { return e.Reason }

func reject(format string, args ...any) error {
	return &RejectedError{Reason: fmt.Sprintf(format, args...)}
}

// Update is a register update. It replaces the full register value with the
// result of its input.
type Update struct {
	Source string // The name as sent; empty if the writer sent none.
	Size   string // The size as sent; empty if the writer sent none.
	Input  Input  // Necessary.
}

// LogInput is one log line from a writer.
type LogInput struct {
	Source string // The name as sent; empty if the writer sent none.
	Level  string // The level as sent; empty means info.
	Text   string
}

// Input is the part of an update that depends on the type of the register.
type Input interface {
	// next gives the new value. It must not change anything. The old value is
	// nil if the register does not exist.
	next(now time.Time, old Value) (Value, []string, error)
}

// SetProgress sets a progress register.
type SetProgress struct {
	Value float64
	Total *float64 // nil means 100.
}

// SetCounter sets a counter register to a value.
type SetCounter struct {
	Value float64
}

// IncCounter adds to a counter register. A register that does not exist, or
// that has a different type, starts from 0.
type IncCounter struct {
	By *float64 // nil means 1.
}

// SetStatus sets a status register.
type SetStatus struct {
	State string
	Text  string
}

// SetText sets a text register. An update with an unknown type is also a
// SetText, with the body of the update as its value.
type SetText struct {
	Value string
}

func (in SetProgress) next(time.Time, Value) (Value, []string, error) {
	total := float64(defaultTotal)
	if in.Total != nil {
		total = *in.Total
	}
	if !finite(in.Value) || !finite(total) {
		return nil, nil, reject("The value or the total is not a number that can be stored; send finite numbers.")
	}
	var warnings []string
	if total < 0 {
		warnings = append(warnings, fmt.Sprintf("The total %v was changed to 0; send a total of 0 or more next time.", total))
		total = 0
	}
	value := max(0, min(in.Value, total))
	if value != in.Value {
		warnings = append(warnings, fmt.Sprintf("The value %v was changed to %v; send a value from 0 to the total (%v) next time.",
			in.Value, value, total))
	}
	return Progress{Value: value, Total: total}, warnings, nil
}

func (in SetCounter) next(time.Time, Value) (Value, []string, error) {
	if !finite(in.Value) {
		return nil, nil, reject("The counter value is not a number that can be stored; send a finite number in \"set\".")
	}
	return Counter(in), nil, nil
}

func (in IncCounter) next(_ time.Time, old Value) (Value, []string, error) {
	by := 1.0
	if in.By != nil {
		by = *in.By
	}
	counter, _ := old.(Counter)
	sum := counter.Value + by
	if !finite(sum) {
		return nil, nil, reject("The counter would be too large for a number; send a smaller \"inc\", or start again with \"set\".")
	}
	return Counter{Value: sum}, nil, nil
}

func (in SetStatus) next(time.Time, Value) (Value, []string, error) {
	var warnings []string
	state := in.State
	if !knownState(state) {
		state = strings.ToLower(state)
		if !knownState(state) {
			return nil, nil, reject("The state %s is not known; send one of idle, running, ok, warn, error, blocked.", quote(in.State))
		}
		warnings = append(warnings, lowered("state", in.State, state))
	}
	text, cutWarnings := cut(in.Text, MaxValueText)
	return Status{State: state, Text: text}, append(warnings, cutWarnings...), nil
}

func (in SetText) next(time.Time, Value) (Value, []string, error) {
	text, warnings := cut(in.Value, MaxValueText)
	return Text{Value: text}, warnings, nil
}

func knownState(state string) bool {
	switch state {
	case "idle", "running", "ok", "warn", "error", "blocked":
		return true
	}
	return false
}

func finite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func correctSize(raw string) (Size, []string) {
	switch raw {
	case "", "small", "medium", "large", "wide":
		return Size(raw), nil
	}
	if lower := strings.ToLower(raw); lower != raw {
		if size, warnings := correctSize(lower); warnings == nil {
			return size, []string{lowered("size", raw, lower)}
		}
	}
	return "", []string{fmt.Sprintf("The size %s is not known and was ignored; send small, medium, large or wide next time.", quote(raw))}
}

func correctLevel(raw string) (string, []string) {
	switch raw {
	case "":
		return "info", nil
	case "info", "warn", "error":
		return raw, nil
	}
	if lower := strings.ToLower(raw); lower != raw {
		if level, warnings := correctLevel(lower); warnings == nil {
			return level, []string{lowered("level", raw, lower)}
		}
	}
	return "info", []string{fmt.Sprintf("The level %s is not known and was changed to \"info\"; send info, warn or error next time.", quote(raw))}
}

func lowered(field, raw, lower string) string {
	return fmt.Sprintf("The %s %q was changed to %q; send %q next time.", field, raw, lower, lower)
}

// cut limits text to a number of characters.
func cut(text string, limit int) (string, []string) {
	if len(text) <= limit { // It cannot have more characters than bytes.
		return text, nil
	}
	length := utf8.RuneCountInString(text)
	if length <= limit {
		return text, nil
	}
	return prefix(text, limit), []string{fmt.Sprintf("The text was cut from %d to %d characters; send a maximum of %d characters next time.",
		length, limit, limit)}
}

// prefix copies the first characters, so that the long text can be released.
func prefix(text string, limit int) string {
	n := 0
	for i := range text {
		if n == limit {
			return strings.Clone(text[:i])
		}
		n++
	}
	return text
}

// quote repeats a short part of a writer's text in a message.
func quote(raw string) string {
	const limit = 40
	short := prefix(raw, limit)
	if len(short) < len(raw) {
		return fmt.Sprintf("%q...", short)
	}
	return fmt.Sprintf("%q", raw)
}

// correction collects the warnings for the names in one request.
type correction struct {
	warnings []string
}

func (c *correction) apply(correct func(string) (string, []string, error), raw string) (string, error) {
	fixed, warnings, err := correct(raw)
	if err != nil {
		return "", &RejectedError{Reason: err.Error()}
	}
	c.warn(warnings...)
	return fixed, nil
}

func (c *correction) source(raw string) (string, error) {
	if raw == "" {
		c.warn(fmt.Sprintf("The update has no source and the server used %q; send a \"source\" next time.", noSource))
		return noSource, nil
	}
	return c.apply(name.Source, raw)
}

func (c *correction) warn(warnings ...string) {
	c.warnings = append(c.warnings, warnings...)
}

// result gives a list that is never nil, so that it encodes as [].
func (c *correction) result() []string {
	if c.warnings == nil {
		return []string{}
	}
	return c.warnings
}
