package store

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
)

var start = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func open(t *testing.T, path string) (*Store, []state.Tab) {
	t.Helper()
	s, tabs, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, tabs
}

func save(t *testing.T, s *Store, tabs []state.Tab) {
	t.Helper()
	if err := s.Save(t.Context(), tabs); err != nil {
		t.Fatal(err)
	}
}

func closeStore(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// asJSON is what the API gives for the tabs, without the samples, which are
// not stored.
func asJSON(t *testing.T, tabs []state.Tab) string {
	t.Helper()
	snapshot := state.New(0, tabs...).Snapshot(start)
	for _, tab := range snapshot.Tabs {
		for i := range tab.Registers {
			tab.Registers[i].Samples = nil
		}
	}
	raw, err := json.MarshalIndent(snapshot.Tabs, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func example(t *testing.T) []state.Tab {
	t.Helper()
	core := state.New(0)
	at := start.Add(123 * time.Millisecond)
	put := func(tab, name, size string, input state.Input) {
		if _, _, err := core.Put(at, tab, name, state.Update{Source: "s", Size: size, Input: input}); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Second)
	}
	total := 3e300
	put("b.c", "zeta", "wide", state.SetProgress{Value: 0.1, Total: &total})
	put("b.c", "alpha", "", state.SetCounter{Value: -1234567.891})
	put("b.c", "status", "", state.SetStatus{State: "blocked", Text: "'; DROP TABLE log; -- \x00 \u2028 \U0001F40C"})
	put("a", "text", "", state.SetText{Value: ""})
	for i := range 3 {
		if _, _, err := core.Log(at, "b.c", state.LogInput{Source: "other", Level: "warn", Text: fmt.Sprintf("line\n%d\x00é", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := core.End(at, "a", "s"); err != nil {
		t.Fatal(err)
	}
	return core.Snapshot(at).Tabs
}

func TestReadsWhatItWrote(t *testing.T) {
	t.Parallel()
	names := []string{"plain.db", "a b#c%20d'é.db"}
	if runtime.GOOS != "windows" {
		names = append(names, "what?mode=memory&x.db", ":memory:")
	}
	for _, name := range names {
		path := filepath.Join(t.TempDir(), name)
		s, tabs := open(t, path)
		if len(tabs) != 0 {
			t.Fatalf("%s: a new file has tabs: %v", name, tabs)
		}
		want := example(t)
		save(t, s, want)
		closeStore(t, s)
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(entries) != 1 || entries[0].Name() != name {
			t.Errorf("%s: the directory contains %v, %v", name, entries, err)
		}
		_, got := open(t, path)
		if got, want := asJSON(t, got), asJSON(t, want); got != want {
			t.Errorf("%s: got %s\nwant %s", name, got, want)
		}
	}
}

// Random changes, with a save at random times and sometimes a new Store. After
// each save the file contains exactly the state.
func TestFileFollowsTheState(t *testing.T) {
	t.Parallel()
	for seed := range uint64(6) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 1))
			path := filepath.Join(t.TempDir(), "s.db")
			s, _ := open(t, path)
			core, now, longest := state.New(0), start, 0
			pick := func(kind string, n int) string { return fmt.Sprintf("%s%d", kind, random.IntN(n)) }
			for step := range 1500 {
				now = now.Add(time.Duration(random.IntN(100)) * time.Millisecond)
				tab, source := pick("t", 4), pick("s", 5)
				var err error
				switch random.IntN(240) {
				case 0:
					_, _, err = core.RemoveTab(now, tab, state.Seen{})
				case 1:
					_, _, err = core.ClearLog(now, tab, state.Seen{})
				case 2, 3, 4, 5, 6, 7, 8, 9:
					_, _, err = core.RemoveRegister(now, tab, pick("r", 6), state.Seen{})
				case 10, 11, 12, 13, 14, 15, 16, 17, 18, 19:
					_, _, err = core.End(now, tab, source)
				case 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39:
					_, _, err = core.Put(now, tab, pick("r", 6), state.Update{Source: source, Input: state.SetText{Value: pick("v", 3)}})
				case 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59:
					_, _, err = core.Put(now, tab, pick("r", 6), state.Update{Source: source, Input: state.SetCounter{Value: random.Float64()}})
				case 60, 61, 62, 63, 64, 65, 66, 67, 68, 69:
					action := []string{"start", "stop", "reset"}[random.IntN(3)]
					_, _, err = core.Put(now, tab, pick("r", 6), state.Update{Source: source, Input: state.TimerAction{Action: action}})
				case 70, 71, 72, 73, 74:
					seconds := random.Float64() + 1
					_, _, err = core.Put(now, tab, pick("r", 6), state.Update{Source: source, Input: state.SetCountdown{Seconds: &seconds}})
				default:
					for range 8 { // The log goes above its limit.
						if _, _, err = core.Log(now, tab, state.LogInput{Source: source, Text: pick("line", 99)}); err != nil {
							break
						}
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				if random.IntN(25) != 0 {
					continue
				}
				want := core.Snapshot(now).Tabs
				for _, tab := range want {
					longest = max(longest, len(tab.Log))
				}
				save(t, s, want)
				if random.IntN(2) == 0 {
					var got []state.Tab
					closeStore(t, s)
					s, got = open(t, path)
					if got, want := asJSON(t, got), asJSON(t, want); got != want {
						t.Fatalf("seed %d, step %d: got %s\nwant %s", seed, step, got, want)
					}
					if random.IntN(2) == 0 {
						core = state.New(0, got...) // The server started again.
					}
				}
			}
			if longest != state.MaxLogLines {
				t.Errorf("seed %d: the longest log had %d lines; this run must fill one", seed, longest)
			}
		})
	}
}

// A full disk. Later there is space again and nothing is missing.
func TestSaveAfterAFault(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, _ := open(t, path)
	before := example(t)
	save(t, s, before)
	core := state.New(0, before...)
	for i := range 200 {
		now := start.Add(time.Duration(i) * time.Second)
		if _, _, err := core.Log(now, "a", state.LogInput{Source: "s", Text: strings.Repeat("x", 2000)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := core.RemoveTab(start.Add(time.Hour), "b.c", state.Seen{}); err != nil {
		t.Fatal(err)
	}
	after := core.Snapshot(start).Tabs
	limit := func(pages int) { // It is for this connection only.
		if _, err := s.conn.ExecContext(t.Context(), fmt.Sprintf("PRAGMA max_page_count = %d", pages)); err != nil {
			t.Fatal(err)
		}
	}
	limit(20)
	if err := s.Save(t.Context(), after); err == nil || !strings.Contains(err.Error(), "free space") {
		t.Fatalf("Save with no space = %v", err)
	}
	save(t, s, after) // It opens the file again, which removes the limit.
	closeStore(t, s)
	_, got := open(t, path)
	if got, want := asJSON(t, got), asJSON(t, after); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestSaveAfterACancelledSave(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, _ := open(t, path)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	want := example(t)
	if err := s.Save(ctx, want); err == nil {
		t.Fatal("a cancelled Save gave no error")
	}
	save(t, s, want)
}

// A commit can give an error and still be complete. A tab that is then removed
// must not stay in the file.
func TestSaveAfterACommitThatIsNotCertain(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, _ := open(t, path)
	real := s.conn
	save(t, s, example(t))
	// The next statement fails, and the Store does not know about the example.
	s.saved = map[string]contents{}
	if err := real.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), nil); err == nil {
		t.Fatal("Save with a closed connection gave no error")
	}
	save(t, s, nil)
	closeStore(t, s)
	if _, tabs := open(t, path); len(tabs) != 0 {
		t.Errorf("the file has %d tabs, the state has none", len(tabs))
	}
}

// After a fault, a different server can get the file. The first one must not
// write to it again, also not after the other one stopped.
func TestSaveWhenAnotherServerHasTheFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	first, _ := open(t, path)
	if err := first.conn.Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(err, driver.ErrBadConn) {
		t.Fatal(err)
	}
	second, _ := open(t, path)
	for range 2 {
		if err := first.Save(t.Context(), nil); err == nil {
			t.Fatal("two servers wrote to one file")
		}
	}
	want := example(t)
	save(t, second, want)
	closeStore(t, second)
	if err := first.Save(t.Context(), nil); !errors.Is(err, errTaken) {
		t.Fatalf("Save after another server had the file = %v", err)
	}
	closeStore(t, first)
	if _, got := open(t, path); asJSON(t, got) != asJSON(t, want) {
		t.Errorf("got %s", asJSON(t, got))
	}
}

// The refusal must not move the -wal file of the other server into the file.
func TestTakenFileDoesNotChange(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	other, _ := open(t, path)
	save(t, other, example(t))
	copied := kill(t, path, "", "-wal")
	before := filesOf(t, copied)
	first := &Store{path: copied, token: "ours"}
	if err := first.Save(t.Context(), nil); !errors.Is(err, errTaken) {
		t.Fatalf("Save = %v", err)
	}
	if !bytes.Equal(before, filesOf(t, copied)) {
		t.Error("the files of the other server were changed")
	}
}

// We continue with the file of an older version, and then that version must not
// use the file again. Version 1 had no token: after a fault we would not see that
// it did. Version 2, in v0.4.0, does not know timers and countdowns.
func TestFileOfOlderVersion(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"version 1": "DROP TABLE owner; PRAGMA user_version = 1",
		"version 2": "PRAGMA user_version = 2",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			continueFile(t, change)
		})
	}
}

func continueFile(t *testing.T, change string) {
	path := filepath.Join(t.TempDir(), "s.db")
	s, _ := open(t, path)
	save(t, s, example(t))
	if _, err := s.conn.ExecContext(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), nil); !errors.Is(err, errTaken) {
		t.Fatalf("Save after the change = %v", err)
	}
	s, got := open(t, path)
	if asJSON(t, got) != asJSON(t, example(t)) {
		t.Errorf("got %s", asJSON(t, got))
	}
	var version int
	if err := s.conn.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version); err != nil || version != 3 {
		t.Errorf("version = %d, %v", version, err)
	}
}

func TestClocksSurviveRestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "clock.db")
	s, _ := open(t, path)
	core := state.New(0)
	put := func(at time.Time, name string, input state.Input) {
		t.Helper()
		if _, _, err := core.Put(at, "example", name, state.Update{Source: "worker", Input: input}); err != nil {
			t.Fatal(err)
		}
	}
	put(start, "timer", state.TimerAction{Action: "start"})
	put(start.Add(time.Second), "timer", state.TimerAction{Action: "stop"})
	restartedAt := start.Add(2 * time.Second)
	put(restartedAt, "timer", state.TimerAction{Action: "start"})
	put(restartedAt, "paused", state.TimerAction{Action: "reset"})
	seconds := 90.125
	put(restartedAt, "countdown", state.SetCountdown{Seconds: &seconds})
	before := core.Snapshot(restartedAt).Tabs
	save(t, s, before)
	closeStore(t, s)
	_, after := open(t, path)
	if got, want := asJSON(t, after), asJSON(t, before); got != want {
		t.Fatalf("after restart: got %s, want %s", got, want)
	}
	core = state.New(0, after...)
	now := restartedAt.Add(20 * time.Second)
	put(now, "timer", state.TimerAction{Action: "stop"})
	if got := core.Snapshot(now).Tabs[0].Registers[0].Value; got != (state.Timer{ElapsedMS: 21000}) {
		t.Errorf("timer did not count across the restart: %+v", got)
	}
}

