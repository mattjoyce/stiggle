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
		got, warnings, err := Parse(tc.args)
		if err != nil || warnings != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q) = %+v, %q, %v, want %+v", tc.args, got, warnings, err, tc.want)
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
		got, warnings, err := Parse(strings.Fields(tc.line))
		if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], tc.warning) || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%q) = %+v, %q, %v", tc.line, got, warnings, err)
		}
	}
}

func TestTextIsNotACommand(t *testing.T) {
	t.Parallel()
	if cmd, _, err := Parse([]string{"--strict", "--", "rm", "files"}); err == nil || !cmd.Strict {
		t.Errorf("= %+v, %v, want an error", cmd, err)
	}
}

// A blank target would select the tab or the source of a different writer.
func TestBlankTarget(t *testing.T) {
	t.Parallel()
	for _, option := range []string{"--tab", "--source"} {
		if cmd, _, err := Parse([]string{"rm", "files", option, "  "}); err == nil {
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
		"timer t start":               "not built yet",
		"countdown c 5m":              "not built yet",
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
		cmd, _, err := Parse(append(strings.Fields(line), "--strict"))
		if strings.HasSuffix(line, "--") {
			_, _, err = Parse(strings.Fields(line))
		} else if !cmd.Strict {
			t.Errorf("Parse(%q) lost --strict", line)
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Example: stiggle ") {
			t.Errorf("Parse(%q) error = %v, want %q and an example", line, err, want)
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
		_, warnings, err := Parse(args)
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
