package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/client"
	"github.com/mattjoyce/stiggle/internal/state"
	"github.com/mattjoyce/stiggle/internal/tempstate"
)

const (
	hookParent = "AAAAAAAA-1111"
	hookChild  = "BBBBBBBB-2222"
	parentName = "claude-aaaaaaaa"
	childName  = "claude-bbbbbbbb"
)

func hookJSON(event, session, fields string) string {
	return fmt.Sprintf(`{"hook_event_name":%q,"session_id":%q%s}`, event, session, fields)
}

func (w *writer) hookEvent(event, session, fields string) {
	w.t.Helper()
	if code, out := w.run(hookJSON(event, session, fields), "hook"); code != 0 || out != "" {
		w.t.Fatalf("%s = %d, %q", event, code, out)
	}
}

func (w *writer) hookStatus(name, mode, text string) {
	w.t.Helper()
	if got, want := w.value("work", name), (state.Status{State: mode, Text: text}); got != want {
		w.t.Errorf("%s status = %+v, want %+v", name, got, want)
	}
}

func TestHookSessionLifecycle(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	if code, _ := w.run("", "use", "work", "--strict"); code != 0 {
		t.Fatal("could not write .stiggle")
	}
	w.hookEvent("UserPromptSubmit", hookParent, "")
	w.env["STIGGLE_SOURCE"] = parentName // A nested Claude Code inherits this.
	w.hookEvent("UserPromptSubmit", hookChild, "")
	w.hookStatus(parentName, "running", "")
	w.hookStatus(childName, "running", "")

	w.hookEvent("Stop", hookChild, `,"background_tasks":[]`)
	w.hookStatus(childName, "idle", "")
	for _, source := range w.tab("work").Sources {
		if source.Ended != (source.Name == childName) {
			t.Errorf("after Stop: %+v", source)
		}
	}
	w.hookEvent("PostToolBatch", hookChild, "")
	w.hookEvent("Stop", hookChild, `,"background_tasks":[{"description":"local task detail"}]`)
	w.hookStatus(childName, "running", "Background work")
	for _, source := range w.tab("work").Sources {
		if source.Ended {
			t.Errorf("after background Stop: %+v", source)
		}
	}

	w.hookEvent("StopFailure", hookChild, `,"error_details":"local error detail"`)
	w.hookStatus(childName, "error", "The turn failed")
	w.hookEvent("SessionEnd", hookChild, "")
	tab := w.tab("work")
	if len(tab.Registers) != 1 || tab.Registers[0].Name != parentName {
		t.Errorf("registers after SessionEnd: %+v", tab.Registers)
	}
	for _, source := range tab.Sources {
		if source.Ended != (source.Name == childName) {
			t.Errorf("after SessionEnd: %+v", source)
		}
	}
}

