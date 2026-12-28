package update

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func total(value float64) *float64 { return &value }

func TestParse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want Command
	}{
		{[]string{"progress", "files", "40"}, Command{Verb: Progress, Name: "files", Value: 40}},
		{[]string{"progress", "files", "40/200"}, Command{Verb: Progress, Name: "files", Value: 40, Total: total(200)}},
		{[]string{"progress", "files", "-1/0"}, Command{Verb: Progress, Name: "files", Value: -1, Total: total(0)}},
		{[]string{"progress", "files", "      42/ 50"}, Command{Verb: Progress, Name: "files", Value: 42, Total: total(50)}},
		{[]string{"counter", "items", "inc"}, Command{Verb: Counter, Name: "items", Value: 1}},
		{[]string{"counter", "items", "inc", "-1"}, Command{Verb: Counter, Name: "items", Value: -1}},
		{[]string{"counter", "items", "inc", "0"}, Command{Verb: Counter, Name: "items"}},
		{[]string{"counter", "items", "set", "-3"}, Command{Verb: Counter, Name: "items", Set: true, Value: -3}},
		{[]string{"counter", "items", "set", "--", "-3"}, Command{Verb: Counter, Name: "items", Set: true, Value: -3}},
		{[]string{"status", "state", "running"}, Command{Verb: Status, Name: "state", State: "running"}},
		{[]string{"status", "state", "Odd", "two", "words"}, Command{Verb: Status, Name: "state", State: "Odd", Text: "two words"}},
		{[]string{"status", "state", "ok", "-", "done"}, Command{Verb: Status, Name: "state", State: "ok", Text: "- done"}},
		{[]string{"--tab", "a", "timer", "build", "START", "--source=bot", "--size", "small", "--strict"},
			Command{Verb: Timer, Name: "build", Action: "START", Tab: "a", Source: "bot", Size: "small", Strict: true}},
		{[]string{"countdown", "build", "90s"}, Command{Verb: Countdown, Name: "build", Seconds: 90}},
		{[]string{"countdown", "build", "5m"}, Command{Verb: Countdown, Name: "build", Seconds: 300}},
		{[]string{"countdown", "build", "1h30m"}, Command{Verb: Countdown, Name: "build", Seconds: 5400}},
		{[]string{"countdown", "build", "1ns"}, Command{Verb: Countdown, Name: "build", Seconds: 1e-9}},
		{[]string{"countdown", "build", "2027-01-01T14:30:00+02:00"}, Command{Verb: Countdown, Name: "build",
			Deadline: time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC)}},
		{[]string{"text", "note", ""}, Command{Verb: Text, Name: "note"}},
		{[]string{"text", "note", "-5"}, Command{Verb: Text, Name: "note", Text: "-5"}},
		{[]string{"log", "-5", "degrees"}, Command{Verb: Log, Text: "-5 degrees"}},
		{[]string{"log", "- item"}, Command{Verb: Log, Text: "- item"}},
		{[]string{"log", "---", "start"}, Command{Verb: Log, Text: "--- start"}},
		{[]string{"log", "--tab is an option"}, Command{Verb: Log, Text: "--tab is an option"}},
		{[]string{"log", "a", "--", "--tab", "x", "--", "--strict"}, Command{Verb: Log, Text: "a --tab x -- --strict"}},
		{[]string{"end"}, Command{Verb: End}},
		{[]string{"rm", "files"}, Command{Verb: Remove, Name: "files"}},
		{[]string{"rm", "--", "-files"}, Command{Verb: Remove, Name: "-files"}},

		{[]string{"--tab", "a", "log", "--source=b=c", "one", "--level", "warn", "two", "--strict"},
			Command{Verb: Log, Tab: "a", Source: "b=c", Level: "warn", Text: "one two", Strict: true}},
		{[]string{"progress", "--size", "wide", "f", "--every=5s", "1"},
			Command{Verb: Progress, Name: "f", Value: 1, Size: "wide", Every: 5 * time.Second}},
		{[]string{"counter", "f", "--every", "1m", "set", "2"},
			Command{Verb: Counter, Name: "f", Value: 2, Set: true, Every: time.Minute}},
		{[]string{"end", "--source", "-x", "--source", "y"}, Command{Verb: End, Source: "y"}},
	} {
		got, warnings, err := Parse(time.Time{}, tc.args)
		if err != nil || warnings != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q) = %+v, %q, %v, want %+v", tc.args, got, warnings, err, tc.want)
		}
	}
}

