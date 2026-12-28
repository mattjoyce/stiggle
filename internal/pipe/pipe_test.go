package pipe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
	"github.com/mattjoyce/stiggle/internal/update"
)

type session struct {
	writer   *io.PipeWriter
	done     chan bool
	sent     chan update.Command
	received []update.Command
	warnings []string
}

var errRefused = errors.New("refused")

func start(t *testing.T, parse func(string) (update.Command, error), send func(context.Context, update.Command) error) *session {
	t.Helper()
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	s := &session{writer: writer, done: make(chan bool, 1), sent: make(chan update.Command, 8192)}
	go func() {
		s.done <- Run(t.Context(), reader, Options{
			Parse: parse,
			Send: func(ctx context.Context, cmd update.Command) error {
				s.sent <- cmd
				if send != nil {
					return send(ctx, cmd)
				}
				return nil
			},
			NotSent: func(err error) bool { return errors.Is(err, errRefused) },
			Warn:    func(message string) { s.warnings = append(s.warnings, message) },
		})
	}()
	return s
}

func (s *session) commands() []update.Command {
	for {
		select {
		case cmd := <-s.sent:
			s.received = append(s.received, cmd)
		default:
			return s.received
		}
	}
}

func (s *session) write(t *testing.T, lines string) {
	t.Helper()
	if _, err := io.WriteString(s.writer, lines); err != nil {
		t.Fatal(err)
	}
}

func (s *session) finish(t *testing.T, failed bool) {
	t.Helper()
	if err := s.writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := <-s.done; got != failed {
		t.Errorf("Run failed = %v, want %v; warnings: %v", got, failed, s.warnings)
	}
}

func logCommand(text string) (update.Command, error) {
	return update.Command{Verb: update.Log, Tab: "batch", Source: "worker", Text: text}, nil
}

func counter(source string, value float64, set bool) update.Command {
	return update.Command{Verb: update.Counter, Tab: "batch", Name: "items", Source: source, Value: value, Set: set}
}

func commandsByLine(commands ...update.Command) func(string) (update.Command, error) {
	return func(line string) (update.Command, error) {
		n, err := strconv.Atoi(line)
		if err != nil || n < 0 || n >= len(commands) {
			return update.Command{}, fmt.Errorf("unknown test command %q", line)
		}
		return commands[n], nil
	}
}

func wantCommands(t *testing.T, got, want []update.Command) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("sent = %+v, want %+v", got, want)
	}
}

func TestLogBurstT10(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		core := state.New(time.Minute)
		var lines strings.Builder
		for i := range 1000 {
			fmt.Fprintln(&lines, i)
		}
		n := 0
		start := time.Now()
		failed := Run(t.Context(), strings.NewReader(lines.String()), Options{
			Parse: logCommand,
			Send: func(_ context.Context, cmd update.Command) error {
				if cmd.Text != strconv.Itoa(n) {
					t.Errorf("log %d = %q", n, cmd.Text)
				}
				n++
				_, _, err := core.Log(time.Now(), cmd.Tab, state.LogInput{Text: cmd.Text, Source: cmd.Source})
				return err
			},
		})
		if failed || n != 1000 || time.Since(start) >= time.Second {
			t.Fatalf("log burst: failed = %v, sent = %d, took %v", failed, n, time.Since(start))
		}
		now := start.Add(time.Second)
		core.Tick(now)
		linesOnServer := core.Snapshot(now).Tabs[0].Log
		if len(linesOnServer) != 21 || linesOnServer[20].Level != "warn" ||
			!strings.Contains(linesOnServer[20].Text, "Log lines discarded: 980.") {
			t.Errorf("server log = %+v, want 20 lines and one count of 980 discarded", linesOnServer)
		}
	})
}

func TestNewestProgressWithoutMoreInputT11(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		total := 200.0
		s := start(t, func(line string) (update.Command, error) {
			n, err := strconv.Atoi(line)
			tab, name := "Batch", "Items"
			if n%2 == 0 {
				tab, name = "batch", "items"
			}
			return update.Command{
				Verb: update.Progress, Tab: tab, Name: name, Source: "worker", Value: float64(n), Total: &total,
			}, err
		}, nil)
		var lines strings.Builder
		for i := range 200 {
			fmt.Fprintln(&lines, i+1)
		}
		s.write(t, lines.String())
		synctest.Wait()
		if len(s.commands()) != 1 || s.commands()[0].Value != 1 {
			t.Fatalf("first sends = %+v, want 1/200", s.commands())
		}
		time.Sleep(time.Second - time.Nanosecond)
		synctest.Wait()
		if len(s.commands()) != 1 {
			t.Fatalf("sent %d updates before one second", len(s.commands()))
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if len(s.commands()) != 2 || s.commands()[1].Value != 200 || *s.commands()[1].Total != 200 {
			t.Errorf("sent %+v, want only 1/200 and 200/200", s.commands())
		}
		s.finish(t, false)
	})
}