func TestHookWaitsForEachAgent(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	const sub = `,"agent_id":"../subagent","tool_name":"Bash"`
	w.hookEvent("PermissionRequest", hookParent, sub)
	w.hookStatus(parentName, "blocked", "Permission: Bash")
	// Notification must not hide the name of the tool or make a main marker.
	w.hookEvent("Notification", hookParent, `,"notification_type":"permission_prompt"`)
	w.hookStatus(parentName, "blocked", "Permission: Bash")
	for _, event := range []string{"PostToolBatch", "UserPromptSubmit", "Stop", "StopFailure"} {
		w.hookEvent(event, hookParent, "")
		w.hookStatus(parentName, "blocked", "Permission: Bash")
	}
	w.hookEvent("SubagentStop", hookParent, sub)
	w.hookStatus(parentName, "running", "")

	w.hookEvent("PreToolUse", hookParent, `,"tool_name":"AskUserQuestion"`)
	w.hookStatus(parentName, "blocked", "Question")
	w.hookEvent("ElicitationResult", hookParent, sub)
	w.hookStatus(parentName, "blocked", "Question")
	// UserPromptSubmit only clears the main marker, even with an agent ID.
	w.hookEvent("UserPromptSubmit", hookParent, sub)
	w.hookStatus(parentName, "running", "")

	w.hookEvent("Elicitation", hookParent, sub)
	w.hookEvent("Notification", hookParent, `,"notification_type":"idle_prompt"`)
	w.hookStatus(parentName, "blocked", "Question")
	w.hookEvent("ElicitationResult", hookParent, sub)
	w.hookStatus(parentName, "running", "")

	w.hookEvent("Notification", hookParent, `,"notification_type":"permission_prompt"`)
	w.hookStatus(parentName, "blocked", "Permission")
	w.hookEvent("PostToolBatch", hookParent, sub)
	w.hookStatus(parentName, "blocked", "Permission")
	w.hookEvent("PermissionRequest", hookParent, sub)
	w.hookEvent("Interrupt", hookParent, "")
	w.hookStatus(parentName, "idle", "")
	if !w.tab("work").Sources[0].Ended {
		t.Error("Interrupt did not end the source")
	}
	w.hookEvent("UserPromptSubmit", hookParent, "")
	w.hookStatus(parentName, "running", "")
}

func (w *writer) hookStart(session, start string) {
	w.t.Helper()
	if code, _ := w.run(hookJSON("SessionStart", session, fmt.Sprintf(`,"source":%q`, start)), "hook"); code != 0 {
		w.t.Fatalf("SessionStart = %d", code)
	}
}

func TestHookInternalAgentKeepsAnIdleSessionIdle(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	w.hookEvent("UserPromptSubmit", hookParent, "")
	w.hookEvent("Stop", hookParent, `,"background_tasks":[]`)
	w.hookEvent("SubagentStop", hookParent, `,"agent_id":"internal","agent_type":""`)
	w.hookStatus(parentName, "idle", "")
	if !w.tab("work").Sources[0].Ended {
		t.Error("an internal agent removed the end condition")
	}
}

func TestHookForgetsTheWaitOfADeadAgent(t *testing.T) {
	t.Parallel()
	const waits = `,"agent_id":"dead","tool_name":"Bash"`
	for _, start := range []string{"resume", "compact"} {
		w := newWriter(t)
		w.env["STIGGLE_TAB"] = "work"
		w.hookEvent("PermissionRequest", hookParent, waits)
		w.hookStart(hookParent, start)
		w.hookEvent("UserPromptSubmit", hookParent, "")
		if start == "compact" { // The agent continues, and still waits.
			w.hookStatus(parentName, "blocked", "Permission: Bash")
			w.hookEvent("Stop", hookParent, `,"background_tasks":[{}]`)
			w.hookStatus(parentName, "blocked", "Permission: Bash")
			w.hookEvent("Stop", hookParent, `,"background_tasks":[]`)
			w.hookStatus(parentName, "idle", "")
			w.hookEvent("UserPromptSubmit", hookParent, "")
		}
		w.hookStatus(parentName, "running", "")
	}
}

func TestHookAfterTheEndOfTheSession(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	w.hookEvent("UserPromptSubmit", hookParent, "")
	w.hookEvent("SessionEnd", hookParent, "")
	w.hookEvent("Stop", hookParent, "")
	w.hookEvent("PostToolBatch", hookParent, "")
	if tab := w.tab("work"); len(tab.Registers) != 0 || !tab.Sources[0].Ended {
		t.Errorf("a late hook brought the session back: %+v", tab)
	}
	w.hookStart(hookParent, "resume")
	w.hookEvent("UserPromptSubmit", hookParent, "")
	w.hookStatus(parentName, "running", "")
}

