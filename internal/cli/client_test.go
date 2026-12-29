package cli

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
)

func TestCommands(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.ok("progress", "files", "40/200")
	w.ok("counter", "errors", "inc")
	w.ok("counter", "errors", "inc", "2")
	w.ok("status", "state", "blocked", "Schema decision necessary")
	w.ok("text", "note", "--", "--strict")
	w.ok("log", "Parsed batch 4", "--level", "warn")

	const tab = "my-project" // T1: the name of the directory.
	for register, want := range map[string]state.Value{
		"files":  state.Progress{Value: 40, Total: 200},
		"errors": state.Counter{Value: 3},
		"state":  state.Status{State: "blocked", Text: "Schema decision necessary"},
		"note":   state.Text{Value: "--strict"},
	} {
		if got := w.value(tab, register); got != want {
			t.Errorf("%s = %+v, want %+v", register, got, want)
		}
	}
	got := w.tab(tab)
	if len(got.Log) != 1 || got.Log[0].Text != "Parsed batch 4" || got.Log[0].Level != "warn" {
		t.Errorf("log = %+v", got.Log)
	}
	if len(got.Sources) != 1 || got.Sources[0].Name != "box-my-project" {
		t.Errorf("sources = %+v", got.Sources)
	}

	if code, out := w.run("", "tabs"); code != 0 || out != tab+"\n" {
		t.Errorf("tabs = %d, %q", code, out)
	}
	w.ok("rm", "note")
	w.ok("end")
	got = w.tab(tab)
	if len(got.Registers) != 3 || !got.Sources[0].Ended {
		t.Errorf("after rm and end: %+v", got)
	}
}

// T2 and T13.
func TestUse(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	if code, out := w.run("", "use", "A.b", "--strict"); code != 0 || !strings.Contains(out, "tab a.b") {
		t.Errorf("use = %d, %q", code, out)
	}
	w.ok("log", "one")
	sub := filepath.Join(w.dir, "deep", "er")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	w.dir = sub
	w.ok("log", "two")
	if got := w.tab("a.b"); len(got.Log) != 2 || len(got.Sources) != 1 {
		t.Errorf("tab = %+v", got)
	}

	w.env["STIGGLE_TAB"] = "other"
	if _, out := w.run("", "use", "x"); !strings.Contains(out, "STIGGLE_TAB") {
		t.Errorf("use does not say that STIGGLE_TAB has priority: %q", out)
	}
	if code, _ := w.run("", "use", "", "--strict"); code != 1 {
		t.Error("use without a tab is not a failure")
	}
	if code, out := w.run("", "use", "--dry-run", "--strict"); code != 1 || strings.Contains(out, "go to tab") {
		t.Errorf("use --dry-run = %d, %q", code, out)
	}
}

func TestUseShowsTheTab(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	if code, out := w.run("", "use", "--strict"); code != 0 || !strings.Contains(out, "No tab is chosen") {
		t.Errorf("use before a choice = %d, %q", code, out)
	}
	if code, out := w.run("", "use", "--strict"); code != 0 || !strings.Contains(out, "No tab is chosen") {
		t.Errorf("use without a name chose a tab: %d, %q", code, out)
	}
	w.run("", "use", "a.b")
	if code, out := w.run("", "use", "--strict"); code != 0 || !strings.Contains(out, "Tab a.b is chosen") || !strings.Contains(out, "The source is box-my-project.") {
		t.Errorf("use after a choice = %d, %q", code, out)
	}
}