func TestCountdownLocalTime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ zone, now, clock, want string }{
		{"America/New_York", "2026-06-01T14:00:00-04:00", "14:30", "2026-06-01T18:30:00Z"},
		{"America/New_York", "2026-06-01T14:30:00-04:00", "14:30", "2026-06-02T18:30:00Z"},
		{"America/New_York", "2026-06-01T23:00:00-04:00", "14:30", "2026-06-02T18:30:00Z"},
		{"America/New_York", "2040-12-31T12:00:00-05:00", "14:30", "2040-12-31T19:30:00Z"},
		{"America/New_York", "2040-12-31T23:00:00-05:00", "14:30", "2041-01-01T19:30:00Z"},
		// This day does not have the time.
		{"America/New_York", "2026-03-08T01:00:00-05:00", "02:30", "2026-03-09T06:30:00Z"},
		// This day has the time two times. Go selects the first one west of UTC
		// and the second one east of it.
		{"America/New_York", "2026-11-01T00:45:00-04:00", "01:30", "2026-11-01T05:30:00Z"},
		{"America/New_York", "2026-11-01T01:45:00-04:00", "01:30", "2026-11-01T06:30:00Z"},
		{"America/New_York", "2026-11-01T01:45:00-05:00", "01:30", "2026-11-02T06:30:00Z"},
		{"Australia/Sydney", "2026-04-05T01:00:00+11:00", "02:00", "2026-04-04T15:00:00Z"},
		{"Australia/Sydney", "2026-04-05T02:30:00+11:00", "02:00", "2026-04-04T16:00:00Z"},
		{"Australia/Sydney", "2026-04-05T02:30:00+10:00", "02:00", "2026-04-05T16:00:00Z"},
		// The clock goes back at the end of the day, into the same day.
		{"Asia/Beirut", "2026-10-24T23:45:00+03:00", "23:30", "2026-10-24T21:30:00Z"},
		// The clock goes back after midnight, into the day before.
		{"America/Goose_Bay", "2010-11-07T00:00:30-03:00", "23:30", "2010-11-07T03:30:00Z"},
	} {
		local, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		cmd, warnings, err := Parse(now.In(local), []string{"countdown", "build", tc.clock})
		if err != nil || len(warnings) != 0 || cmd.Seconds != 0 || cmd.Deadline.Format(time.RFC3339) != tc.want {
			t.Errorf("in %s at %s, %s: got %+v, %q, %v, want %s", tc.zone, tc.now, tc.clock, cmd, warnings, err, tc.want)
		}
	}
}

func TestParseWarnings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line, warning string
		want          Command
	}{
		{"log a --levle warn --x", "--levle", Command{Verb: Log, Text: "a --levle warn --x"}},
		{"status s ok --verbose", "--verbose", Command{Verb: Status, Name: "s", State: "ok", Text: "--verbose"}},
		{"progress f 1 --level warn", "--level", Command{Verb: Progress, Name: "f", Value: 1}},
		{"log a --size wide", "--size", Command{Verb: Log, Text: "a"}},
		{"rm a --every 5s", "--every", Command{Verb: Remove, Name: "a"}},
		{"counter a inc --every 5s", "--every", Command{Verb: Counter, Name: "a", Value: 1}},
		{"progress f 1 --every 5", "--every 5s", Command{Verb: Progress, Name: "f", Value: 1}},
		{"progress f 1 --every -5s", "--every 5s", Command{Verb: Progress, Name: "f", Value: 1}},
		{"progress f 1 --size", "--size", Command{Verb: Progress, Name: "f", Value: 1}},
		{"log --level --strict a", "--level", Command{Verb: Log, Text: "a", Strict: true}},
	} {
		got, warnings, err := Parse(time.Time{}, strings.Fields(tc.line))
		if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], tc.warning) || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q) = %+v, %q, %v", tc.line, got, warnings, err)
		}
	}
}