// The first hook is slow. The second one starts later and must win.
func TestHooksReportInSequence(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	endpoint := api.New(w.hub)
	arrived := make(chan struct{})
	var requests atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		if requests.Add(1) == 1 {
			close(arrived)
			time.Sleep(100 * time.Millisecond) // The delay of a network, which is what this tests.
		}
		endpoint.ServeHTTP(out, req)
	}))
	t.Cleanup(slow.Close)
	w.env["STIGGLE_URL"] = slow.URL
	first := make(chan struct{})
	stop := w.process(hookJSON("Stop", hookParent, `,"background_tasks":[]`), io.Discard, io.Discard)
	go func() {
		defer close(first)
		runClient([]string{"hook"}, 0, stop)
	}()
	<-arrived
	w.hookEvent("UserPromptSubmit", hookParent, "")
	<-first
	w.hookStatus(parentName, "running", "")
	if w.tab("work").Sources[0].Ended {
		t.Error("the older end message arrived after the prompt")
	}
}

func TestHookReportsAWaitThatDidNotArrive(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	server := w.env["STIGGLE_URL"]
	w.env["STIGGLE_URL"] = "http://127.0.0.1:1"
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Bash"`)
	w.env["STIGGLE_URL"] = server
	w.hookEvent("Notification", hookParent, `,"notification_type":"permission_prompt"`)
	w.hookStatus(parentName, "blocked", "Permission: Bash")
}

func TestHookKeepsAWaitWhenAReportFails(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	server := w.env["STIGGLE_URL"]
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Bash"`)
	w.env["STIGGLE_URL"] = "http://127.0.0.1:1"
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Edit"`)
	w.env["STIGGLE_URL"] = server
	w.hookEvent("PostToolBatch", hookParent, `,"agent_id":"other"`)
	w.hookStatus(parentName, "blocked", "Permission: Bash")
	w.hookEvent("PostToolBatch", hookParent, "")
	w.hookStatus(parentName, "running", "")

	w.env["STIGGLE_URL"] = "http://127.0.0.1:1"
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Edit"`)
	w.env["STIGGLE_URL"] = server
	w.hookEvent("Notification", hookParent, `,"notification_type":"permission_prompt"`)
	w.hookStatus(parentName, "blocked", "Permission: Edit")
}

func TestHookNotificationSendsTheNewestWait(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	const notification = `,"notification_type":"permission_prompt"`
	server := w.env["STIGGLE_URL"]
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Bash"`)
	w.env["STIGGLE_URL"] = "http://127.0.0.1:1"
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Edit"`)
	w.env["STIGGLE_URL"] = server
	w.hookStatus(parentName, "blocked", "Permission: Bash")
	w.hookEvent("Notification", hookParent, notification)
	w.hookStatus(parentName, "blocked", "Permission: Edit")

	// Each agent is the newest in turn, so the sequence of the names does not decide.
	w.hookEvent("PermissionRequest", hookParent, `,"agent_id":"a","tool_name":"Read"`)
	w.hookEvent("PermissionRequest", hookParent, `,"agent_id":"b","tool_name":"Write"`)
	dir := w.process("", io.Discard, io.Discard).hookSession(hookParent)
	texts := map[string]string{"": "Permission: Edit", "a": "Permission: Read", "b": "Permission: Write"}
	at := w.now
	for agent, text := range texts {
		at = at.Add(time.Minute)
		for other := range texts {
			when := at.Add(-time.Second)
			if other == agent {
				when = at
			}
			if err := os.Chtimes(filepath.Join(dir, waitName(other)), when, when); err != nil {
				t.Fatal(err)
			}
		}
		w.hookEvent("Notification", hookParent, notification)
		w.hookStatus(parentName, "blocked", text)
	}

	// A hook that was killed can leave empty files.
	for agent := range texts {
		if err := os.Truncate(filepath.Join(dir, waitName(agent)), 0); err != nil {
			t.Fatal(err)
		}
	}
	w.hookEvent("Notification", hookParent, notification)
	w.hookStatus(parentName, "blocked", "Permission")
}