func TestMistakes(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	for _, tc := range []struct{ name, message string }{
		{"unknown", "unknown command"},
		{"status build maybe", "blocked"}, // The server gives the states.
		{"progress files many", "progress files 40/200"},
		{"timer build toggle", "start, stop or reset"},
		{"countdown build -5m", "positive duration"},
	} {
		args := strings.Fields(tc.name)
		if code, out := w.run("", args...); code != 0 || !strings.Contains(out, tc.message) {
			t.Errorf("%s = %d, %q, want 0 and %q", tc.name, code, out, tc.message)
		}
		if code, _ := w.run("", append(args, "--strict")...); code != 1 {
			t.Errorf("%s --strict = %d, want 1", tc.name, code)
		}
	}
	// A warning is not a failure.
	if code, out := w.run("", "log", "x", "--level", "loud", "--strict"); code != 0 || !strings.Contains(out, "loud") {
		t.Errorf("warning = %d, %q", code, out)
	}
	if code, _ := w.run("", "unknown", "--", "--strict"); code != 0 {
		t.Error("--strict in the text of a writer has an effect")
	}
}

func TestClockCommands(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.ok("--tab", "build", "timer", "elapsed", "start", "--source", "bot", "--size", "small")
	tab := w.tab("build")
	timer := tab.Registers[0]
	if timer.Value != (state.Timer{Running: true, Started: timer.Updated}) || timer.Source != "bot" || timer.Size != "small" {
		t.Errorf("first start: %+v", timer)
	}
	if code, out := w.run("", "countdown", "due", "90s", "--tab", "build", "--source", "bot", "--size", "wide",
		"--every", "1s", "--level", "warn", "--strict"); code != 0 || !strings.Contains(out, "--every") ||
		!strings.Contains(out, "--level") {
		t.Errorf("countdown options: %d, %q", code, out)
	}
	reg := w.tab("build").Registers[1]
	deadline := reg.Value.(state.Countdown).Deadline
	if !deadline.Truncate(time.Millisecond).Equal(reg.Updated.Add(90*time.Second)) || reg.Size != "wide" || reg.Source != "bot" {
		t.Errorf("duration was not counted from server receipt: %+v", reg)
	}
	input := "timer elapsed stop\ntimer elapsed reset\ntimer elapsed start\ncountdown appointment 14:30 --size large\n"
	if code, out := w.run(input, "pipe", "--tab=build", "--source=bot", "--strict"); code != 0 || out != "" {
		t.Errorf("pipe: %d, %q", code, out)
	}
	tab = w.tab("build")
	if got := tab.Registers[0]; !got.Value.(state.Timer).Running || got.Value.(state.Timer).ElapsedMS != 0 {
		t.Errorf("pipe timer: %+v", got)
	}
	want := state.Countdown{Deadline: time.Date(2026, 1, 2, 14, 30, 0, 0, time.UTC)}
	if got := tab.Registers[2]; got.Value != want || got.Source != "bot" || got.Size != "large" {
		t.Errorf("pipe countdown: %+v, want %+v", got, want)
	}
	// A malformed command must let pipe read and send what follows it.
	if code, out := w.run("countdown bad NaN\ncountdown done 5m\n", "pipe"); code != 0 || !strings.Contains(out, "positive duration") {
		t.Errorf("pipe with bad input: %d, %q", code, out)
	}
	w.value("my-project", "done")
}

func TestEvery(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	check := func(want float64, args ...string) {
		t.Helper()
		w.ok(append(args, "--every", "10s")...)
		if got := w.value("my-project", "files"); got != (state.Progress{Value: want, Total: 200}) {
			t.Errorf("after %q: %+v, want %v", args, got, want)
		}
	}
	check(1, "progress", "files", "1/200")
	check(1, "progress", "Files", "2/200") // The same register.
	w.now = w.now.Add(10 * time.Second)
	check(3, "progress", "files", "3/200")
	check(200, "progress", "files", "200/200")

	w.ok("counter", "n", "set", "5", "--every", "10s")
	w.ok("counter", "n", "set", "6", "--every", "10s")
	if got := w.value("my-project", "n"); got != (state.Counter{Value: 5}) {
		t.Errorf("counter = %+v", got)
	}
	_, out := w.run("", "log", "x", "--every", "10s")
	if !strings.Contains(out, "--every was ignored") {
		t.Errorf("log --every = %q", out)
	}

	// A problem with the file does not stop the update.
	w.tmp = filepath.Join(w.dir, "missing", "dir")
	if code, out := w.run("", "progress", "files", "4/200", "--every", "10s", "--strict"); code != 0 || !strings.Contains(out, "--every") {
		t.Errorf("= %d, %q", code, out)
	}
	check2 := w.value("my-project", "files")
	if check2 != (state.Progress{Value: 4, Total: 200}) {
		t.Errorf("not sent: %+v", check2)
	}
}