func TestCounterIncrementsAtEOFT12(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		inc := counter("worker", 1, false)
		s := start(t, func(string) (update.Command, error) { return inc, nil }, nil)
		s.write(t, strings.Repeat("inc\n", 100))
		now := time.Now()
		s.finish(t, false)
		wantCommands(t, s.commands(), []update.Command{inc, counter("worker", 99, false)})
		if elapsed := time.Since(now); elapsed != 0 {
			t.Errorf("EOF flush took %v, want immediate send", elapsed)
		}
	})
}

func TestHoldsNewestWhileFirstSendIsStillRunning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		first := update.Command{Verb: update.Text, Name: "result", Tab: "batch", Source: "worker", Text: "first"}
		second, third := first, first
		second.Text, third.Text = "second", "third"
		s := start(t, commandsByLine(first, second, third), func(_ context.Context, cmd update.Command) error {
			if cmd == first {
				time.Sleep(time.Second)
			}
			return nil
		})
		s.write(t, "0\n")
		synctest.Wait()
		s.write(t, "1\n2\n")
		synctest.Wait()
		wantCommands(t, s.commands(), []update.Command{first})
		time.Sleep(time.Second)
		synctest.Wait()
		wantCommands(t, s.commands(), []update.Command{first, third})
		s.finish(t, false)
	})
}

func TestCounterCoalescing(t *testing.T) {
	t.Parallel()
	set := func(n float64) update.Command { return counter("worker", n, true) }
	inc := func(n float64) update.Command { return counter("worker", n, false) }
	text := update.Command{Verb: update.Text, Tab: "batch", Source: "worker", Name: "items", Text: "working"}
	largest := inc(math.MaxFloat64)
	for _, tc := range []struct {
		name  string
		input []update.Command
		want  []update.Command
	}{
		{"set and increments", []update.Command{inc(2), set(4), inc(3), inc(5)}, []update.Command{set(12)}},
		{"increment after text", []update.Command{text, inc(3), inc(5)}, []update.Command{set(8)}},
		{"text after increment", []update.Command{inc(3), text}, []update.Command{text}},
		{"different sources", []update.Command{inc(2), counter("other", 3, false), counter("other", 5, false)},
			[]update.Command{inc(2), counter("other", 8, false)}},
		{"sources in turn", []update.Command{inc(1), counter("other", 1, false), inc(1), counter("other", 1, false)},
			[]update.Command{inc(2), counter("other", 2, false)}},
		{"the last source is last", []update.Command{inc(1), counter("other", 1, false), inc(1)},
			[]update.Command{counter("other", 1, false), inc(2)}},
		{"a set stays first", []update.Command{set(4), counter("other", 1, false), inc(1), counter("other", 1, false), inc(1)},
			[]update.Command{set(4), counter("other", 2, false), inc(2)}},
		{"not exact", []update.Command{inc(1 << 53), inc(1)}, []update.Command{inc(1 << 53), inc(1)}},
		{"overflow", []update.Command{largest, largest}, []update.Command{largest, largest}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				first := set(7)
				s := start(t, commandsByLine(append([]update.Command{first}, tc.input...)...), nil)
				for i := 0; i <= len(tc.input); i++ {
					s.write(t, strconv.Itoa(i)+"\n")
				}
				s.finish(t, false)
				wantCommands(t, s.commands(), append([]update.Command{first}, tc.want...))
			})
		})
	}
}

func TestLogOrderAndBarriers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		first := counter("worker", 1, true)
		second := counter("worker", 1, true)
		second.Tab = "other"
		next := counter("worker", 2, true)
		otherNext := next
		otherNext.Tab = second.Tab
		log1, _ := logCommand("one")
		log2, _ := logCommand("two")
		status := update.Command{Verb: update.Status, Tab: first.Tab, Source: first.Source, State: "ok"}
		remove := update.Command{Verb: update.Remove, Tab: first.Tab, Source: first.Source, Name: first.Name}
		end := update.Command{Verb: update.End, Tab: first.Tab, Source: first.Source}
		timer := update.Command{Verb: update.Timer, Tab: first.Tab, Source: first.Source, Name: "clock", Action: "start"}
		s := start(t, commandsByLine(first, second, next, otherNext, log1, log2, status, remove, end, timer), nil)
		s.write(t, "0\n1\n")
		synctest.Wait()
		s.write(t, "2\n3\n4\n5\n") // The values must wait, the logs not.
		synctest.Wait()
		s.write(t, "6\n2\n7\n2\n8\n2\n9\n")
		s.finish(t, false)
		wantCommands(t, s.commands(), []update.Command{first, second, log1, log2, next, otherNext, status, next, remove, next, end, next, timer})
	})
}

func TestWaitingClocksKeepTheirOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	start := update.Command{Verb: update.Timer, Tab: "build", Source: "worker", Name: "clock", Action: "start"}
	stop, reset := start, start
	stop.Action, reset.Action = "stop", "reset"
	countdown := update.Command{Verb: update.Countdown, Tab: start.Tab, Source: start.Source, Name: start.Name, Seconds: 90}
	counter := counter("worker", 1, false)
	commands := []update.Command{counter, start, stop, countdown, reset, countdown, start}
	var p plan
	for _, cmd := range commands {
		p.add(cmd)
	}
	for i, want := range commands {
		got, _, found := p.next(now, false)
		if !found || got != want {
			t.Fatalf("command %d is %+v, found %t, want %+v", i, got, found, want)
		}
	}
	if p.size() != 0 {
		t.Errorf("%d commands remain", p.size())
	}
}

func TestClockRetry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		command update.Command
		notSent bool
		sent    bool
	}{
		{update.Command{Verb: update.Countdown, Seconds: 90}, false, false},
		{update.Command{Verb: update.Countdown, Seconds: 90}, true, true},
		{update.Command{Verb: update.Countdown, Deadline: now}, false, true},
		{update.Command{Verb: update.Timer, Action: "start"}, false, true},
	} {
		e := engine{current: tc.command, notSent: func(error) bool { return tc.notSent }}
		e.finish(errors.New("unavailable"), now)
		got, _, found := e.plan.next(now, false)
		if found != tc.sent || found && got != tc.command {
			t.Errorf("%+v, not sent %t: retry %+v (%t), want retry %t", tc.command, tc.notSent, got, found, tc.sent)
		}
	}
}

// A failure loses only the command that was on its way.
func TestRecoversWithAllThatWaited(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		inc := counter("worker", 1, false)
		offline, _ := logCommand("offline")
		later, _ := logCommand("later")
		online, _ := logCommand("online")
		end := update.Command{Verb: update.End, Tab: inc.Tab, Source: inc.Source}
		s := start(t, commandsByLine(inc, offline, later, online, end), func(_ context.Context, cmd update.Command) error {
			if cmd == offline {
				return errors.New("unavailable")
			}
			return nil
		})
		s.write(t, "0\n0\n1\n")
		synctest.Wait()
		s.write(t, "0\n2\n4\n0\n")
		time.Sleep(time.Second - time.Nanosecond)
		synctest.Wait()
		wantCommands(t, s.commands(), []update.Command{inc, offline})
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		s.write(t, "3\n")
		s.finish(t, true)
		wantCommands(t, s.commands(), []update.Command{inc, offline, counter("worker", 2, false), later, end, online, inc})
		wantWarnings(t, s.warnings, "lost 1 commands", "unavailable")
	})
}

func TestHangingSendsDoNotBlockWriter(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		inc := counter("worker", 1, false)
		log, _ := logCommand("line")
		s := start(t, commandsByLine(log, inc), func(ctx context.Context, _ update.Command) error {
			<-ctx.Done()
			return ctx.Err()
		})
		s.write(t, "0\n")
		synctest.Wait()
		s.write(t, "1\n")
		synctest.Wait()
		at := time.Now()
		s.write(t, strings.Repeat("0\n", maxWaiting+40))
		if time.Since(at) != 0 {
			t.Fatal("first hanging send delayed the writer")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		wantCommands(t, s.commands(), []update.Command{log, inc})

		at = time.Now()
		s.write(t, "1\n0\n")
		if time.Since(at) != 0 {
			t.Fatal("second hanging send delayed the writer")
		}
		s.finish(t, true)
		if elapsed := time.Since(at); elapsed != time.Second {
			t.Errorf("EOF during a hang took %v, want 1s", elapsed)
		}
		wantCommands(t, s.commands(), []update.Command{log, inc})
		wantWarnings(t, s.warnings, "lost 2 commands", "the last 1025 commands", "discarded 41 log lines", "first problem")
	})
}

