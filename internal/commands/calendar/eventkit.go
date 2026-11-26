package calendar

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed eventkit.js
var eventkitScript string

// Event is a calendar event as ax prints it.
type Event struct {
	ID        EventID   `json:"id"`
	Title     string    `json:"title"`
	Calendar  string    `json:"calendar"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	AllDay    bool      `json:"all_day"`
	Recurring bool      `json:"recurring"`
	Location  string    `json:"location"`
	Notes     string    `json:"notes"`
}

// EventID names an event, or one occurrence of a repeating event.
type EventID struct {
	// Identifier is EventKit's event identifier. Every occurrence of a
	// repeating event has the same one.
	Identifier string
	// Occurrence is the original start of one occurrence of a repeating
	// event, and zero for an event that doesn't repeat.
	Occurrence time.Time
}

// String is Identifier, followed by "@" and the occurrence as Unix seconds
// for one occurrence of a repeating event.
func (id EventID) String() string {
	if id.Occurrence.IsZero() {
		return id.Identifier
	}
	return id.Identifier + "@" + strconv.FormatInt(id.Occurrence.Unix(), 10)
}

// MarshalText writes the id as String does, so JSON shows it as a string.
func (id EventID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

// ParseEventID reads an id that EventID.String wrote. An identifier can hold
// "@" itself, so only an "@" followed by nothing but digits starts the
// occurrence.
func ParseEventID(s string) (EventID, error) {
	if s == "" {
		return EventID{}, fmt.Errorf("the event id is empty")
	}
	if i := strings.LastIndexByte(s, '@'); i > 0 {
		if unix, err := strconv.ParseInt(s[i+1:], 10, 64); err == nil && unix >= 0 {
			return EventID{Identifier: s[:i], Occurrence: time.Unix(unix, 0)}, nil
		}
	}
	return EventID{Identifier: s}, nil
}

// Calendar is a calendar as ax prints it.
type Calendar struct {
	Name     string `json:"name"`
	Account  string `json:"account"`
	Writable bool   `json:"writable"`
	Default  bool   `json:"default"`
}

// Span says which occurrences of a repeating event a change applies to.
type Span string

const (
	SpanThis   Span = "this"
	SpanFuture Span = "future"
)

// eventFields are the fields of an event that add and update set. A nil
// field stays as it is.
type eventFields struct {
	Title    *string `json:"title,omitempty"`
	Start    *int64  `json:"start,omitempty"`
	End      *int64  `json:"end,omitempty"`
	Location *string `json:"location,omitempty"`
	Notes    *string `json:"notes,omitempty"`
}

func unixPtr(t time.Time) *int64 {
	u := t.Unix()
	return &u
}

// eventRef is how the script finds an event.
type eventRef struct {
	Identifier string `json:"identifier"`
	Occurrence *int64 `json:"occurrence"`
}

func refFor(id EventID) eventRef {
	ref := eventRef{Identifier: id.Identifier}
	if !id.Occurrence.IsZero() {
		ref.Occurrence = unixPtr(id.Occurrence)
	}
	return ref
}

func listCalendars(ctx context.Context) ([]Calendar, error) {
	var cals []Calendar
	err := runEventKit(ctx, struct {
		Op string `json:"op"`
	}{"calendars"}, &cals)
	return cals, err
}

func listEvents(ctx context.Context, from, to time.Time, calendar string) ([]Event, error) {
	var raw []scriptEvent
	err := runEventKit(ctx, struct {
		Op       string `json:"op"`
		From     int64  `json:"from"`
		To       int64  `json:"to"`
		Calendar string `json:"calendar,omitempty"`
	}{"list", from.Unix(), to.Unix(), calendar}, &raw)
	if err != nil {
		return nil, err
	}
	events := make([]Event, len(raw))
	for i, r := range raw {
		events[i] = r.event()
	}
	return events, nil
}

func getEvent(ctx context.Context, id EventID) (Event, error) {
	return runEventOp(ctx, struct {
		Op string `json:"op"`
		eventRef
	}{"get", refFor(id)})
}

func addEvent(ctx context.Context, calendar string, fields eventFields) (Event, error) {
	return runEventOp(ctx, struct {
		Op       string `json:"op"`
		Calendar string `json:"calendar,omitempty"`
		eventFields
	}{"add", calendar, fields})
}

func updateEvent(ctx context.Context, id EventID, span Span, fields eventFields) (Event, error) {
	return runEventOp(ctx, struct {
		Op   string `json:"op"`
		Span Span   `json:"span"`
		eventRef
		eventFields
	}{"update", span, refFor(id), fields})
}

func deleteEvent(ctx context.Context, id EventID, span Span) (Event, error) {
	return runEventOp(ctx, struct {
		Op   string `json:"op"`
		Span Span   `json:"span"`
		eventRef
	}{"delete", span, refFor(id)})
}

// scriptEvent is an event as eventkit.js prints it.
type scriptEvent struct {
	Identifier string `json:"identifier"`
	Occurrence *int64 `json:"occurrence"`
	Title      string `json:"title"`
	Calendar   string `json:"calendar"`
	Start      int64  `json:"start"`
	End        int64  `json:"end"`
	AllDay     bool   `json:"all_day"`
	Recurring  bool   `json:"recurring"`
	Location   string `json:"location"`
	Notes      string `json:"notes"`
}

func (s scriptEvent) event() Event {
	id := EventID{Identifier: s.Identifier}
	if s.Occurrence != nil {
		id.Occurrence = time.Unix(*s.Occurrence, 0)
	}
	return Event{
		ID:        id,
		Title:     s.Title,
		Calendar:  s.Calendar,
		Start:     time.Unix(s.Start, 0),
		End:       time.Unix(s.End, 0),
		AllDay:    s.AllDay,
		Recurring: s.Recurring,
		Location:  s.Location,
		Notes:     s.Notes,
	}
}

func runEventOp(ctx context.Context, req any) (Event, error) {
	var raw scriptEvent
	if err := runEventKit(ctx, req, &raw); err != nil {
		return Event{}, err
	}
	return raw.event(), nil
}

// osascriptError matches the message osascript prints for an uncaught
// error, such as "execution error: Error: Error: no event with id x (-2700)".
var osascriptError = regexp.MustCompile(`execution error: (?:Error: )*(.*) \(-?\d+\)$`)

// runEventKit runs eventkit.js with req and decodes what it prints into
// result.
func runEventKit(ctx context.Context, req, result any) error {
	arg, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("encoding the request: %w", err)
	}
	// The JSON argument starts with "{", so osascript can't take it for an
	// option.
	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", eventkitScript, string(arg))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if m := osascriptError.FindStringSubmatch(msg); m != nil {
			msg = m[1]
		}
		if msg == "" {
			return fmt.Errorf("running the EventKit script: %w", err)
		}
		return fmt.Errorf("calendar: %s", msg)
	}
	if err := json.Unmarshal(stdout.Bytes(), result); err != nil {
		return fmt.Errorf("reading what the EventKit script printed: %w\n%s", err, stdout.String())
	}
	return nil
}