var eachCommand = []string{
	"progress files 1/2", "counter n inc", "counter n set 1", "status s ok", "text t x", "log x", "end", "rm files", "tabs", "pipe",
}

// T6 and T18, with a server that accepts and does not answer as one more case.
func TestNoServer(t *testing.T) {
	t.Parallel()
	var config net.ListenConfig
	silent, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	closed, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	for name, address := range map[string]string{
		"stopped": "http://" + closed.Addr().String(),
		"silent":  "http://" + silent.Addr().String(),
		"not URL": "what is this",
	} {
		for _, command := range eachCommand {
			t.Run(name+"/"+command, func(t *testing.T) {
				t.Parallel()
				w := newWriter(t)
				w.env["STIGGLE_URL"] = address
				start := time.Now()
				code, out := w.run("log x\nprogress a 1\n", strings.Fields(command)...)
				if code != 0 || out == "" || time.Since(start) > 2*time.Second {
					t.Errorf("= %d, %q in %v", code, out, time.Since(start))
				}
				if code, _ = w.run("log x\n", append(strings.Fields(command), "--strict")...); code != 1 {
					t.Errorf("--strict = %d, want 1", code)
				}
			})
		}
	}
}

// stuck is a stream that nobody reads.
type stuck struct{ release chan struct{} }

func (s stuck) Write(p []byte) (int, error) { <-s.release; return len(p), nil }

func TestStandardErrorNotRead(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"unknown", "pipe", "help"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			w := newWriter(t)
			out := stuck{make(chan struct{})}
			defer close(out.release)
			// The question is if it ends. T6 has the exact time.
			start := time.Now()
			code := runClient([]string{command}, 0, w.process(strings.Repeat("bad line\n", 50_000), out, out))
			if took := time.Since(start); code != 0 || took > 10*time.Second {
				t.Errorf("= %d in %v", code, took)
			}
		})
	}
}

// T11 and T12, and the text rules in a line.
func TestPipe(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	var in strings.Builder
	for i := range 200 {
		fmt.Fprintf(&in, "progress files %d/200\n", i+1)
	}
	for range 100 {
		in.WriteString("counter items inc\n")
	}
	in.WriteString("stiggle log -- it's \"done\"  now\n")
	in.WriteString("log --tab other 'to a different tab'\r\n")
	in.WriteString("end")
	if code, out := w.run(in.String(), "pipe", "--tab", "job", "--strict"); code != 0 || out != "" {
		t.Errorf("pipe = %d, %q", code, out)
	}
	if got := w.value("job", "files"); got != (state.Progress{Value: 200, Total: 200}) {
		t.Errorf("files = %+v", got)
	}
	if got := w.value("job", "items"); got != (state.Counter{Value: 100}) {
		t.Errorf("items = %+v", got)
	}
	got := w.tab("job")
	if len(got.Log) != 1 || got.Log[0].Text != `it's "done"  now` || !got.Sources[0].Ended {
		t.Errorf("job = %+v", got)
	}
	if other := w.tab("other"); len(other.Log) != 1 {
		t.Errorf("other = %+v", other)
	}
}