func TestHealthyDrainMayTakeMoreThanTwoSeconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := start(t, logCommand, func(context.Context, update.Command) error {
			time.Sleep(750 * time.Millisecond)
			return nil
		})
		at := time.Now()
		s.write(t, "one\ntwo\nthree\nfour\nfive")
		s.finish(t, false)
		if elapsed := time.Since(at); len(s.commands()) != 5 || elapsed != 3750*time.Millisecond {
			t.Errorf("sent %d updates in %v, want 5 in 3.75s", len(s.commands()), elapsed)
		}
	})
}

func TestCancelWhileReadAndSendAreBlocked(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer func() { _ = writer.Close() }()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan bool, 1)
		started := make(chan struct{})
		go func() {
			done <- Run(ctx, reader, Options{
				Parse: logCommand,
				Send: func(ctx context.Context, _ update.Command) error {
					close(started)
					<-ctx.Done()
					return ctx.Err()
				},
			})
		}()
		if _, err := io.WriteString(writer, "one\n"); err != nil {
			t.Fatal(err)
		}
		<-started
		synctest.Wait()
		at := time.Now()
		cancel()
		if failed := <-done; !failed || time.Since(at) != 0 {
			t.Errorf("cancel returned %v in %v, want failure immediately", failed, time.Since(at))
		}
	})
}

func TestInputLimitsAndLineNumbers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		long := strings.Repeat("x", 3<<20)
		maxLine := strings.Repeat("x", lineLimit)
		lines := long + "\n\n \t\r\n" + strings.Repeat("bad\r\n", 100_000) + maxLine + "\r\nlast"
		var sent, warnings []string
		failed := Run(t.Context(), strings.NewReader(lines), Options{
			Parse: func(line string) (update.Command, error) {
				if line == "bad" {
					return update.Command{}, errors.New("unknown command")
				}
				return logCommand(line)
			},
			Send: func(_ context.Context, cmd update.Command) error {
				sent = append(sent, cmd.Text)
				return nil
			},
			Warn: func(message string) { warnings = append(warnings, message) },
		})
		if !failed || !slices.Equal(sent, []string{maxLine, "last"}) {
			t.Errorf("failed = %v, lengths of sent lines = %v", failed, sentLengths(sent))
		}
		wantWarnings(t, warnings, "line 4: unknown command", "99999 more lines", "discarded 1 lines longer than 65536")
	})
}

func TestReadErrorStillFlushesLastLine(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		go func() {
			_, _ = io.WriteString(writer, "first\nlast")
			_ = writer.CloseWithError(errors.New("input closed early"))
		}()
		var sent, warnings []string
		failed := Run(t.Context(), reader, Options{
			Parse: logCommand,
			Send: func(_ context.Context, cmd update.Command) error {
				sent = append(sent, cmd.Text)
				return nil
			},
			Warn: func(message string) { warnings = append(warnings, message) },
		})
		if !failed || !slices.Equal(sent, []string{"first", "last"}) {
			t.Errorf("failed = %v, sent = %v", failed, sent)
		}
		wantWarnings(t, warnings, "input closed early")
	})
}

// The server refuses at once, and then does not answer the last attempt.
func TestEndWithoutServer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		n := 0
		s := start(t, logCommand, func(ctx context.Context, _ update.Command) error {
			if n++; n == 1 {
				return errors.New("refused")
			}
			<-ctx.Done()
			return ctx.Err()
		})
		at := time.Now()
		s.write(t, "one\ntwo\nthree\n")
		s.finish(t, true)
		if elapsed := time.Since(at); elapsed != lastTries {
			t.Errorf("took %v, want %v", elapsed, lastTries)
		}
	})
}

// Many statuses of one register wait as one, so nothing is discarded.
func TestOldStatusIsReplaced(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		inc := counter("worker", 1, false)
		status := update.Command{Verb: update.Status, Tab: inc.Tab, Source: inc.Source, Name: "state", State: "running"}
		failed := status
		failed.Name, failed.State = "build", "error"
		last := status
		last.State = "ok"
		release := make(chan struct{})
		s := start(t, commandsByLine(inc, status, last, failed), func(context.Context, update.Command) error {
			<-release
			return nil
		})
		s.write(t, "3\n"+strings.Repeat("0\n1\n", 5000)+"2\n")
		synctest.Wait()
		close(release)
		s.finish(t, false)
		wantCommands(t, s.commands(), []update.Command{failed, counter("worker", 5000, false), last})
	})
}

