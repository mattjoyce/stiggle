package serve

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
)

const (
	// saveInterval is the most that a killed server loses.
	saveInterval = 2 * time.Second
	// lastSaveLimit is for a disk that does not answer. With stopLimit it is
	// less than the 10 seconds that some supervisors wait before they kill.
	lastSaveLimit = 3 * time.Second
	// repeatInterval is the time before the same fault is written again.
	repeatInterval = 10 * time.Minute
)

// file is where the tabs are stored. A Save after an error writes all that is
// missing.
type file interface {
	Save(ctx context.Context, tabs []state.Tab) error
	Close() error
}

// startKeeper stores the changes at each interval. A fault of the file does
// not stop the server: updates are accepted and the keeper tries again.
//
// The function stop stores the last changes and closes the file.
func startKeeper(live *hub.Hub, file file, say func(string)) (stop func() error) {
	last, result := make(chan struct{}), make(chan error, 1)
	go func() {
		k := keeper{live: live, file: file, say: say}
		ticker := time.NewTicker(saveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				k.save(time.Now())
			case <-last:
				result <- k.finish()
				return
			}
		}
	}()
	return func() error {
		close(last)
		select {
		case err := <-result:
			return err
		case <-time.After(lastSaveLimit):
			return errors.New("the disk of the database does not answer; the last changes are perhaps not stored")
		}
	}
}

type keeper struct {
	live *hub.Hub
	file file
	say  func(string)

	seq    uint64 // Of the last snapshot that was stored.
	fault  string // Of the last save, or empty.
	saidAt time.Time
}

// save does nothing if there was no event. A change always gives an event,
// but it can arrive after the snapshot that contains the change.
func (k *keeper) save(now time.Time) {
	snapshot := k.live.Snapshot()
	if snapshot.Seq == k.seq && k.fault == "" {
		return
	}
	if err := k.file.Save(context.Background(), snapshot.Tabs); err != nil {
		if fault := err.Error(); fault != k.fault || now.Sub(k.saidAt) >= repeatInterval {
			k.fault, k.saidAt = fault, now
			k.say(fmt.Sprintf("stiggle: the changes are not stored; the server continues and tries again: %v\n", err))
		}
		return
	}
	k.seq = snapshot.Seq
	if k.fault != "" {
		k.fault = ""
		k.say("stiggle: the changes are stored again.\n")
	}
}

// finish always saves, because a value can wait for its event.
func (k *keeper) finish() error {
	err := k.file.Save(context.Background(), k.live.Snapshot().Tabs)
	if err != nil {
		err = fmt.Errorf("the last changes are not stored: %w", err)
	}
	return errors.Join(err, k.file.Close())
}
