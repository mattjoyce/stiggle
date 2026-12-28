package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/stiggle/internal/api"
	"github.com/mattjoyce/stiggle/internal/hub"
	"github.com/mattjoyce/stiggle/internal/state"
)

const itemPath = "/api/tabs/example/reg/item"

type response struct {
	OK       bool     `json:"ok"`
	Warnings []string `json:"warnings"`
	Error    string   `json:"error"`
	Example  string   `json:"example"`
}

type fixture struct {
	hub    *hub.Hub
	server *httptest.Server
	client *http.Client
}

func startAPI(t *testing.T) fixture {
	t.Helper()
	h := hub.New(10 * time.Minute)
	t.Cleanup(h.Close)
	server := httptest.NewServer(api.New(h))
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return fixture{h, server, client}
}

func (f fixture) send(t *testing.T, method, path, body string, wantStatus int) (response, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(method, f.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != wantStatus || res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%s %s returned %d (%s): %s", method, path, res.StatusCode, res.Header.Get("Content-Type"), raw)
	}
	var reply response
	if err := json.Unmarshal(raw, &reply); err != nil {
		t.Fatal(err)
	}
	if wantStatus == http.StatusOK {
		if !reply.OK || reply.Warnings == nil || reply.Error != "" || reply.Example != "" {
			t.Fatalf("invalid success reply: %s", raw)
		}
	} else if reply.OK || reply.Error == "" || reply.Example == "" || reply.Warnings != nil {
		t.Fatalf("invalid error reply: %s", raw)
	}
	return reply, res.Header, string(raw)
}

func (f fixture) accepted(t *testing.T, method, path, body string) []string {
	t.Helper()
	reply, _, _ := f.send(t, method, path, body, http.StatusOK)
	return reply.Warnings
}

func (f fixture) register(t *testing.T, tabName, regName string) state.Register {
	t.Helper()
	for _, tab := range f.hub.Snapshot().Tabs {
		if tab.Name != tabName {
			continue
		}
		for _, reg := range tab.Registers {
			if reg.Name == regName {
				return reg
			}
		}
	}
	t.Fatalf("no register %q in tab %q", regName, tabName)
	return state.Register{}
}

func wantWarning(t *testing.T, warnings []string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(strings.Join(warnings, "\n"), fragment) {
			t.Errorf("wanted warning containing %q, got %q", fragment, warnings)
		}
	}
}

func TestSpecWriteExamplesAndDelete(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	const tab = "/api/tabs/anam.ingest"
	examples := []struct{ method, suffix, body string }{
		{http.MethodPut, "/reg/files", `{"type": "progress", "value": 40, "total": 200, "source": "ingest-agent"}`},
		{http.MethodPut, "/reg/state", `{"type": "status", "state": "blocked", "text": "Schema decision necessary", "source": "ingest-agent"}`},
		{http.MethodPost, "/log", `{"text": "Parsed batch 4", "source": "ingest-agent"}`},
		{http.MethodPost, "/end", `{"source": "ingest-agent"}`},
	}
	for _, example := range examples {
		if warnings := f.accepted(t, example.method, tab+example.suffix, example.body); len(warnings) != 0 {
			t.Errorf("unexpected warnings %q", warnings)
		}
	}
	snapshot := f.hub.Snapshot()
	got := snapshot.Tabs[0]
	if got.Name != "anam.ingest" || !got.Sources[0].Ended || got.Log[0].Text != "Parsed batch 4" {
		t.Fatalf("unexpected tab: %+v", got)
	}
	if got.Registers[0].Value != (state.Progress{Value: 40, Total: 200}) ||
		got.Registers[1].Value != (state.Status{State: "blocked", Text: "Schema decision necessary"}) {
		t.Fatalf("unexpected register values: %+v", got.Registers)
	}
	f.accepted(t, http.MethodDelete, tab+"/reg/files", "")
	if tabs := f.hub.Snapshot().Tabs; len(tabs[0].Registers) != 1 || tabs[0].Registers[0].Name != "state" {
		t.Fatalf("unexpected registers after DELETE: %+v", tabs)
	}
	wantWarning(t, f.accepted(t, http.MethodDelete, tab+"/reg/files", ""), "no register")
	f.accepted(t, http.MethodDelete, tab+"/log", "{}")
	if logs := f.hub.Snapshot().Tabs[0].Log; len(logs) != 0 {
		t.Fatalf("unexpected remaining log lines: %+v", logs)
	}
	f.accepted(t, http.MethodDelete, tab, "")
	if tabs := f.hub.TabNames(); len(tabs) != 0 {
		t.Fatalf("unexpected remaining tabs: %v", tabs)
	}
	wantWarning(t, f.accepted(t, http.MethodDelete, tab, ""), "no tab")
}