// Different events have a limit. The newest is kept.
func TestManyEvents(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		s := start(t, func(line string) (update.Command, error) {
			return update.Command{Verb: update.Status, Tab: "batch", Source: "worker", Name: line, State: "ok"}, nil
		}, func(context.Context, update.Command) error {
			<-release
			return nil
		})
		for i := range maxWaiting + 500 {
			s.write(t, strconv.Itoa(i)+"\n")
		}
		synctest.Wait()
		close(release)
		s.finish(t, true)
		got := s.commands()
		if last := got[len(got)-1].Name; last != strconv.Itoa(maxWaiting+499) || len(got) != 1+maxWaiting {
			t.Errorf("sent %d, last %s", len(got), last)
		}
		wantWarnings(t, s.warnings, "too many waited")
	})
}

// An outage loses nothing that waits: each value and each inc arrives when the
// server is back.
func TestOutage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		files := map[string]float64{}
		total := 0.0
		s := start(t, func(line string) (update.Command, error) {
			if line == "inc" {
				return counter("worker", 1, false), nil
			}
			return update.Command{Verb: update.Progress, Tab: "batch", Source: "worker", Name: line[:1], Value: float64(len(line))}, nil
		}, func(_ context.Context, cmd update.Command) error {
			if down := time.Since(began); down > 2*time.Second && down < 30*time.Second {
				return errRefused
			}
			if cmd.Verb == update.Counter {
				total += cmd.Value
			} else {
				files[cmd.Name] = cmd.Value
			}
			return nil
		})
		for step := 1; step <= 10; step++ {
			for _, file := range []string{"a", "b", "c", "d"} {
				s.write(t, strings.Repeat(file, step)+"\n")
			}
			s.write(t, "inc\n")
			time.Sleep(time.Second)
		}
		time.Sleep(time.Hour)
		s.finish(t, false)
		if total != 10 || files["a"] != 10 || files["b"] != 10 || files["c"] != 10 || files["d"] != 10 {
			t.Errorf("total = %v, files = %v, want 10 for each", total, files)
		}
	})
}

// A value that the server perhaps has can be sent again, but not an inc.
func TestNoAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, inc := counter("worker", 5, true), counter("worker", 1, false)
		inc.Name = "other"
		var silent atomic.Bool
		silent.Store(true)
		s := start(t, commandsByLine(set, inc), func(ctx context.Context, _ update.Command) error {
			if !silent.Load() {
				return nil
			}
			<-ctx.Done()
			return ctx.Err()
		})
		s.write(t, "0\n")
		time.Sleep(1500 * time.Millisecond)
		silent.Store(false)
		time.Sleep(time.Minute)
		silent.Store(true)
		s.write(t, "1\n")
		time.Sleep(1500 * time.Millisecond)
		silent.Store(false)
		s.finish(t, true)
		wantCommands(t, s.commands(), []update.Command{set, set, inc})
	})
}

// With a slow server, neither a busy register nor a log line waits for ever.
func TestFairTurns(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		last := map[string]time.Time{}
		s := start(t, func(line string) (update.Command, error) {
			if line == "log" {
				return logCommand(line)
			}
			return update.Command{Verb: update.Text, Tab: "batch", Source: "worker", Name: line, Text: line}, nil
		}, func(_ context.Context, cmd update.Command) error {
			time.Sleep(200 * time.Millisecond)
			if gap := time.Since(last[cmd.Name]); !last[cmd.Name].IsZero() && gap > 6*time.Second {
				t.Errorf("%q waited %v", cmd.Name, gap)
			}
			last[cmd.Name] = time.Now()
			return nil
		})
		for i := range 6000 {
			s.write(t, "busy\nr"+strconv.Itoa(i%10)+"\n")
			if i%100 == 0 {
				s.write(t, "log\n")
			}
			time.Sleep(10 * time.Millisecond)
		}
		s.finish(t, false)
		if len(last) != 12 {
			t.Errorf("%d of 12 were sent", len(last))
		}
	})
}

