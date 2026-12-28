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
	// lockPatience is short: a hook that was killed leaves its lock, and
	// SessionEnd must still have the time to send.
	lockPatience = 300 * time.Millisecond
)

func (p process) hookSession(session string) string {
	return filepath.Join(p.hookDir, hookSessionPrefix+tempstate.Key(session))
}

// lockHooks makes the hooks of one session report one after the other. They are
// separate processes, and without it an old state can arrive after a new one.
// It is best effort: after lockPatience the hook continues without the lock.
func (p process) lockHooks(ctx context.Context, session string) (unlock func()) {
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return func() {}
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return func() {}
	}
	path := filepath.Join(dir, hookLock)
	for start := time.Now(); ; {
		if createHookMarker(path) == nil {
			return func() { _ = os.Remove(path) }
		}
		if ctx.Err() != nil || time.Since(start) > lockPatience {
			return func() { _ = os.Remove(path) } // Its owner is probably dead.
		}
		time.Sleep(3 * time.Millisecond)
	}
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
		return true
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return true
	}
	now := p.now()
	_ = os.Chtimes(dir, now, now)
	if _, err := os.Lstat(filepath.Join(dir, hookEnded)); err == nil && action != endSession {
		return false // This hook is late.
	}

	key := hookMain
	if agent != "" {
		key = hookAgentPrefix + tempstate.Key(agent)
	}
	marker := filepath.Join(dir, key)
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