func TestT3UnknownTypeAndT4TypeChange(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	body := " \n" + `{"type":"Progress Bar","source":"worker"}` + "\n"
	wantWarning(t, f.accepted(t, http.MethodPut, itemPath, body), "Progress Bar", "progress, counter, status, timer, countdown or text")
	got := f.register(t, "example", "item")
	if got.Type != "text" || got.Value != (state.Text{Value: body}) {
		t.Errorf("unexpected fallback: %+v", got)
	}
	warnings := f.accepted(t, http.MethodPut, itemPath, `{"type":"Progress","value":"40","total":"200","source":"worker","state":"ok","extra":1}`)
	wantWarning(t, warnings, "lowercase", "from \"text\" to \"progress\"", "\"value\"",
		"\"total\"", "\"state\" was ignored", "\"extra\" was ignored")
	if got := f.register(t, "example", "item").Value; got != (state.Progress{Value: 40, Total: 200}) {
		t.Errorf("unexpected corrected progress: %+v", got)
	}
}

func TestClockUpdates(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	wantWarning(t, f.accepted(t, http.MethodPut, itemPath, `{"type":"Timer","action":"START","source":"one","size":"WIDE","extra":0}`),
		"lowercase", "changed to \"start\"", "changed to \"wide\"", "\"extra\" was ignored")
	before := f.register(t, "example", "item")
	f.accepted(t, http.MethodPut, itemPath, `{"type":"timer","action":"start","source":"two"}`)
	after := f.register(t, "example", "item")
	if timer, ok := after.Value.(state.Timer); !ok || !timer.Running ||
		!timer.Started.Equal(before.Updated) || before.Value != after.Value ||
		after.Source != "two" || after.Size != "" || len(after.Samples) != 0 {
		t.Errorf("second start: before %+v, after %+v", before, after)
	}
	wantWarning(t, f.accepted(t, http.MethodPut, itemPath, `{"type":"countdown","seconds":"90.125","source":"two"}`),
		"\"seconds\" field was converted", "from \"timer\" to \"countdown\"")
	reg := f.register(t, "example", "item")
	if got := reg.Value.(state.Countdown).Deadline.Truncate(time.Millisecond); !got.Equal(reg.Updated.Add(90125 * time.Millisecond)) {
		t.Errorf("deadline %v for receipt at %v", got, reg.Updated)
	}
	wantWarning(t, f.accepted(t, http.MethodPut, itemPath,
		`{"type":"countdown","deadline":"2020-01-01T14:30:00+02:00","seconds":null,"source":"two"}`), "ignored \"seconds\"")
	reg = f.register(t, "example", "item")
	if want := (state.Countdown{Deadline: time.Date(2020, 1, 1, 12, 30, 0, 0, time.UTC)}); reg.Value != want || len(reg.Samples) != 0 {
		t.Errorf("past deadline = %+v, want %+v", reg, want)
	}
}

