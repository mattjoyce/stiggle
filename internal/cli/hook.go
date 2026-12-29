package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mattjoyce/stiggle/internal/client"
	"github.com/mattjoyce/stiggle/internal/name"
	"github.com/mattjoyce/stiggle/internal/update"
	"github.com/mattjoyce/stiggle/internal/where"
)

// PostToolBatch includes all tool results. Read the whole JSON value up to
// this limit, and keep only the fields used below.
const maxHookInput = 32 << 20

type hookInput struct {
	SessionID        string           `json:"session_id"`
	Directory        string           `json:"cwd"`
	Event            string           `json:"hook_event_name"`
	Tool             string           `json:"tool_name"`
	AgentID          string           `json:"agent_id"`
	Start            string           `json:"source"` // for SessionStart: why it started
	NotificationType string           `json:"notification_type"`
	BackgroundTasks  *backgroundTasks `json:"background_tasks"`
}

// backgroundTasks is true if there are tasks. A nil pointer means that Claude
// Code did not tell.
type backgroundTasks bool

// UnmarshalJSON records whether there are any tasks.
func (b *backgroundTasks) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || data[0] != '[' {
		return errors.New("background_tasks must be an array")
	}
	// The JSON decoder checks the syntax. The entries can contain secrets.
	*b = len(bytes.TrimSpace(data[1:])) > 1
	return nil
}

type waitAction uint8

const (
	resumeWait  waitAction = iota // This agent works again.
	releaseWait                   // This agent stopped. It reports only if it waited.
	recordWait
	notifyWait // The user did not answer yet. Perhaps the wait is known.
	forgetWaits
	endSession // Forget the waits, and ignore hooks that arrive later.
)

type hookReport struct {
	state, text string
	wait        waitAction
	end, remove bool
}

func (in hookInput) report() hookReport {
	switch in.Event {
	case "UserPromptSubmit", "PostToolBatch", "ElicitationResult":
		return hookReport{state: "running"}
	case "SubagentStop":
		// Internal agents of Claude Code also stop, perhaps after the turn.
		return hookReport{state: "running", wait: releaseWait}
	case "PermissionRequest":
		return hookReport{state: "blocked", text: "Permission: " + in.Tool, wait: recordWait}
	case "PreToolUse":
		if in.Tool == "AskUserQuestion" {
			return hookReport{state: "blocked", text: "Question", wait: recordWait}
		}
	case "Elicitation":
		return hookReport{state: "blocked", text: "Question", wait: recordWait}
	case "Notification":
		if in.NotificationType == "permission_prompt" {
			return hookReport{state: "blocked", text: "Permission", wait: notifyWait}
		}
	case "Stop":
		if in.BackgroundTasks == nil {
			return hookReport{state: "idle", end: true}
		}
		if *in.BackgroundTasks {
			return hookReport{state: "running", text: "Background work"}
		}
		// No agent is left that can wait.
		return hookReport{state: "idle", wait: forgetWaits, end: true}
	case "StopFailure":
		return hookReport{state: "error", text: "The turn failed", end: true}
	case "Interrupt":
		return hookReport{state: "idle", wait: forgetWaits, end: true}
	case "SessionEnd":
		return hookReport{wait: endSession, end: true, remove: true}
	}
	return hookReport{}
}