// The time after the end: one problem does not lose the rest, and a slow server
// loses log lines before it loses the last state.
func TestAfterTheEnd(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		problem int
	}{{"one refusal", 40}, {"slow", -1}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ok := update.Command{Verb: update.Status, Tab: "batch", Name: "state", State: "ok"}
				n := 0
				s := start(t, func(line string) (update.Command, error) {
					if line == "ok" {
						return ok, nil
					}
					return logCommand(line)
				}, func(context.Context, update.Command) error {
					time.Sleep(100 * time.Millisecond)
					if n++; n == tc.problem {
						return errRefused
					}
					return nil
				})
				s.write(t, strings.Repeat("log\n", 1000)+"ok\n")
				at := time.Now()
				s.finish(t, true)
				got := s.commands()
				if took := time.Since(at); took > 7*time.Second || got[len(got)-1] != ok {
					t.Errorf("took %v, last = %+v", took, got[len(got)-1])
				}
			})
		})
	}
}

// A retry must have its turn also if the first failure is near the end.
func TestRetryAfterTheEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		n := 0
		s := start(t, commandsByLine(update.Command{Verb: update.Status, Tab: "batch", Name: "state", State: "running"}),
			func(ctx context.Context, _ update.Command) error {
				if n++; n > 1 {
					return nil
				}
				<-ctx.Done()
				return ctx.Err()
			})
		s.write(t, "0\n")
		time.Sleep(700 * time.Millisecond)
		s.finish(t, false)
		if n != 2 {
			t.Errorf("%d attempts, want 2", n)
		}
	})
}

// If only log lines wait, Run ends when their time is over. A slow last command
// does not make the limit longer.
func TestLimitsAfterTheEnd(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		parse func(string) (update.Command, error)
		limit time.Duration
	}{
		{"log lines", logCommand, timeForLogs + interval},
		{"events", func(line string) (update.Command, error) {
			return update.Command{Verb: update.Status, Tab: "batch", Source: "worker", Name: line, State: "ok"}, nil
		}, timeForAll},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := start(t, tc.parse, func(ctx context.Context, _ update.Command) error {
					select {
					case <-time.After(930 * time.Millisecond):
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				})
				for i := range 20 {
					s.write(t, strconv.Itoa(i)+"\n")
				}
				at := time.Now()
				s.finish(t, true)
				if took := time.Since(at); took > tc.limit {
					t.Errorf("took %v, want a maximum of %v", took, tc.limit)
				}
			})
		})
	}
}

// A command that waits again after a failure does not make the limits larger.
func TestLimitsInAnOutage(t *testing.T) {
	t.Parallel()
	for name, verb := range map[string]update.Verb{"log lines": update.Log, "events": update.Status} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var p plan
			added := 0
			add := func() {
				p.add(update.Command{Verb: verb, Tab: "batch", Source: "worker", Name: strconv.Itoa(added), State: "ok"})
				added++
			}
			for range maxWaiting {
				add()
			}
			for range 50 {
				cmd, _, found := p.next(time.Now(), true)
				if !found {
					t.Fatal("nothing waits")
				}
				for range 10 {
					add()
				}
				p.putBack(cmd)
				if p.size() > maxWaiting {
					t.Fatalf("%d wait", p.size())
				}
			}
			if lost := p.lostLogs + p.lostEvents; lost+p.size() != added {
				t.Errorf("%d lost and %d wait, of %d", lost, p.size(), added)
			}
		})
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := start(t, func(string) (update.Command, error) { panic("in parse") }, nil)
		s.write(t, "one\n")
		s.write(t, strings.Repeat("two\n", 50_000))
		s.finish(t, true)
		wantWarnings(t, s.warnings, "in parse")
	})
	synctest.Test(t, func(t *testing.T) {
		s := start(t, logCommand, func(context.Context, update.Command) error { panic("in send") })
		s.write(t, "one\n")
		s.write(t, strings.Repeat("two\n", 50_000))
		s.finish(t, true)
		if last := s.warnings[len(s.warnings)-1]; !strings.Contains(last, "in send") {
			t.Errorf("warnings = %q", s.warnings)
		}
	})
}

func TestRemoveWithoutLineEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		remove := update.Command{Verb: update.Remove, Tab: "batch", Name: "files"}
		s := start(t, commandsByLine(remove), nil)
		s.write(t, "0\n0")
		s.finish(t, true)
		wantCommands(t, s.commands(), []update.Command{remove})
		wantWarnings(t, s.warnings, "line 2: rm on the last line")
	})
}

func sentLengths(lines []string) []int {
	lengths := make([]int, len(lines))
	for i, line := range lines {
		lengths[i] = len(line)
	}
	return lengths
}

func wantWarnings(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("warnings = %q, want %q", got, want)
		return
	}
	for i, part := range want {
		if !strings.Contains(got[i], part) {
			t.Errorf("warning = %q, want it to contain %q", got[i], part)
		}
	}
}
