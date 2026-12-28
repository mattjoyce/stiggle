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
			apply(model, commands[n], &wantLog)
			return commands[n], err
		},
		Send: func(_ context.Context, cmd update.Command) error {
			time.Sleep(time.Duration(delays.IntN(slowest)) * time.Millisecond)
			apply(server, cmd, &gotLog)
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
	cmd.Verb = []update.Verb{
		update.Counter, update.Counter, update.Counter, update.Counter, update.Progress, update.Progress,
		update.Text, update.Log, update.Status, update.Remove, update.End,
	}[r.IntN(11)]
	cmd.Set = cmd.Verb == update.Counter && r.IntN(5) == 0
	return cmd
}

func apply(core *state.Core, cmd update.Command, log *[]string) {
	var in state.Input
	switch cmd.Verb {
	case update.Log:
		*log = append(*log, cmd.Text)
		return
	case update.End:
		_, _, _ = core.End(time.Now(), cmd.Tab, cmd.Source)
		return
	case update.Remove:
		_, _, _ = core.RemoveRegister(time.Now(), cmd.Tab, cmd.Name, state.Seen{})
		return
	case update.Progress:
		in = state.SetProgress{Value: cmd.Value, Total: cmd.Total}
	case update.Text:
		in = state.SetText{Value: cmd.Text}
	case update.Status:
		in = state.SetStatus{State: cmd.State, Text: cmd.Text}
	default:
		in = state.IncCounter{By: &cmd.Value}
		if cmd.Set {
			in = state.SetCounter{Value: cmd.Value}
		}
	}
	_, _, _ = core.Put(time.Now(), cmd.Tab, cmd.Name, state.Update{Source: cmd.Source, Input: in})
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