// T10. Each line is in the log, or in a number of discarded lines. This is also
// true on a busy computer, where the lines need more than one second and the
// pipe can discard some too. A number arrives when the second of the server ends.
func TestPipeManyLogLines(t *testing.T) {
	t.Parallel()
	const sent = 1000
	number := func(text, before string) (n int) {
		_, rest, _ := strings.Cut(text, before)
		_, _ = fmt.Sscan(rest, &n)
		return n
	}
	w := newWriter(t)
	start := time.Now()
	code, out := w.run(strings.Repeat("log line\n", sent), "pipe", "--strict")
	byPipe := number(out, "pipe discarded ")
	if (code != 0) != (byPipe > 0) {
		t.Errorf("pipe = %d, %q", code, out)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		stored, discarded := 0, byPipe
		for _, line := range w.tab("my-project").Log {
			if line.Level == "warn" {
				discarded += number(line.Text, "Log lines discarded:")
			} else {
				stored++
			}
		}
		if stored+discarded == sent {
			if seconds := int(time.Since(start).Seconds()) + 2; stored > 20*seconds {
				t.Errorf("%d log lines in %d seconds", stored, seconds)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d lines stored and %d discarded, of %d", stored, discarded, sent)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPipeMistakes(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	// A rejected update does not mean that the server is down.
	code, out := w.run("status s maybe\nlog after\nnot a command\nprogress p x\nlog last\n", "pipe", "--strict")
	if code != 1 || !strings.Contains(out, "maybe") || !strings.Contains(out, "unknown command") {
		t.Errorf("pipe = %d, %q", code, out)
	}
	if got := w.tab("my-project"); len(got.Log) != 2 {
		t.Errorf("log = %+v", got.Log)
	}
	// The same mistake in each line does not fill the output.
	if _, out := w.run(strings.Repeat("log x --size s\n", 5000), "pipe"); strings.Count(out, "\n") > 20 {
		t.Errorf("%d lines of messages", strings.Count(out, "\n"))
	}
	for _, args := range [][]string{{"pipe", "file"}, {"pipe", "--tab"}} {
		if code, out := w.run("log x\n", args...); code != 0 || !strings.Contains(out, "standard input") {
			t.Errorf("%q = %d, %q", args, code, out)
		}
	}
}

type panics struct{ bytes.Buffer }

func (p *panics) Write([]byte) (int, error) { panic("fault") }

func TestFaultDoesNotStopTheWriter(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.ok("log", "x")
	var stderr bytes.Buffer
	if code := runClient([]string{"tabs"}, 0, w.process("", &panics{}, &stderr)); code != 0 || !strings.Contains(stderr.String(), "internal error") {
		t.Errorf("= %d, %q", code, stderr.String())
	}
}

// A quick writer mixes values with events. No value can be lost while the
// server is healthy, and the last state must arrive.
func TestPipeQuickWriter(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	in := strings.Repeat("counter n inc\nlog line\nstatus s running\n", 5000) + "progress p 5000/5000\nstatus s ok\nend\n"
	_, out := w.run(in, "pipe")
	if got := w.value("my-project", "n"); got != (state.Counter{Value: 5000}) {
		t.Errorf("n = %+v, output %q", got, out)
	}
	if got := w.value("my-project", "s"); got != (state.Status{State: "ok"}) {
		t.Errorf("s = %+v", got)
	}
	if got := w.value("my-project", "p"); got != (state.Progress{Value: 5000, Total: 5000}) {
		t.Errorf("p = %+v", got)
	}
	if !w.tab("my-project").Sources[0].Ended {
		t.Error("the end message was lost")
	}
}

func TestPipeWithoutWorkDirectory(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	release := make(chan struct{})
	defer close(release)
	for name, workDir := range map[string]func() (string, error){
		"hangs": func() (string, error) { <-release; return "", nil },
		"fault": func() (string, error) { panic("fault") },
	} {
		reader, writer := io.Pipe()
		var out bytes.Buffer
		p := w.process("", &out, &out)
		p.stdin, p.workDir = reader, workDir
		done := make(chan int, 1)
		go func() { done <- runClient([]string{"pipe"}, 0, p) }()
		start := time.Now()
		if _, err := io.WriteString(writer, strings.Repeat("log x\n", 50_000)); err != nil || time.Since(start) > time.Second {
			t.Errorf("%s: %v, the writer waited %v", name, err, time.Since(start))
		}
		_ = writer.Close()
		if code := <-done; code != 0 || out.Len() == 0 {
			t.Errorf("%s: = %d, %q", name, code, out.String())
		}
	}
}

// With both names, pipe does not need the work directory. Without them, the
// lines that arrive before it answers are kept.
func TestPipeSlowWorkDirectory(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"not needed": {"pipe", "--tab", "job", "--source", "worker"},
		"late":       {"pipe", "--tab", "job"},
	} {
		w := newWriter(t)
		var out bytes.Buffer
		reader, writer := io.Pipe()
		p := w.process("", &out, &out)
		written := make(chan struct{})
		p.stdin, p.workDir = reader, func() (string, error) {
			if name == "not needed" {
				t.Error("pipe looked at the work directory")
			}
			<-written
			return "", nil
		}
		done := make(chan int, 1)
		go func() { done <- runClient(args, 0, p) }()
		if _, err := io.WriteString(writer, strings.Repeat("counter n inc\n", 50_000)); err != nil {
			t.Fatal(err)
		}
		close(written)
		_ = writer.Close()
		if code := <-done; code != 0 || w.value("job", "n") != (state.Counter{Value: 50_000}) {
			t.Errorf("%s: = %d, %q, %+v", name, code, out.String(), w.value("job", "n"))
		}
	}
}

// The report of a loss is shown also after many other messages, and a command
// that must be rejected does not replace a good one.
func TestPipeReports(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	var in strings.Builder
	in.WriteString("progress p 1\nprogress p 100\nprogress p 7 --source !!!\n")
	for i := range 200 {
		fmt.Fprintf(&in, "log x --every %d\n", i)
		fmt.Fprintf(&in, "text t x --level %d --every x%d\n", i, i)
		fmt.Fprintf(&in, "progress q x%d\n", i)
	}
	if _, out := w.run(in.String(), "pipe"); !strings.Contains(out, "more lines with a mistake") {
		t.Errorf("output = %q", out)
	}
	if got := w.value("my-project", "p"); got != (state.Progress{Value: 100, Total: 100}) {
		t.Errorf("p = %+v", got)
	}
}

// The word serve in a mistake of a writer must not stop the script.
func TestServeInAScript(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"typo", "serve"}, {"typo", "--tab", "x", "serve"}, {"--", "serve"}, {"--tab", "serve", "typo"}, {"--source", "serve"}, {"---tab", "log", "serve"}, {"--tab", "--", "serve"},
		{"--tab", "--source", "log", "serve"}, {"--tab=x", "serve"}, {"--tab", "x", "serve"}} {
		var out bytes.Buffer
		if code := Run(args, nil, &out, &out); code != 0 || out.Len() == 0 {
			t.Errorf("Run(%q) = %d, %q", args, code, out.String())
		}
	}
}

// A supervisor gets exit code 1 also if nobody reads the message.
func TestServeMistakeNotRead(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	done := make(chan int, 1)
	go func() { done <- Run([]string{"--bad", "typo", "serve"}, nil, io.Discard, stuck{release}) }()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("= %d, want 1", code)
		}
	case <-time.After(10 * time.Second):
		t.Error("the command waits for a reader of its message")
	}
}

// It changes the work directory of the process, so it is not parallel.
func TestRemovedWorkDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not remove a directory that is in use")
	}
	dir := filepath.Join(t.TempDir(), "job")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if got, err := workDir(); err != nil || filepath.Base(got) != "job" {
		t.Errorf("workDir() = %q, %v", got, err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := workDir(); err == nil {
		t.Errorf("workDir() = %q for a new directory with the old name", got)
	}
}