func TestUnreadableClockUpdates(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	for _, tc := range []struct{ kind, field, advice string }{
		{"timer", "", "action"},
		{"timer", `,"action":3`, "JSON string"},
		{"timer", `,"action":"go"`, "start, stop or reset"},
		{"countdown", "", "seconds"},
		{"countdown", `,"deadline":null,"seconds":90`, "RFC 3339"},
		{"countdown", `,"deadline":"14:30"`, "RFC 3339"},
		{"countdown", `,"deadline":"9999-12-31T23:59:59-01:00"`, "four-digit UTC year"},
		{"countdown", `,"seconds":false`, "finite JSON number"},
		{"countdown", `,"seconds":"NaN"`, "finite JSON number"},
		{"countdown", `,"seconds":1e999`, "finite JSON number"},
		{"countdown", `,"seconds":1e100`, "out of range"},
		{"countdown", `,"seconds":0`, "out of range"},
		{"countdown", `,"seconds":-1`, "out of range"},
	} {
		reply, _, _ := f.send(t, http.MethodPut, itemPath, `{"type":"`+tc.kind+`"`+tc.field+`}`, http.StatusBadRequest)
		if !strings.Contains(reply.Error, tc.advice) || !strings.Contains(reply.Example, `"type":"`+tc.kind+`"`) {
			t.Errorf("bad guidance for %s%s: %+v", tc.kind, tc.field, reply)
		}
	}
	if tabs := f.hub.TabNames(); len(tabs) != 0 {
		t.Errorf("rejected updates created %v", tabs)
	}
}

func TestCounterAndTextCoercions(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	warnings := f.accepted(t, http.MethodPut, itemPath, `{"type":"counter","source":null,"size":true}`)
	wantWarning(t, warnings, "\"source\" field was ignored", "\"size\" field was ignored", "unknown")
	if got := f.register(t, "example", "item").Value; got != (state.Counter{Value: 1}) {
		t.Errorf("unexpected default counter: %+v", got)
	}
	warnings = f.accepted(t, http.MethodPut, itemPath, `{"type":"counter","inc":"50","set":" 7 ","source":"worker"}`)
	wantWarning(t, warnings, "\"set\" field was converted", "ignored \"inc\"")
	if got := f.register(t, "example", "item").Value; got != (state.Counter{Value: 7}) {
		t.Errorf("unexpected counter after set: %+v", got)
	}
	for _, raw := range []string{`42`, `true`, `{"color":"blue"}`, `[1,false]`} {
		warnings = f.accepted(t, http.MethodPut, itemPath, `{"type":"status","state":"RUNNING","text":`+raw+`,"source":"worker"}`)
		wantWarning(t, warnings, "\"text\" field was stored as text", "running")
		if got := f.register(t, "example", "item").Value; got != (state.Status{State: "running", Text: raw}) {
			t.Errorf("unexpected status for %s: %+v", raw, got)
		}
	}
}