// Another program can change the file between the check and the lock.
func TestFileThatChangesAfterTheCheck(t *testing.T) {
	t.Parallel()
	newer := fmt.Sprintf("user_version = %d", schemaVersion+1)
	for mark, want := range map[string]error{"application_id = 7": errNotOurs, newer: errNewer} {
		s, _ := open(t, filepath.Join(t.TempDir(), "s.db"))
		if _, err := s.conn.ExecContext(t.Context(), "PRAGMA "+mark); err != nil {
			t.Fatal(err)
		}
		if _, err := s.begin(t.Context(), s.conn, true); !errors.Is(err, want) {
			t.Errorf("%s: begin = %v", mark, err)
		}
	}
}

// A different program was killed and left a -wal file. SQLite would move its
// contents into the file, only because we opened it.
func TestFileOfAKilledProgramDoesNotChange(t *testing.T) {
	t.Parallel()
	for name, statements := range map[string]string{
		"the file says so":           "PRAGMA application_id = 7; PRAGMA wal_checkpoint; CREATE TABLE theirs (x)",
		"only the -wal file says so": "PRAGMA wal_checkpoint; PRAGMA application_id = 7; CREATE TABLE theirs (x)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "a.db")
			s, _ := open(t, path)
			if _, err := s.conn.ExecContext(t.Context(), statements); err != nil {
				t.Fatal(err)
			}
			copied := kill(t, path, "", "-wal")
			before := filesOf(t, copied)
			if _, _, err := Open(t.Context(), copied); !errors.Is(err, errNotOurs) {
				t.Fatalf("Open = %v", err)
			}
			if !bytes.Equal(before, filesOf(t, copied)) {
				t.Error("the files of a different program were changed")
			}
		})
	}
}

func filesOf(t *testing.T, path string) (raw []byte) {
	t.Helper()
	for _, end := range []string{"", "-wal"} {
		part, err := os.ReadFile(path + end)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, part...)
	}
	return raw
}

