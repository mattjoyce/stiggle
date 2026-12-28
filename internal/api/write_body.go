package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattjoyce/stiggle/internal/state"
)

const (
	maxWriteBody = 64 << 10
	maxWarnings  = 16 // Includes the notice that further warnings were omitted.
)

type writeBody struct {
	raw      []byte
	fields   map[string]json.RawMessage
	known    string // The fields that this request uses, for warnings.
	warnings []string
	omitted  bool
}

func readWriteBody(w http.ResponseWriter, r *http.Request) (writeBody, error) {
	body := writeBody{warnings: []string{}}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWriteBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			body.raw = raw
			return body, errors.New("the request body is too large. Send at most 64 KiB")
		}
		return body, errors.New("the request body could not be read. Send the complete request again")
	}

	body.raw = raw
	data := bytes.Trim(raw, " \t\r\n")
	if len(data) == 0 && (r.Method == http.MethodDelete || r.Pattern == "POST "+endPath) {
		return body, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if len(data) == 0 || data[0] != '{' || decoder.Decode(&body.fields) != nil {
		// Unmarshal can leave partial fields on failure. They are unusable.
		body.fields = nil
		return body, errors.New("the request body must be a JSON object. Send an object as in the example")
	}
	if decoder.InputOffset() != int64(len(data)) {
		return body, errors.New("there is data after the JSON object. Send only one object")
	}
	return body, nil
}

func (b *writeBody) registerExample() string {
	kind, _ := jsonString(b.fields["type"])
	if b.fields == nil {
		kind = registerKindHint(b.raw)
	}
	switch strings.ToLower(kind) {
	case "counter":
		if b.fields["set"] != nil {
			return registerExample + `{"type":"counter","set":1,"source":"worker"}`
		}
		return registerExample + `{"type":"counter","inc":1,"source":"worker"}`
	case "status":
		return registerExample + `{"type":"status","state":"running","source":"worker"}`
	case "timer":
		return registerExample + `{"type":"timer","action":"start","source":"worker"}`
	case "countdown":
		if b.fields["deadline"] != nil {
			return registerExample + `{"type":"countdown","deadline":"2027-01-01T14:30:00Z","source":"worker"}`
		}
		return registerExample + `{"type":"countdown","seconds":90,"source":"worker"}`
	case "text":
		return registerExample + `{"type":"text","value":"Working","source":"worker"}`
	default:
		return writeExamples["PUT "+registerPath]
	}
}

// registerKindHint uses complete fields in an otherwise unreadable body
// only to choose an example. It never supplies input to the hub.
func registerKindHint(raw []byte) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return ""
	}
	var kind string
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			break
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			break
		}
		if key == "type" {
			kind, _ = jsonString(value)
		}
	}
	return kind
}

func (b *writeBody) register() (state.Update, error) {
	kind, err := b.requiredString("type")
	if err != nil {
		return state.Update{}, err
	}
	if kind == "" {
		return state.Update{}, missingField("type")
	}
	var input state.Input
	switch lower := strings.ToLower(kind); lower {
	case "progress", "counter", "status", "timer", "countdown", "text":
		if kind != lower {
			b.warn(fmt.Sprintf("The register type was changed to %q, so send that type in lowercase next time.", lower))
		}
		input, err = b.registerInput(lower)
	default:
		b.warn(fmt.Sprintf("The register type %s was stored as text, so send progress, counter, status, timer, countdown or text next time.", fieldQuote(kind)))
		input = state.SetText{Value: string(b.raw)}
		source, size := b.optionalString("source"), b.optionalString("size")
		b.fields = nil // The text contains all fields, so none is ignored.
		return state.Update{Source: source, Size: size, Input: input}, nil
	}
	return state.Update{Source: b.optionalString("source"), Size: b.optionalString("size"), Input: input}, err
}

func (b *writeBody) registerInput(kind string) (state.Input, error) {
	switch kind {
	case "progress":
		b.known = "type, value, total, source, size"
		value, err := b.number("value")
		if err != nil {
			return nil, err
		}
		total, err := b.optionalNumber("total")
		return state.SetProgress{Value: value, Total: total}, err
	case "counter":
		return b.counter()
	case "status":
		b.known = "type, state, text, source, size"
		value, err := b.requiredString("state")
		return state.SetStatus{State: value, Text: b.text("text")}, err
	case "timer":
		b.known = "type, action, source, size"
		action, err := b.requiredString("action")
		return state.TimerAction{Action: action}, err
	case "countdown":
		return b.countdown()
	default: // text
		b.known = "type, value, source, size"
		value, err := b.requiredText("value")
		return state.SetText{Value: value}, err
	}
}

func (b *writeBody) counter() (state.Input, error) {
	b.known = "type, set, inc, source, size"
	set, err := b.optionalNumber("set")
	if err != nil {
		return nil, err
	}
	if set != nil {
		if b.take("inc") != nil {
			b.warn("The counter used \"set\" and ignored \"inc\", so send only one next time.")
		}
		return state.SetCounter{Value: *set}, nil
	}
	inc, err := b.optionalNumber("inc")
	return state.IncCounter{By: inc}, err
}

