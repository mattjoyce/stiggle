package pipe

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
	"github.com/mattjoyce/stiggle/internal/update"
)

// A slow server must get the same result as one that gets each command at once.
func TestSameResultAsOneByOne(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1000) {
		synctest.Test(t, func(t *testing.T) { compareWithModel(t, seed) })
	}
}

func compareWithModel(t *testing.T, seed uint64) {
	r, delays := rand.New(rand.NewPCG(seed, 1)), rand.New(rand.NewPCG(seed, 2))
	slowest := []int{1, 10, 200, 900}[r.IntN(4)]
	commands := make([]update.Command, 1+r.IntN(300))
	for i := range commands {
		commands[i] = randomCommand(r, i)
	}
	model, server := state.New(time.Minute), state.New(time.Minute)
	modelTime, serverTime := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC), time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	var wantLog, gotLog []string
	reader, writer := io.Pipe()
	go func() {
		for i := range commands {
			_, _ = fmt.Fprintln(writer, i)
			if r.IntN(10) == 0 {
				time.Sleep(time.Duration(r.IntN(2500)) * time.Millisecond)
			}
		}
		if slowest > 10 {
			time.Sleep(time.Hour) // The time after the end has its own tests.
		}
		_ = writer.Close()
	}()
	failed := Run(t.Context(), reader, Options{
		Parse: func(line string) (update.Command, error) {
			n, err := strconv.Atoi(line)
			apply(model, &modelTime, commands[n], &wantLog)
			return commands[n], err
		},
		Send: func(_ context.Context, cmd update.Command) error {
			time.Sleep(time.Duration(delays.IntN(slowest)) * time.Millisecond)
			apply(server, &serverTime, cmd, &gotLog)
			return nil
		},
		NotSent: func(error) bool { return false },
		Warn:    func(message string) { t.Errorf("seed %d: %s", seed, message) },
	})
	if got, want := values(server), values(model); failed || got != want || !slices.Equal(gotLog, wantLog) {
		t.Errorf("seed %d: got %s, want %s; logs: got %v, want %v", seed, got, want, gotLog, wantLog)
	}
}

func randomCommand(r *rand.Rand, line int) update.Command {
	pick := func(words ...string) string { return words[r.IntN(len(words))] }
	cmd := update.Command{
		Tab: pick("a", "A", "b"), Name: pick("x", "X", "y", "z"), Source: pick("one", "two"),
		Value: float64(r.IntN(9) - 2), Text: strconv.Itoa(line), State: pick("running", "ok", "error"),
	}
	verbs := []update.Verb{
		update.Counter, update.Counter, update.Counter, update.Counter, update.Progress, update.Progress,
		update.Text, update.Log, update.Status, update.Remove, update.End, update.Timer, update.Countdown,
	}
	cmd.Verb = verbs[r.IntN(len(verbs))]
	cmd.Set = cmd.Verb == update.Counter && r.IntN(5) == 0
	switch cmd.Verb {
	case update.Timer:
		cmd.Action = pick("start", "stop", "reset")
	case update.Countdown:
		cmd.Seconds = float64(1 + r.IntN(60))
	}
	return cmd
}

func apply(core *state.Core, now *time.Time, cmd update.Command, log *[]string) {
	// Advance the state clock only on the commands that use it in their
	// values, so neither the send delays nor combined values change it.
	if cmd.Verb == update.Timer || cmd.Verb == update.Countdown {
		*now = now.Add(time.Second)
	}
	var in state.Input
	switch cmd.Verb {
	case update.Log:
		*log = append(*log, cmd.Text)
		return
	case update.End:
		_, _, _ = core.End(*now, cmd.Tab, cmd.Source)
		return
	case update.Remove:
		_, _, _ = core.RemoveRegister(*now, cmd.Tab, cmd.Name, state.Seen{})
		return
	case update.Progress:
		in = state.SetProgress{Value: cmd.Value, Total: cmd.Total}
	case update.Text:
		in = state.SetText{Value: cmd.Text}
	case update.Status:
		in = state.SetStatus{State: cmd.State, Text: cmd.Text}
	case update.Timer:
		in = state.TimerAction{Action: cmd.Action}
	case update.Countdown:
		in = state.SetCountdown{Seconds: &cmd.Seconds}
	default:
		in = state.IncCounter{By: &cmd.Value}
		if cmd.Set {
			in = state.SetCounter{Value: cmd.Value}
		}
	}
	_, _, _ = core.Put(*now, cmd.Tab, cmd.Name, state.Update{Source: cmd.Source, Input: in})
}

// values maps each register to its type and value. fmt sorts the keys.
func values(core *state.Core) string {
	all := map[string]string{}
	for _, tab := range core.Snapshot(time.Now()).Tabs {
		for _, r := range tab.Registers {
			all[tab.Name+"/"+r.Name] = fmt.Sprintf("%s %+v by %s", r.Type, r.Value, r.Source)
		}
	}
	return fmt.Sprint(all)
}