func TestTextIsNotACommand(t *testing.T) {
	t.Parallel()
	if cmd, _, err := Parse(time.Time{}, []string{"--strict", "--", "rm", "files"}); err == nil || !cmd.Strict {
		t.Errorf("= %+v, %v, want an error", cmd, err)
	}
}

// A blank target would select the tab or the source of a different writer.
func TestBlankTarget(t *testing.T) {
	t.Parallel()
	for _, option := range []string{"--tab", "--source"} {
		if cmd, _, err := Parse(time.Time{}, []string{"rm", "files", option, "  "}); err == nil {
			t.Errorf("%s with a blank = %+v, want an error", option, cmd)
		}
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"":                            "no command",
		"--strict":                    "no command",
		"walk x":                      "unknown command",
		"--verbose log x":             "unknown command",
		"progress":                    "name is missing",
		"progress files":              "value is missing",
		"progress files x":            "not a number",
		"progress files 40/":          "not a number",
		"progress files 1/2/3":        "not a number",
		"progress files NaN":          "not a number",
		"progress files 1/Inf":        "not a number",
		"progress files 1e999":        "not a number",
		"progress files 40 200":       "too many",
		"progress files 4 --total 9":  "unknown option",
		"counter items":               "inc or set",
		"counter items 5":             "inc or set",
		"counter items set":           "number after set",
		"counter items set x":         "not a number",
		"counter items inc 1 2":       "too many",
		"status state":                "state is missing",
		"status --verbose running ok": "not a name",
		"text note":                   "text is missing",
		"log":                         "text is missing",
		"log --":                      "text is missing",
		"end now":                     "too many",
		"rm":                          "name is missing",
		"rm a b":                      "too many",
		"rm a --dry-run":              "unknown option",
		"rm -f":                       "not a name",
		"rm a --tab":                  "no value",
		"log a --tab --source x":      "no value",
		"end --source=":               "no value",
	} {
		cmd, _, err := Parse(time.Time{}, append(strings.Fields(line), "--strict"))
		if strings.HasSuffix(line, "--") {
			_, _, err = Parse(time.Time{}, strings.Fields(line))
		} else if !cmd.Strict {
			t.Errorf("Parse(%q) lost --strict", line)
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Example: stiggle ") {
			t.Errorf("Parse(%q) error = %v, want %q and an example", line, err, want)
		}
	}
}

func TestParseClockErrors(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"timer t go":                            "start, stop or reset",
		"timer t":                               "start, stop or reset",
		"timer t start --unknown":               "unknown option",
		"countdown c":                           "send a positive duration",
		"countdown c 0s":                        "send a positive duration",
		"countdown c -5m":                       "send a positive duration",
		"countdown c NaN":                       "send a positive duration",
		"countdown c 1e999s":                    "send a positive duration",
		"countdown c 2562047h47m16.854775808s":  "send a positive duration",
		"countdown c 24:30":                     "send a positive duration",
		"countdown c 9999-12-31T23:59:59-01:00": "four-digit UTC year",
	} {
		cmd, _, err := Parse(time.Time{}, append(strings.Fields(line), "--strict"))
		if !cmd.Strict || err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Example: stiggle ") {
			t.Errorf("Parse(%q) = %+v, %v, want %q and an example", line, cmd, err, want)
		}
	}
}

func TestMessagesAreShortAndClean(t *testing.T) {
	t.Parallel()
	bad := "--x\x1b[2J" + strings.Repeat("é", 60_000)
	for _, args := range [][]string{
		{bad}, {"rm", bad}, {"rm", "a", bad}, {"progress", "a", bad}, {"counter", "a", bad},
		{"log", bad}, {"progress", "a", "1", "--every", bad},
	} {
		_, warnings, err := Parse(time.Time{}, args)
		if err != nil {
			warnings = append(warnings, err.Error())
		}
		if len(warnings) != 1 {
			t.Errorf("Parse(%.20q) gives %d messages", args, len(warnings))
		}
		for _, message := range warnings {
			checkMessage(t, message)
		}
	}
}
