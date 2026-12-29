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
	// startPatience is short, because the session waits for its first hook.
	startPatience = 100 * time.Millisecond
)

func (p process) hookSession(session string) string {
	return filepath.Join(p.hookDir, hookSessionPrefix+tempstate.Key(session))
}

// lockHooks makes the hooks of one session report one after the other. They are
// separate processes, and without it an old state can arrive after a new one.
// It is best effort: with a server that needs longer than patience, the hook
// continues without the lock. The next hook then corrects a wrong state.
func (p process) lockHooks(ctx context.Context, session string, patience time.Duration) (unlock func()) {
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return func() {}
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return func() {}
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	unlock, _ = tempstate.Lock(ctx, filepath.Join(dir, hookLock))
	return unlock
}

func waitName(agent string) string {
	if agent == "" {
		return hookMain
	}
	return hookAgentPrefix + tempstate.Key(agent)
}

// clearHookSession forgets all about a session, but not the lock and its queue.
func clearHookSession(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Name() != hookLock && !strings.HasPrefix(entry.Name(), hookLock+".") {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// hookWaits records changes to this agent's wait. It gives the report for the
// server, and whether to send it. The files are best effort. They say who waits
// and why, and not what the server knows, because a failed update does not tell.
func (p process) hookWaits(session, agent string, report hookReport) (hookReport, bool) {
	action := report.wait
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return report, action != releaseWait // It is not known that this agent waited.
	}
	dir := p.hookSession(session)
	if _, err := tempstate.OpenDir(dir); err != nil {
		return report, action != releaseWait // It is not known that this agent waited.
	}
	now := p.now()
	_ = os.Chtimes(dir, now, now)
	if _, err := os.Lstat(filepath.Join(dir, hookEnded)); err == nil && action != endSession {
		return report, false // This hook is late.
	}

	marker := filepath.Join(dir, waitName(agent))
	switch action {
	case forgetWaits:
		clearHookSession(dir)
	case endSession:
		clearHookSession(dir)
		_ = os.WriteFile(filepath.Join(dir, hookEnded), nil, 0o600)
		cleanHookWaits(p.hookDir, dir, now)
	case recordWait:
		_ = os.WriteFile(marker, []byte(report.text), 0o600)
	case notifyWait:
		if text, waits := newestHookWait(dir); waits {
			if text != "" { // A hook that was killed can leave an empty file.
				report.text = text // Send it again. It names the tool.
			}
		} else {
			_ = os.WriteFile(marker, []byte(report.text), 0o600)
		}
	case releaseWait:
		if os.Remove(marker) != nil {
			return report, false
		}
		_, waits := newestHookWait(dir)
		return report, !waits
	case resumeWait:
		if err := os.Remove(marker); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return report, true
		}
		_, waits := newestHookWait(dir)
		return report, !waits
	}
	return report, true
}

// newestHookWait gives the text of the wait that started last.
func newestHookWait(dir string) (text string, waits bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	var newest time.Time
	for _, entry := range entries {
		if !entry.Type().IsRegular() || (entry.Name() != hookMain && !strings.HasPrefix(entry.Name(), hookAgentPrefix)) {
			continue
		}
		info, err := entry.Info()
		if err != nil || (waits && info.ModTime().Before(newest)) {
			continue
		}
		data, _ := os.ReadFile(filepath.Clean(filepath.Join(dir, entry.Name())))
		text, waits, newest = string(data), true, info.ModTime()
	}
	return text, waits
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
