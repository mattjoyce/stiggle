package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattjoyce/stiggle/internal/tempstate"
)

const (
	hookMaxAge        = 7 * 24 * time.Hour
	hookSessionPrefix = "session-"
	hookAgentPrefix   = "agent-"
	hookMain          = "main"
	hookEnded         = "ended"
	hookLock          = "lock"
	// lockPatience leaves SessionEnd the time to send.
	lockPatience = 700 * time.Millisecond
)

func (p process) hookSession(session string) string {
	return filepath.Join(p.hookDir, hookSessionPrefix+tempstate.Key(session))
}

// lockHooks makes the hooks of one session report one after the other. They are
// separate processes, and without it an old state can arrive after a new one.
// It is best effort: with a server that needs longer than lockPatience, the hook
// continues without the lock. The next hook then corrects a wrong state.
func (p process) lockHooks(ctx context.Context, session string) (unlock func()) {
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return func() {}
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return func() {}
	}
	ctx, cancel := context.WithTimeout(ctx, lockPatience)
	defer cancel()
	unlock, _ = tempstate.Lock(ctx, filepath.Join(dir, hookLock))
	return unlock
}

// forgetWait is for a report that did not arrive. The notification that comes
// later must then report the wait.
func (p process) forgetWait(session, agent string) {
	_ = os.Remove(filepath.Join(p.hookSession(session), waitName(agent)))
}

func waitName(agent string) string {
	if agent == "" {
		return hookMain
	}
	return hookAgentPrefix + tempstate.Key(agent)
}

// clearHookSession forgets all about a session, but not a lock.
func clearHookSession(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Name() != hookLock {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// hookWaits records changes to this agent's wait. It returns whether the report
// should go to the server. The files are best effort.
func (p process) hookWaits(session, agent string, action waitAction) bool {
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return action != releaseWait // It is not known that this agent waited.
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return action != releaseWait // It is not known that this agent waited.
	}
	now := p.now()
	_ = os.Chtimes(dir, now, now)
	if _, err := os.Lstat(filepath.Join(dir, hookEnded)); err == nil && action != endSession {
		return false // This hook is late.
	}

	marker := filepath.Join(dir, waitName(agent))
	switch action {
	case forgetWaits:
		clearHookSession(dir)
	case endSession:
		clearHookSession(dir)
		_ = createHookMarker(filepath.Join(dir, hookEnded))
		cleanHookWaits(p.hookDir, dir, now)
	case recordWait:
		_ = createHookMarker(marker)
	case notifyWait:
		if anyHookWait(dir) {
			return false
		}
		_ = createHookMarker(marker)
	case releaseWait:
		return os.Remove(marker) == nil && !anyHookWait(dir)
	case resumeWait:
		if err := os.Remove(marker); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return true
		}
		return !anyHookWait(dir)
	}
	return true
}

func anyHookWait(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && (entry.Name() == hookMain || strings.HasPrefix(entry.Name(), hookAgentPrefix)) {
			return true
		}
	}
	return false
}

func createHookMarker(path string) error {
	file, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return file.Close()
}

// cleanHookWaits removes the directories of sessions that were killed.
func cleanHookWaits(root, current string, now time.Time) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), hookSessionPrefix) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if info, err := entry.Info(); path != current && err == nil && now.Sub(info.ModTime()) > hookMaxAge {
			_ = os.RemoveAll(path)
		}
	}
}
