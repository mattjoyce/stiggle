package serve

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
)

// fakeFile records what it gets. A real disk cannot fail on command.
type fakeFile struct {
	mu     sync.Mutex
	fault  error
	saves  int
	logs   int // Log lines of the last good save.
	closed bool
	hang   chan struct{} // If it is not nil, Save waits for it.
}

func (f *fakeFile) Save(_ context.Context, tabs []state.Tab) error {
	if f.hang != nil {
		<-f.hang
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fault != nil {
		return f.fault
	}
	f.saves++
	f.logs = 0
	for _, tab := range tabs {
		f.logs += len(tab.Log)
	}
	return nil
}

func (f *fakeFile) Close() error { f.closed = true; return nil }

func (f *fakeFile) fail(fault error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = fault
}

// pass lets the time pass, and then lets the keeper finish its work.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func addLine(t *testing.T, live *hub.Hub) {
	t.Helper()
	if _, err := live.Log("t", state.LogInput{Source: "s", Text: "x"}); err != nil {
		t.Fatal(err)
	}
}

func TestKeeperSavesChangesOnly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		live, f := hub.New(time.Minute), &fakeFile{}
		stop := startKeeper(live, f, func(message string) { t.Errorf("message: %s", message) })
		addLine(t, live)
		pass(saveInterval + time.Millisecond)
		if f.saves != 1 || f.logs != 1 {
			t.Errorf("after the first interval: %d saves, %d lines, want 1 and 1", f.saves, f.logs)
		}
		pass(10 * saveInterval)
		if f.saves != 1 {
			t.Errorf("%d saves with no change, want 1", f.saves)
		}
		addLine(t, live)
		live.Close()
		if err := stop(); err != nil || f.logs != 2 || !f.closed {
			t.Errorf("stop = %v, %d lines, closed %v; want nil, 2, true", err, f.logs, f.closed)
		}
	})
}

// A disk that fails does not stop the updates, and all of them are stored when
// it operates again.
func TestKeeperContinuesAfterAFault(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		live, f := hub.New(time.Minute), &fakeFile{fault: errors.New("the disk is full")}
		var said []string
		stop := startKeeper(live, f, func(message string) { said = append(said, message) })
		addLine(t, live)
		pass(repeatInterval - time.Second)
		if len(said) != 1 || !strings.Contains(said[0], "the disk is full") {
			t.Fatalf("messages = %q, want one with the fault", said)
		}
		addLine(t, live)
		pass(2 * saveInterval)
		if len(said) != 2 {
			t.Errorf("messages = %q, want the fault a second time", said)
		}
		f.fail(nil)
		pass(saveInterval)
		if f.logs != 2 || len(said) != 3 || !strings.Contains(said[2], "stored again") {
			t.Errorf("%d lines stored, messages = %q", f.logs, said)
		}
		f.fail(errors.New("the disk is gone"))
		live.Close()
		if err := stop(); err == nil || !strings.Contains(err.Error(), "the disk is gone") || !f.closed {
			t.Errorf("stop = %v, closed %v; want the fault, true", err, f.closed)
		}
	})
}

// A network drive can stop to answer. Updates and the stop do not wait for it.
func TestKeeperWithADiskThatHangs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		live, f := hub.New(time.Minute), &fakeFile{hang: make(chan struct{})}
		stop := startKeeper(live, f, func(string) {})
		addLine(t, live)
		pass(5 * saveInterval)
		began := time.Now()
		addLine(t, live)
		if waited := time.Since(began); waited != 0 {
			t.Errorf("the update waited %v", waited)
		}
		live.Close()
		if err := stop(); err == nil || time.Since(began) != lastSaveLimit {
			t.Errorf("stop = %v after %v, want an error after %v", err, time.Since(began), lastSaveLimit)
		}
		close(f.hang)
	})
}

func TestSpeaker(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	say, finish := speaker(&out)
	want := []string{"a", "b", "c"}
	for _, message := range want {
		say(message)
	}
	finish()
	if got := out.String(); got != strings.Join(want, "") {
		t.Errorf("written: %q, want %q", got, slices.Concat(want))
	}
	say("late") // The keeper can say something after a stop that was too slow.
}
