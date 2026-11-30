package calendar

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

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
	// Path is the event's file in the calendar home, the calendar's folder
	// and the file name, such as "E038048D-D8BE-4D4B-BF0A-DD42A1F29E83/x.ics".
	// Every occurrence of a repeating event has the same one.
	Path string
	// Occurrence is the original start of one occurrence of a repeating
	// event, and zero for an event that doesn't repeat.
	Occurrence time.Time
}

// String is Path, followed by "@" and the occurrence as Unix seconds for one
// occurrence of a repeating event.
func (id EventID) String() string {
	if id.Occurrence.IsZero() {
		return id.Path
	}
	return id.Path + "@" + strconv.FormatInt(id.Occurrence.Unix(), 10)
}

// MarshalText writes the id as String does, so JSON shows it as a string.
func (id EventID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

// ParseEventID reads an id that EventID.String wrote. A path can hold "@"
// itself, so only an "@" followed by nothing but digits starts the
// occurrence.
func ParseEventID(s string) (EventID, error) {
	if s == "" {
		return EventID{}, fmt.Errorf("the event id is empty")
	}
	if i := strings.LastIndexByte(s, '@'); i > 0 {
		if unix, err := strconv.ParseInt(s[i+1:], 10, 64); err == nil && unix >= 0 {
			return EventID{Path: s[:i], Occurrence: time.Unix(unix, 0)}, nil
		}
	}
	return EventID{Path: s}, nil
}

// Calendar is a calendar as ax prints it.
type Calendar struct {
	Name     string `json:"name"`
	Account  string `json:"account"`
	Writable bool   `json:"writable"`
	Default  bool   `json:"default"`
}

// eventFields are the fields of an event that add and update set. A nil
// field stays as it is.
type eventFields struct {
	Title    *string
	Start    *time.Time
	End      *time.Time
	Location *string
	Notes    *string
}