func TestHookWhenADifferentHookKeepsTheLock(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	w.hookEvent("PermissionRequest", hookParent, `,"tool_name":"Bash"`)
	dir := w.process("", io.Discard, io.Discard).hookSession(hookParent)
	unlock, ok := tempstate.Lock(t.Context(), filepath.Join(dir, hookLock))
	if !ok {
		t.Fatal("the hook kept its lock")
	}
	defer unlock()

	start := time.Now()
	w.hookStart(hookParent, "resume")
	if elapsed := time.Since(start); elapsed < startPatience || elapsed > lockPatience {
		t.Errorf("SessionStart took %v, want a short wait for the lock", elapsed)
	}
	// On a computer that stops for a moment, a hook gives up at its limit. The
	// next one must then report, also without the lock.
	want := state.Status{State: "running"}
	for range 3 {
		w.hookEvent("UserPromptSubmit", hookParent, "")
		if w.value("work", parentName) == want {
			return
		}
	}
	w.hookStatus(parentName, "running", "")
}

func TestHookSendsTheEndFirst(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	paths := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		paths <- req.Method + " " + req.URL.Path
		_, _ = io.WriteString(out, `{"ok":true,"warnings":[]}`)
	}))
	t.Cleanup(receiver.Close)
	w.env["STIGGLE_URL"] = receiver.URL
	w.hookEvent("SessionEnd", hookParent, "")
	if first, second := <-paths, <-paths; first != "POST /api/tabs/work/end" || !strings.HasPrefix(second, "DELETE ") {
		t.Errorf("requests = %q, %q, want the end message first", first, second)
	}
}

func TestHookWithNoChosenTab(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	if code, out := w.run(hookJSON("SessionStart", hookParent, ""), "hook"); code != 0 ||
		!strings.Contains(out, "No Stiggle tab is chosen") || !strings.Contains(out, "ask the user one time") {
		t.Errorf("SessionStart = %d, %q", code, out)
	}
	for _, event := range []string{"UserPromptSubmit", "PermissionRequest", "Stop", "Interrupt", "SessionEnd"} {
		w.hookEvent(event, hookParent, "")
	}
	if tabs := w.hub.Snapshot().Tabs; len(tabs) != 0 {
		t.Fatalf("created a tab with no choice: %+v", tabs)
	}
	w.env["STIGGLE_SOURCE"] = parentName
	w.ok("timer", "elapsed", "start")
	w.ok("text", parentName, "keep")
	w.hookEvent("SessionEnd", hookParent, "")
	tab := w.tab("my-project")
	if !tab.Sources[0].Ended || tab.Registers[0].Value.(state.Timer).Running {
		t.Errorf("SessionEnd did not end the source on its default tab: %+v", tab)
	}
	if len(tab.Registers) != 2 || tab.Registers[1].Value != (state.Text{Value: "keep"}) {
		t.Errorf("SessionEnd removed a register on an unchosen tab: %+v", tab.Registers)
	}
}

func TestHookSessionStartUsesProjectDirectory(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".stiggle"), []byte("team.Work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, []byte("export EXISTING=yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.env["CLAUDE_PROJECT_DIR"] = project
	w.env["CLAUDE_ENV_FILE"] = envFile
	w.env["STIGGLE_SOURCE"] = parentName
	var requests atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	t.Cleanup(receiver.Close)
	w.env["STIGGLE_URL"] = receiver.URL
	input := hookJSON("SessionStart", hookChild, fmt.Sprintf(`,"cwd":%q,"tool_input":{"secret":"local secret"}`, w.dir))
	code, out := w.run(input, "hook")
	if want := "Stiggle shows this session on tab team.work.\nUse the stiggle skill to report work with several steps.\n"; code != 0 || out != want {
		t.Errorf("SessionStart = %d, %q", code, out)
	}
	if data, err := os.ReadFile(envFile); err != nil || string(data) != "export EXISTING=yes\nexport STIGGLE_SOURCE="+childName+"\n" {
		t.Errorf("environment file = %q, %v", data, err)
	}
	if requests.Load() != 0 {
		t.Error("SessionStart used the network")
	}
}