// kill copies the files of a Store that is open, which is what a kill leaves.
func kill(t *testing.T, path string, ends ...string) (copied string) {
	t.Helper()
	copied = filepath.Join(t.TempDir(), "copy.db")
	for _, end := range ends {
		raw, err := os.ReadFile(path + end)
		if err != nil {
			t.Skipf("this system does not read a locked file: %v", err)
		}
		if err := os.WriteFile(copied+end, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return copied
}

// All that was saved is there after a kill, also when only the -wal file says
// that the file is ours. Without its -wal file, a new file is empty.
func TestFileAfterAKill(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, _ := open(t, path)
	save(t, s, example(t))
	if _, got := open(t, kill(t, path, "", "-wal")); asJSON(t, got) != asJSON(t, example(t)) {
		t.Errorf("got %s", asJSON(t, got))
	}
	if _, got := open(t, kill(t, path, "")); len(got) != 0 {
		t.Errorf("got %s", asJSON(t, got))
	}
}

func TestRefusedFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := func(name, statements string) string {
		path := filepath.Join(dir, name)
		s, _ := open(t, path)
		if _, err := s.conn.ExecContext(t.Context(), statements); err != nil {
			t.Fatal(err)
		}
		closeStore(t, s)
		return path
	}
	text := filepath.Join(dir, "text.db")
	if err := os.WriteFile(text, bytes.Repeat([]byte("This is not a database.\n"), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	used := filepath.Join(dir, "used.db")
	open(t, used)
	newer := fmt.Sprintf("PRAGMA user_version = %d", schemaVersion+1)
	for _, tc := range []struct{ path, want string }{
		{text, "not a database"},
		{used, "a different program uses it"},
		{dir, "not a file"},
		{filepath.Join(dir, "missing", "s.db"), "directory exists"},
		{file("other.db", "PRAGMA application_id = 0"), "different program"},
		{file("other-id.db", "PRAGMA application_id = 7"), "different program"},
		{file("newer.db", newer), "newer version"},
		{file("hidden.db", newer+"; CREATE TABLE pragma_user_version (user_version); INSERT INTO pragma_user_version VALUES (1)"), "newer version"},
		{file("type.db", "INSERT INTO tabs VALUES ('t'); INSERT INTO registers VALUES ('t', 'r', 1, 'dial', '', 's', 0, '{}')"), `"dial" is not known`},
		{file("tab.db", "INSERT INTO sources VALUES ('t', 's', 0, 0)"), "not the tab"},
	} {
		before, _ := os.ReadFile(tc.path)
		s, _, err := Open(t.Context(), tc.path)
		if err == nil {
			t.Errorf("%s was opened", tc.path)
			_ = s.Close()
			continue
		}
		if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "--db") {
			t.Errorf("%s: error %q does not contain %q and --db", tc.path, err, tc.want)
		}
		if after, _ := os.ReadFile(tc.path); !bytes.Equal(before, after) {
			t.Errorf("%s was changed", tc.path)
		}
	}
}

// All limits of SPEC.md section 12 at the same time.
func BenchmarkSaveFull(b *testing.B) {
	var tabs []state.Tab
	id := uint64(0)
	for i := range state.MaxTabs {
		tab := state.Tab{Name: fmt.Sprintf("t%d", i)}
		for j := range state.MaxRegisters {
			tab.Registers = append(tab.Registers, state.Register{Name: fmt.Sprintf("r%d", j), Type: "counter", Order: uint64(j), Value: state.Counter{}})
			tab.Sources = append(tab.Sources, state.Source{Name: fmt.Sprintf("s%d", j)})
		}
		for range state.MaxLogLines {
			id++
			tab.Log = append(tab.Log, state.LogLine{ID: id, Text: "An example of a log line with a usual length"})
		}
		tabs = append(tabs, tab)
	}
	s, _, err := Open(b.Context(), filepath.Join(b.TempDir(), "s.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	began := time.Now()
	if err := s.Save(b.Context(), tabs); err != nil {
		b.Fatal(err)
	}
	b.Logf("The first save took %v", time.Since(began))
	for i := 0; b.Loop(); i++ {
		tabs[0].Registers[0].Value = state.Counter{Value: float64(i + 1)}
		if err := s.Save(b.Context(), tabs); err != nil {
			b.Fatal(err)
		}
	}
}

func TestEvictedSourceIsRemovedFromStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "eviction.db")
	s, _ := open(t, path)
	core := state.New(0)
	log := func(now time.Time, source string) {
		t.Helper()
		if _, _, err := core.Log(now, "work", state.LogInput{Source: source, Text: "work"}); err != nil {
			t.Fatal(err)
		}
	}
	log(start, "finished")
	if _, _, err := core.End(start, "work", "finished"); err != nil {
		t.Fatal(err)
	}
	for i := range state.MaxSources - 1 {
		log(start, fmt.Sprintf("active-%d", i))
	}
	save(t, s, core.Snapshot(start).Tabs)
	closeStore(t, s)

	s, loaded := open(t, path)
	core = state.New(0, loaded...)
	now := start.Add(time.Second)
	log(now, "incoming")
	save(t, s, core.Snapshot(now).Tabs)
	closeStore(t, s)

	_, loaded = open(t, path)
	tab := loaded[0]
	if len(tab.Sources) != state.MaxSources || tab.Sources[len(tab.Sources)-1].Name != "incoming" {
		t.Fatalf("sources after restart: %+v", tab.Sources)
	}
	if tab.Log[0].Source != "finished" {
		t.Errorf("the evicted source's log line was lost: %+v", tab.Log[0])
	}
}
