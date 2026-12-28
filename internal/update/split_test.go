package update

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		rule, line string
		want       []string
	}{
		{"empty", " \t ", nil},
		{"blanks", " log \t a  b ", []string{"log", "a", "b"}},
		{"end of line", "log a\r\n", []string{"log", "a"}},
		{"double quotes", `status s ok "a  b"`, []string{"status", "s", "ok", "a  b"}},
		{"single quotes", `log 'a "b" $HOME \n'`, []string{"log", `a "b" $HOME \n`}},
		{"empty quotes", `text note ""`, []string{"text", "note", ""}},
		{"escaped quotes", `log "say \"hi\" now"`, []string{"log", `say "hi" now`}},
		{"escaped quote at the end", `log "say \"hi\""`, []string{"log", `say "hi"`}},
		{"option value", `log --tab="a b" --source='c' x`, []string{"log", "--tab=a b", "--source=c", "x"}},
		{"quoted option value", `log --tab "a b" x`, []string{"log", "--tab", "a b", "x"}},
		{"an equals sign in text", `log a="b c"`, []string{"log", `a="b`, `c"`}},

		{"apostrophe", "log can't open file", []string{"log", "can't", "open", "file"}},
		{"two apostrophes", "log can't open the user's file", []string{"log", "can't", "open", "the", "user's", "file"}},
		{"apostrophe in quotes", "log 'it's done' now", []string{"log", "it's done", "now"}},
		{"apostrophe at the start", "log 'tis done", []string{"log", "'tis", "done"}},
		{"inches", `log a 5" pipe`, []string{"log", "a", `5"`, "pipe"}},
		{"quote not closed", `log "a b`, []string{"log", `"a`, "b"}},
		{"shlex.quote", `log 'can'"'"'t open'`, []string{"log", "can't open"}},
		{"shell quote", `log 'can'\''t open'`, []string{"log", "can't open"}},

		{"Windows path", `log C:\new\table`, []string{"log", `C:\new\table`}},
		{"quoted Windows path", `log "C:\new dir\table" x`, []string{"log", `C:\new dir\table`, "x"}},
		{"quoted directory", `log "C:\new dir\" x`, []string{"log", `C:\new dir\`, "x"}},
		{"share", `log "\\server\share"`, []string{"log", `\\server\share`}},

		{"text after --", `log --  it's "a\"  b\ `, []string{"log", "--", ` it's "a\"  b\ `}},
		{"-- in text after --", `log -- a -- b`, []string{"log", "--", "a -- b"}},
		{"empty text after --", `text note -- `, []string{"text", "note", "--", ""}},
		{"no text after --", `log --`, []string{"log", "--"}},
		{"not --", `log --- a`, []string{"log", "---", "a"}},
	} {
		got, err := Split(tc.line)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: Split(%q) = %q, %v, want %q", tc.rule, tc.line, got, err, tc.want)
		}
	}
	for _, line := range []string{`log --tab "a b x`, `log --tab="a b x`, "rm --source 'a b"} {
		if got, err := Split(line); err == nil {
			t.Errorf("Split(%q) = %q, want an error", line, got)
		}
	}
}

func TestSplitManyQuotesIsFast(t *testing.T) {
	t.Parallel()
	for _, part := range []string{`"a `, `'a `, `"a\" `, `"a\"b `, `'"a `} {
		start := time.Now()
		if _, err := Split(strings.Repeat(part, 200_000)); err != nil {
			t.Error(err)
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%q: %v", part, took)
		}
	}
}

func FuzzSplitAndParse(f *testing.F) {
	for _, line := range []string{
		"", "--", "log", "log -- it's done", `log "a`, `log 'a' "b\"`, `log --tab="`, `progress files 40/200 --every 5s`,
		"counter items set -3", "progress x 1/NaN", "progress x 1e999", "status s blocked --level x -- --y",
		"rm \x1b[2J", "\x1b[2J", "timer t start", `--tab '`, "log --\u202e \xff", "end --source=",
	} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		words, err := Split(line)
		if err != nil {
			checkMessage(t, err.Error())
		}
		cmd, warnings, err := Parse(time.Time{}, words)
		if err != nil {
			checkMessage(t, err.Error())
		} else if examples[cmd.Verb] == "" || cmd.Value-cmd.Value != 0 || (cmd.Total != nil && *cmd.Total-*cmd.Total != 0) {
			t.Errorf("Parse(%q) = %+v", words, cmd)
		}
		for _, warning := range warnings {
			checkMessage(t, warning)
		}

		// All text after -- arrives as it was written.
		text := strings.TrimRight(line, "\r\n")
		words, err = Split("log -- " + text)
		if err != nil {
			t.Fatal(err)
		}
		cmd, warnings, err = Parse(time.Time{}, words)
		if cmd.Text != text || err != nil || warnings != nil {
			t.Errorf("text %q arrived as %q, %q, %v", text, cmd.Text, warnings, err)
		}
	})
}

func checkMessage(t *testing.T, message string) {
	t.Helper()
	if len(message) > 1000 {
		t.Errorf("the message has %d bytes", len(message))
	}
	for _, r := range message {
		if r < ' ' || r == 0x7f || r == '\u202e' {
			t.Errorf("control character in %q", message)
		}
	}
}
