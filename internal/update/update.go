// Package update holds one client command as data. The parser makes it, and
// the parts that limit, hold and send it read it. It does not know about HTTP,
// files or a clock.
package update

import "time"

// Verb is the name of a client command that changes the server.
type Verb string

// The verbs of SPEC.md section 9.1 that send something to the server.
const (
	Progress  Verb = "progress"
	Counter   Verb = "counter"
	Status    Verb = "status"
	Timer     Verb = "timer"
	Countdown Verb = "countdown"
	Text      Verb = "text"
	Log       Verb = "log"
	End       Verb = "end"
	Remove    Verb = "rm"
)

// Command is one parsed client command. Only the fields of its verb are used.
type Command struct {
	Verb Verb

	// Tab and Source are the text of the options. They are empty when the
	// option is absent. The caller fills them before the command is held or
	// sent, so those parts always see a full command.
	Tab    string
	Source string

	Name  string   // the register, for all verbs but log and end
	Value float64  // progress: the value. counter: the number to set or add
	Total *float64 // progress: nil when the writer gave none
	Set   bool     // counter: true for set, false for inc
	State string   // status
	Text  string   // status, text and log
	Level string   // log
	Size  string   // register updates

	Action   string    // timer
	Seconds  float64   // countdown duration, or zero for an absolute deadline
	Deadline time.Time // countdown absolute deadline

	Every  time.Duration // zero when absent
	Strict bool
}