func TestHookSendsOnlyAllowedFields(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	endpoint := api.New(w.hub)
	requests := make(chan string, 16)
	receiver := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		requests <- req.Method + " " + req.URL.RequestURI() + " " + string(body)
		req.Body = io.NopCloser(strings.NewReader(string(body)))
		endpoint.ServeHTTP(out, req)
	}))
	t.Cleanup(receiver.Close)
	w.env["STIGGLE_URL"] = receiver.URL

	const details = `,"tool_name":"Bash","tool_input":{"command":"secret-token-here"},"prompt":"private prompt","message":"private message"`
	w.hookEvent("PermissionRequest", hookParent, details)
	// A real batch can contain megabytes of tool input and results. More than
	// this is too slow for the hook with the race detector on a busy computer.
	batch := `,"tool_calls":[{"tool_response":"` + strings.Repeat("private response ", 60000) + `"}]`
	w.hookEvent("PostToolBatch", hookParent, batch)
	for _, input := range []string{
		"", "null", "{", `{"hook_event_name":"Stop"}`,
		hookJSON("Stop", hookParent, `,"background_tasks":13`),
		hookJSON("Stop", hookParent, "") + "{}",
		hookJSON("OtherEvent", hookParent, details),
		hookJSON("PreToolUse", hookParent, details),
	} {
		if code, out := w.run(input, "hook"); code != 0 || out != "" {
			t.Errorf("invalid or ignored event = %d, %q", code, out)
		}
	}
	if len(requests) != 2 {
		t.Fatalf("received %d requests, want 2", len(requests))
	}
	for _, want := range []string{
		`PUT /api/tabs/work/reg/claude-aaaaaaaa {"source":"claude-aaaaaaaa","state":"blocked","text":"Permission: Bash","type":"status"}`,
		`PUT /api/tabs/work/reg/claude-aaaaaaaa {"source":"claude-aaaaaaaa","state":"running","type":"status"}`,
	} {
		if got := <-requests; got != want {
			t.Errorf("request = %q, want %q", got, want)
		}
	}
	w.hookStatus(parentName, "running", "")
}

func TestHookRejectsOversizeInput(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	input := hookJSON("UserPromptSubmit", hookParent, "") + strings.Repeat(" ", maxHookInput)
	if code, out := w.run(input, "hook"); code != 0 || out != "" {
		t.Errorf("oversize input = %d, %q", code, out)
	}
	if len(w.hub.Snapshot().Tabs) != 0 {
		t.Error("oversize input changed the server")
	}
}

func TestHookWithoutServer(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	w.env["STIGGLE_TAB"] = "work"
	w.env["STIGGLE_URL"] = "http://" + address
	start := time.Now()
	w.hookEvent("SessionEnd", hookParent, "")
	// Windows tries a refused connection again until the limit of the request.
	if elapsed := time.Since(start); elapsed > patience {
		t.Errorf("hook took %v with the server down", elapsed)
	}
}