func (p process) runHook() {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }() // A hook fault must never interrupt the session.
		p.hook(ctx)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (p process) hook(ctx context.Context) {
	data, err := io.ReadAll(io.LimitReader(p.stdin, maxHookInput+1))
	if err != nil || len(data) > maxHookInput || ctx.Err() != nil {
		return
	}
	var in hookInput
	if json.Unmarshal(data, &in) != nil || in.SessionID == "" || ctx.Err() != nil {
		return
	}
	report := in.report()
	if in.Event != "SessionStart" && report == (hookReport{}) {
		return
	}

	source := hookSource(in.SessionID)
	if in.Event == "SessionStart" { // The session waits for this hook.
		if in.Start != "compact" {
			unlock := p.lockHooks(ctx, in.SessionID, startPatience)
			clearHookSession(p.hookSession(in.SessionID))
			unlock()
		}
		p.hookStart(ctx, in.Directory, source)
		return
	}
	unlock := p.lockHooks(ctx, in.SessionID, lockPatience)
	defer unlock()
	tab, chosen := p.hookTab(in.Directory, source)
	if ctx.Err() != nil {
		return
	}
	if in.Event == "UserPromptSubmit" {
		in.AgentID = ""
	}
	if !p.hookWaits(in.SessionID, in.AgentID, report.wait) {
		return
	}
	if p.sendHook(ctx, tab, source, chosen, report) && chosen && report.state == "blocked" {
		_ = createHookMarker(filepath.Join(p.hookSession(in.SessionID), hookReported))
	}
}

func hookSource(id string) string {
	n := 0
	for i := range id {
		if n == 8 {
			id = id[:i]
			break
		}
		n++
	}
	source, _, _ := name.Source("claude-" + id)
	return source
}

func (p process) hookTab(cwd, source string) (string, bool) {
	in := where.Input{LookupEnv: p.lookupEnv, Source: source}
	if place, all := where.Given(in); all {
		return place.Tab, true
	}
	in.WorkDir, _ = p.lookupEnv("CLAUDE_PROJECT_DIR")
	if in.WorkDir == "" {
		in.WorkDir = cwd
	}
	if !filepath.IsAbs(in.WorkDir) {
		if work, err := p.workDir(); err == nil {
			in.WorkDir = filepath.Join(work, in.WorkDir)
		}
	}
	place, chosen, _ := where.FindWithChoice(in)
	return place.Tab, chosen
}

func (p process) hookStart(ctx context.Context, cwd, source string) {
	if path, _ := p.lookupEnv("CLAUDE_ENV_FILE"); path != "" {
		if file, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = file.WriteString("export STIGGLE_SOURCE=" + source + "\n")
			_ = file.Close()
		}
	}
	if ctx.Err() != nil {
		return
	}
	tab, chosen := p.hookTab(cwd, source)
	if ctx.Err() != nil {
		return
	}
	tab, _, err := name.Tab(tab)
	if chosen && err == nil {
		_, _ = fmt.Fprintf(p.stdout, "Stiggle shows this session on tab %s.\nUse the stiggle skill to report work with several steps.\n", tab)
		return
	}
	_, _ = io.WriteString(p.stdout, "No Stiggle tab is chosen for this directory.\nUse the stiggle skill before work with several steps. It says how to ask the user one time.\n")
}

// sendHook gives false if the server did not get all of the report.
func (p process) sendHook(ctx context.Context, tab, source string, chosen bool, report hookReport) bool {
	server, err := where.Server(p.lookupEnv)
	if err != nil {
		return false
	}
	// Share one deadline across both operations, including time spent waiting
	// for a reply. The outer deadline also covers input and the file system.
	ctx, cancel := context.WithTimeout(ctx, client.Limit)
	defer cancel()
	c := client.New(server, client.Limit)
	send := func(cmd update.Command) bool {
		if ctx.Err() != nil {
			return false
		}
		cmd.Tab, cmd.Source = tab, source
		_, err := c.Send(ctx, cmd)
		var down *client.DownError
		return !errors.As(err, &down)
	}
	if chosen && !report.remove && !send(update.Command{Verb: update.Status, Name: source, State: report.state, Text: report.text}) {
		return false
	}
	if report.end && !send(update.Command{Verb: update.End}) {
		return false
	}
	// This is last, because perhaps there is time for only one. A register that
	// stays shows an old state, but a source that did not end looks dead.
	return !chosen || !report.remove || send(update.Command{Verb: update.Remove, Name: source})
}