func TestRejectionsAndReplayExamples(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, path, body, hint, kind string
	}{
		{"T5 invalid JSON", "PUT", itemPath, "oops", "JSON object", ""},
		{"array", "PUT", itemPath, "[]", "JSON object", ""},
		{"null body", "PUT", itemPath, "null", "JSON object", ""},
		{"trailing", "PUT", itemPath, `{"type":"status","state":"ok"}{}`, "after the JSON object", "status"},
		{"type missing", "PUT", itemPath, "{}", "\"type\" field is missing", ""},
		{"type null", "PUT", itemPath, `{"type":null}`, "\"type\" field is missing", ""},
		{"type boolean", "PUT", itemPath, `{"type":true}`, "\"type\" field", ""},
		{"no value", "PUT", itemPath, `{"type":"progress"}`, "\"value\" field is missing", "progress"},
		{"null value", "PUT", itemPath, `{"type":"text","value":null}`, "\"value\" field is missing", "text"},
		{"boolean number", "PUT", itemPath, `{"type":"progress","value":true}`, "finite JSON number", "progress"},
		{"overflow", "PUT", itemPath, `{"type":"progress","value":1e999}`, "finite JSON number", "progress"},
		{"quoted overflow", "PUT", itemPath, `{"type":"progress","value":"1e999"}`, "finite JSON number", "progress"},
		{"NaN", "PUT", itemPath, `{"type":"counter","inc":"NaN"}`, "finite JSON number", "counter"},
		{"null set", "PUT", itemPath, `{"type":"counter","set":null}`, "\"set\" field", "counter"},
		{"boolean total", "PUT", itemPath, `{"type":"progress","value":150,"total":false}`, "\"total\" field", "progress"},
		{"null total", "PUT", itemPath, `{"type":"progress","value":150,"total":null}`, "omit the field", "progress"},
		{"null inc", "PUT", itemPath, `{"type":"counter","inc":null}`, "omit the field", "counter\",\"inc"},
		{"bad end source", "POST", "/api/tabs/example/end", `{"source":5}`, "JSON string", ""},
		{"boolean inc", "PUT", itemPath, `{"type":"counter","inc":true}`, "\"inc\" field", "counter"},
		{"infinity", "PUT", itemPath, `{"type":"counter","set":"Infinity"}`, "finite JSON number", "counter"},
		{"invalid state", "PUT", itemPath, `{"type":"status","state":"<bad>"}`, "idle, running, ok, warn, error, blocked", "status"},
		{"bad name", "PUT", "/api/tabs/%2E/reg/item", `{"type":"text","value":"hello"}`, "empty after correction", "text"},
		{"missing log text", "POST", "/api/tabs/example/log", "{}", "\"text\" field is missing", ""},
		{"trailing log data", "POST", "/api/tabs/example/log", `{"text":"hello"}1`, "after the JSON object", ""},
		{"bad register delete", "DELETE", "/api/tabs/example/reg/%2E%2E", "", "empty after correction", ""},
		{"bad log delete", "DELETE", "/api/tabs/%2E%2E/log", "", "empty after correction", ""},
		{"bad tab delete", "DELETE", "/api/tabs/%2E", "", "empty after correction", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := startAPI(t)
			reply, _, raw := f.send(t, tc.method, tc.path, tc.body, http.StatusBadRequest)
			if !strings.Contains(reply.Error, tc.hint) {
				t.Errorf("wanted error containing %q, got %q", tc.hint, reply.Error)
			}
			if tc.name == "invalid state" && !strings.Contains(raw, "<bad>") {
				t.Errorf("error HTML-escaped: %s", raw)
			}
			if tc.kind != "" && !strings.Contains(reply.Example, `"type":"`+tc.kind+`"`) {
				t.Errorf("wanted example for %s, got %q", tc.kind, reply.Example)
			}
			if tabs := f.hub.TabNames(); len(tabs) != 0 {
				t.Errorf("rejected request changed tabs: %v", tabs)
			}
			replayExample(t, f, reply.Example)
		})
	}
}

func replayExample(t *testing.T, f fixture, example string) {
	t.Helper()
	request, body, _ := strings.Cut(example, "\n")
	method, path, ok := strings.Cut(request, " ")
	if !ok {
		t.Fatalf("invalid example %q", example)
	}
	f.accepted(t, method, path, body)
}

