package cli

import (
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
)

// hookWaits records changes to this agent's wait. It returns whether the report
// should go to the server. The files are best effort. Separate invocations can
// race between a marker change and an HTTP request.
func (p process) hookWaits(session, agent string, action waitAction) bool {
	if _, err := tempstate.OpenDir(p.hookDir); err != nil {
		return true
	}
	dir := filepath.Join(p.hookDir, hookSessionPrefix+tempstate.Key(session))
	if action == forgetWaits {
		_ = os.RemoveAll(dir)
		return true
	}
	created, err := tempstate.OpenDir(dir)
	if err != nil {
		return true
	}
	now := p.now()
	_ = os.Chtimes(dir, now, now)
	if created {
		cleanHookWaits(p.hookDir, dir, now)
	}

	key := hookMain
	if agent != "" {
		key = hookAgentPrefix + tempstate.Key(agent)
	}
	marker := filepath.Join(dir, key)
	switch action {
	case recordWait:
		createHookMarker(marker)
	case notifyWait:
		if !anyHookWait(dir) {
			createHookMarker(marker)
		}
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

func createHookMarker(path string) {
	file, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_ = file.Close()
	}
}

// A new session is the only operation that can grow the set of directories.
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
