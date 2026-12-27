package name

import (
	"errors"
	"strings"
	"testing"
)

func TestCorrection(t *testing.T) {
	t.Parallel()
	x64 := strings.Repeat("x", 64)
	for _, tc := range []struct {
		rule, raw, tab, register string
	}{
		{"correct name", "ingest-2", "ingest-2", "ingest-2"},
		{"dots are only for tabs", "a.b.c", "a.b.c", "abc"},
		{"uppercase", "Anam", "anam", "anam"},
		{"spaces and underscores", "a b_c", "a-b-c", "a-b-c"},
		{"other characters", "a/b\n<é>\xff", "ab", "ab"},
		{"other alphabets do not become ASCII", "\u212Aa", "a", "a"},
		{"64 characters stay", x64, x64, x64},
		{"65 characters are cut", x64 + "y", x64, x64},
		{"removed characters do not count", "é" + x64, x64, x64},
		{"ends", ".-a-.", "a", "a"},
		{"ends after the cut", strings.Repeat("x", 63) + "-y", x64[:63], x64[:63]},
		{"empty", "", "", ""},
		{"only removed characters", "é/", "", ""},
		{"only dots and hyphens", " ._-", "", ""},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			t.Parallel()
			check(t, "Tab", Tab, tc.raw, tc.tab)
			check(t, "Register", Register, tc.raw, tc.register)
			check(t, "Source", Source, tc.raw, tc.register)
		})
	}
}

func check(t *testing.T, label string, correct func(string) (string, []string, error), raw, want string) {
	t.Helper()
	got, warnings, err := correct(raw)
	if got != want {
		t.Errorf("%s(%q) = %q, want %q", label, raw, got, want)
	}
	if want == "" {
		var empty *EmptyError
		if !errors.As(err, &empty) {
			t.Errorf("%s(%q) error = %v, want an EmptyError", label, raw, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("%s(%q): %v", label, raw, err)
	}
	if changed := raw != want; changed != (len(warnings) == 1) {
		t.Errorf("%s(%q) warnings = %q, changed = %v", label, raw, warnings, changed)
	}
	if again, warnings, err := correct(got); again != got || len(warnings) != 0 || err != nil {
		t.Errorf("%s(%q) is not stable: %q, %q, %v", label, got, again, warnings, err)
	}
}

func TestMessagesDoNotRepeatLongNames(t *testing.T) {
	t.Parallel()
	_, warnings, err := Tab(strings.Repeat("X", 60_000))
	if err != nil || len(warnings) != 1 || len(warnings[0]) > 600 {
		t.Errorf("warnings = %.700q, err = %v", warnings, err)
	}
	if _, _, err := Tab(strings.Repeat("é", 60_000)); err == nil || len(err.Error()) > 600 {
		t.Errorf("error = %.700v", err)
	}
}