func (b *writeBody) countdown() (state.Input, error) {
	b.known = "type, deadline, seconds, source, size"
	if b.fields["deadline"] != nil {
		const want = "an RFC 3339 time such as 2027-01-01T14:30:00Z"
		value, ok := jsonString(b.take("deadline"))
		if !ok {
			return nil, invalidField("deadline", want)
		}
		deadline, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return nil, invalidField("deadline", want)
		}
		if b.take("seconds") != nil {
			b.warn("The countdown used \"deadline\" and ignored \"seconds\", so send only one next time.")
		}
		return state.SetCountdown{Deadline: deadline}, nil
	}
	seconds, err := b.number("seconds")
	return state.SetCountdown{Seconds: &seconds}, err
}

func (b *writeBody) log() (state.LogInput, error) {
	b.known = "text, level, source"
	text, err := b.requiredText("text")
	return state.LogInput{Text: text, Source: b.optionalString("source"), Level: b.optionalString("level")}, err
}

// endSource reads the source of an end message. A source that is there must be
// readable: to use "unknown" would end the work of different writers.
func (b *writeBody) endSource() (string, error) {
	b.known = "source"
	raw := b.take("source")
	if raw == nil || isNull(raw) {
		return "", nil
	}
	source, ok := jsonString(raw)
	if !ok {
		return "", invalidField("source", "a JSON string")
	}
	return source, nil
}

func (b *writeBody) requiredString(field string) (string, error) {
	raw := b.take(field)
	if raw == nil || isNull(raw) {
		return "", missingField(field)
	}
	value, ok := jsonString(raw)
	if !ok {
		return "", invalidField(field, "a JSON string")
	}
	return value, nil
}

func (b *writeBody) optionalString(field string) string {
	raw := b.take(field)
	value, ok := jsonString(raw)
	if raw != nil && !ok {
		b.warnIgnored(field, "a JSON string")
	}
	return value
}

func (b *writeBody) requiredText(field string) (string, error) {
	raw := b.fields[field]
	if raw == nil || isNull(raw) {
		return "", missingField(field)
	}
	return b.text(field), nil
}

func (b *writeBody) text(field string) string {
	raw := b.take(field)
	switch {
	case raw == nil:
		return ""
	case isNull(raw):
		b.warnIgnored(field, "a JSON string")
		return ""
	}
	if value, ok := jsonString(raw); ok {
		return value
	}
	var compact bytes.Buffer
	_ = json.Compact(&compact, raw) // The enclosing JSON object already validated the value.
	b.warn(fmt.Sprintf("The %q field was stored as text, so send a JSON string next time.", field))
	return compact.String()
}

// optionalNumber gives nil if the field is not there. If it is there, it must
// be a number: a default in its place stores something false, for example a
// progress that is complete or a counter with 1 too many.
func (b *writeBody) optionalNumber(field string) (*float64, error) {
	raw := b.fields[field]
	if raw == nil {
		return nil, nil
	}
	if isNull(raw) {
		return nil, invalidField(field, "a finite JSON number, or omit the field")
	}
	value, err := b.number(field)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func (b *writeBody) number(field string) (float64, error) {
	raw := b.take(field)
	if raw == nil || isNull(raw) {
		return 0, missingField(field)
	}
	number, quoted := jsonString(raw)
	if !quoted {
		if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
			return 0, invalidField(field, "a finite JSON number")
		}
		number = string(raw)
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, invalidField(field, "a finite JSON number")
	}
	if quoted {
		b.warn(fmt.Sprintf("The %q field was converted from text to a number, so send a JSON number next time.", field))
	}
	return value, nil
}

func (b *writeBody) take(field string) json.RawMessage {
	raw := b.fields[field]
	delete(b.fields, field)
	return raw
}

func jsonString(raw json.RawMessage) (string, bool) {
	var value string
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	err := json.Unmarshal(raw, &value)
	return value, err == nil
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(raw, []byte("null")) }

func (b *writeBody) warnIgnored(field, want string) {
	b.warn(fmt.Sprintf("The %q field was ignored, so send %s next time.", field, want))
}

func (b *writeBody) warnUnknown() {
	advice := "this request needs no fields"
	if b.known != "" {
		advice = "this request uses only " + b.known
	}
	for _, field := range slices.Sorted(maps.Keys(b.fields)) {
		b.warn(fmt.Sprintf("The field %s was ignored, because %s.", fieldQuote(field), advice))
		if b.omitted {
			break
		}
	}
}

func (b *writeBody) warn(warnings ...string) {
	for _, warning := range warnings {
		if len(b.warnings) == maxWarnings-1 {
			b.omitted = true
			break
		}
		b.warnings = append(b.warnings, warning)
	}
}

func fieldQuote(field string) string {
	return strconv.Quote(shorten(field, 48))
}

func shorten(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	end := limit - len("...")
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "..."
}