func TestRoutesAndClosedHub(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	for _, path := range []string{"/unlisted", "/api//tabs/example/reg/item", "/api/tabs/../example/reg/item", itemPath + "/"} {
		reply, headers, _ := f.send(t, http.MethodPut, path, `{"type":"counter"}`, http.StatusNotFound)
		if headers.Get("Location") != "" {
			t.Errorf("unexpected redirect for %q", path)
		}
		replayExample(t, f, reply.Example)
	}
	for _, route := range []struct{ path, allow string }{
		{itemPath, "DELETE, PUT"},
		{"/api/tabs/example/log", "DELETE, POST"},
		{"/api/tabs/example/end", "POST"},
		{"/api/tabs/example", "DELETE"},
	} {
		reply, headers, _ := f.send(t, http.MethodPatch, route.path, "", http.StatusMethodNotAllowed)
		if got := headers.Get("Allow"); got != route.allow {
			t.Errorf("Allow for %q = %q, want %q", route.path, got, route.allow)
		}
		replayExample(t, f, reply.Example)
	}
	f.hub.Close()
	reply, _, _ := f.send(t, http.MethodPut, itemPath, `{"type":"counter","source":"worker"}`, http.StatusServiceUnavailable)
	if !strings.Contains(reply.Example, `"type":"counter"`) {
		t.Errorf("expected counter example, got %q", reply.Example)
	}
	replayExample(t, startAPI(t), reply.Example)
}

func TestEscapedNamesAndT15(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	const body = `{"type":"text","value":"hello","source":"worker"}`
	warnings := f.accepted(t, http.MethodPut, "/api/tabs/%2E%2EWork%2F%20TAB/reg/ITEM%2F%20NAME", body)
	wantWarning(t, warnings, "\"work-tab\"", "\"item-name\"")
	f.register(t, "work-tab", "item-name")

	long := strings.Repeat("a", 80)
	warnings = f.accepted(t, http.MethodPut, "/api/tabs/"+long+"/reg/item", body)
	wantWarning(t, warnings, "maximum of 64 characters")
	f.register(t, long[:64], "item")
}

func TestBodyAndWarningLimits(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	const limit = 64 << 10
	base := `{"type":"progress","value":1,"source":"worker"}`
	atLimit := base + strings.Repeat(" ", limit-len(base))
	f.accepted(t, http.MethodPut, itemPath, atLimit)
	reply, _, _ := f.send(t, http.MethodPut, itemPath, atLimit+" ", http.StatusBadRequest)
	if !strings.Contains(reply.Error, "64 KiB") {
		t.Errorf("unexpected body-limit error: %q", reply.Error)
	}
	replayExample(t, f, reply.Example)

	text := `{"type":"text","value":"`
	oversized := text + strings.Repeat("x", limit-len(text)-1) + `"}`
	reply, _, _ = f.send(t, http.MethodPut, itemPath, oversized, http.StatusBadRequest)
	if !strings.Contains(reply.Example, `"type":"text"`) {
		t.Errorf("expected text example for oversized update, got %q", reply.Example)
	}
	replayExample(t, f, reply.Example)

	body := `{"type":"counter","source":"worker","<` + strings.Repeat("🎈", 2000) + `":0` + strings.Repeat(`,"duplicate":1`, 5)
	for n := range 26 {
		body += `,"` + string(rune('a'+n)) + `":0`
	}
	body += "}"
	response, _, raw := f.send(t, http.MethodPut, itemPath, body, http.StatusOK)
	if len(response.Warnings) != 16 || len(raw) > 2048 || !strings.Contains(raw, "<") {
		t.Fatalf("unbounded or HTML-escaped warnings: %s", raw)
	}
	wantWarning(t, response.Warnings, "More warnings were omitted")
}

// SPEC.md section 6 rule 2 also applies to an end message.
func TestEndWithoutSource(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	f.accepted(t, http.MethodPost, "/api/tabs/example/log", `{"text":"hello"}`)
	f.send(t, http.MethodPost, "/api/tabs/example/end", `{"source":null}`, http.StatusBadRequest)
	if f.hub.Snapshot().Tabs[0].Sources[0].Ended {
		t.Error("a source that is not text ended the work of a writer")
	}
	for _, body := range []string{"", "{}"} {
		wantWarning(t, f.accepted(t, http.MethodPost, "/api/tabs/example/end", body), `"unknown"`)
	}
	if sources := f.hub.Snapshot().Tabs[0].Sources; len(sources) != 1 || !sources[0].Ended {
		t.Errorf("sources = %+v, want one that ended", sources)
	}
}