func TestHookRequestBudget(t *testing.T) {
	t.Parallel()
	for _, firstReplies := range []bool{false, true} {
		t.Run(fmt.Sprintf("first-replies-%t", firstReplies), func(t *testing.T) {
			t.Parallel()
			w := newWriter(t)
			w.env["STIGGLE_TAB"] = "work"
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
				_, _ = io.Copy(io.Discard, req.Body)
				if requests.Add(1) == 1 && firstReplies {
					// Leave part of the hook's budget for the second request.
					timer := time.NewTimer(650 * time.Millisecond)
					defer timer.Stop()
					select {
					case <-req.Context().Done():
						return
					case <-timer.C:
					}
					_, _ = io.WriteString(out, `{"ok":true,"warnings":[]}`)
					return
				}
				<-req.Context().Done()
			}))
			t.Cleanup(server.Close)
			w.env["STIGGLE_URL"] = server.URL
			start := time.Now()
			w.hookEvent("SessionEnd", hookParent, "")
			if elapsed := time.Since(start); elapsed < client.Limit-50*time.Millisecond || elapsed > client.Limit+350*time.Millisecond {
				t.Errorf("hook took %v, want one shared %v budget", elapsed, client.Limit)
			}
			want := int32(1)
			if firstReplies {
				want = 2
			}
			if got := requests.Load(); got != want {
				t.Errorf("sent %d requests, want %d", got, want)
			}
		})
	}
}

func TestHookPatienceIncludesInput(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	input, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	defer func() { _ = input.Close() }()
	p := w.process("", io.Discard, io.Discard)
	p.stdin = input
	start := time.Now()
	if code := runClient([]string{"hook"}, 0, p); code != 0 {
		t.Errorf("hook returned %d with no input", code)
	}
	if elapsed := time.Since(start); elapsed > patience+350*time.Millisecond {
		t.Errorf("hook waited %v for input", elapsed)
	}
}

func TestHookWaitFiles(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	p := w.process("", io.Discard, io.Discard)
	const oldID = "../../old-session"
	w.hookEvent("Elicitation", oldID, `,"agent_id":"../old-agent"`)
	oldDir := filepath.Join(p.hookDir, hookSessionPrefix+tempstate.Key(oldID))
	marker := filepath.Join(oldDir, hookAgentPrefix+tempstate.Key("../old-agent"))
	if info, err := os.Stat(marker); err != nil || info.Size() != int64(len("Question")) {
		t.Fatalf("expected a hashed marker with the text, got %v, %v", info, err)
	}
	old := w.now.Add(-hookMaxAge - time.Hour)
	if err := os.Chtimes(oldDir, old, old); err != nil {
		t.Fatal(err)
	}
	w.hookEvent("Elicitation", hookParent, "")
	w.hookEvent("SessionEnd", hookParent, "")
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Errorf("old marker directory was not cleaned: %v", err)
	}
	current := p.hookSession(hookParent)
	if files, err := os.ReadDir(current); err != nil || len(files) != 2 || files[0].Name() != hookEnded || files[1].Name() != hookLock {
		t.Errorf("files after SessionEnd = %v, %v, want the end and the lock", files, err)
	}

	// The wait directory is unusable. The status still goes to the server.
	if err := os.RemoveAll(p.hookDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.hookDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.hookEvent("Elicitation", hookParent, "")
	w.hookStatus(parentName, "blocked", "Question")
	w.hookEvent("ElicitationResult", hookParent, "")
	w.hookStatus(parentName, "running", "")
	w.hookEvent("Stop", hookParent, "")
	w.hookEvent("SubagentStop", hookParent, `,"agent_id":"internal"`)
	w.hookStatus(parentName, "idle", "")
}

func TestHookIsNotAPipeCommand(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	w.env["STIGGLE_TAB"] = "work"
	if code, out := w.run("hook\n", "pipe", "--strict"); code != 1 || !strings.Contains(out, "unknown command") {
		t.Errorf("pipe hook = %d, %q", code, out)
	}
	if code, out := w.run("", "-h"); code != 0 || !strings.Contains(out, "stiggle hook") {
		t.Errorf("usage does not show hook: %d, %q", code, out)
	}
}

func TestHookDoesNotSendAfterCancellation(t *testing.T) {
	t.Parallel()
	w := newWriter(t)
	p := w.process("", io.Discard, io.Discard)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.sendHook(ctx, "work", parentName, true, hookReport{state: "idle", end: true})
	if len(w.hub.Snapshot().Tabs) != 0 {
		t.Error("canceled hook sent an update")
	}
}