// The text of an unknown type contains all fields, so none of them is ignored.
func TestUnknownTypeIgnoresNoField(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	warnings := f.accepted(t, http.MethodPut, itemPath, `{"type":"Progress Bar","value":40,"source":"worker"}`)
	if len(warnings) != 1 {
		t.Errorf("warnings = %q, want only the one about the type", warnings)
	}
}

// An agent can copy the example of an error, so it must not remove data.
func TestWrongMethodExampleDoesNotRemove(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	for _, tc := range [][3]string{
		{"POST", itemPath, "PUT " + itemPath},
		{"GET", itemPath, "PUT " + itemPath},
		{"PUT", "/api/tabs/example/log", "POST /api/tabs/example/log"},
		{"DELETE", "/api/tabs/example/end", "POST /api/tabs/example/end"},
		{"PUT", "/api/tabs/example", "PUT " + itemPath},
		{"POST", "/api/state", "GET /api/state"},
	} {
		reply, headers, _ := f.send(t, tc[0], tc[1], "{}", http.StatusMethodNotAllowed)
		if !strings.HasPrefix(reply.Example, tc[2]) || !strings.Contains(reply.Error, headers.Get("Allow")) {
			t.Errorf("%s %s: error %q, example %q, want the methods and %q", tc[0], tc[1], reply.Error, reply.Example, tc[2])
		}
	}
}

func TestIgnoredFieldNamesThePermittedFields(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	wantWarning(t, f.accepted(t, http.MethodPut, itemPath, `{"type":"counter","value":42,"source":"worker"}`), `"value"`, "set, inc")
	wantWarning(t, f.accepted(t, http.MethodPost, "/api/tabs/example/log", `{"text":"x","Source":"w"}`), `"Source"`, "text, level, source")
}

// A question on a page can be old: a writer removed the tab and made it again.
func TestDeleteOfATabThatWasNotSeen(t *testing.T) {
	t.Parallel()
	f := startAPI(t)
	const tab = "/api/tabs/t"
	fill := func() state.Seen {
		f.accepted(t, http.MethodPut, tab+"/reg/r", `{"type": "counter", "set": 1, "source": "s"}`)
		f.accepted(t, http.MethodPost, tab+"/log", `{"text": "x", "source": "s"}`)
		now := f.hub.Snapshot()
		return state.Seen{Run: now.Run, Seq: now.Seq}
	}
	address := func(path string, seen state.Seen) string {
		return fmt.Sprintf("%s?run=%s&seq=%d", path, seen.Run, seen.Seq)
	}
	seen := fill()
	f.accepted(t, http.MethodDelete, tab, "")
	now := fill()
	for _, path := range []string{tab + "/reg/r", tab + "/log", tab} {
		for _, old := range []state.Seen{seen, {Run: "earlier", Seq: now.Seq}} {
			got, _, _ := f.send(t, http.MethodDelete, address(path, old), "", http.StatusConflict)
			if !strings.Contains(got.Error, "not the one that you saw") {
				t.Errorf("%s: error %q", path, got.Error)
			}
		}
		for _, query := range []string{"?run=a&seq=x", "?seq=1", "?run=a", "?run=&seq=1", "?seq=", "?run=%GG&seq=%GG", "?run=%GG"} {
			f.send(t, http.MethodDelete, path+query, "", http.StatusBadRequest)
		}
	}
	if got := f.hub.Snapshot(); len(got.Tabs[0].Registers) != 1 || len(got.Tabs[0].Log) != 1 {
		t.Fatalf("a refused removal changed something: %+v", got)
	}
	for _, path := range []string{tab + "/reg/r", tab + "/log", tab} {
		if warnings := f.accepted(t, http.MethodDelete, address(path, now), ""); len(warnings) != 0 {
			t.Errorf("%s: warnings %q", path, warnings)
		}
	}
}
