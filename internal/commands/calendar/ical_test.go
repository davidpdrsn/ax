package calendar

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func parseFile(t *testing.T, lines ...string) *ical.Calendar {
	t.Helper()
	data := strings.Join(append(append([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:test"}, lines...), "END:VCALENDAR"), "\r\n") + "\r\n"
	file, err := ical.NewDecoder(strings.NewReader(data)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func encode(t *testing.T, file *ical.Calendar) string {
	t.Helper()
	var b bytes.Buffer
	if err := ical.NewEncoder(&b).Encode(file); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func copenhagen(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Copenhagen")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestEventOf(t *testing.T) {
	cph := copenhagen(t)
	tests := []struct {
		name  string
		lines []string
		want  Event
	}{
		{
			name: "timed event in a time zone",
			lines: []string{
				"BEGIN:VEVENT", "UID:a", "DTSTAMP:20260101T000000Z", "SUMMARY:Lunch", "LOCATION:Café",
				"DESCRIPTION:Two\\nlines", "DTSTART;TZID=Europe/Copenhagen:20261201T120000",
				"DTEND;TZID=Europe/Copenhagen:20261201T130000", "END:VEVENT",
			},
			want: Event{
				ID: EventID{Path: "CAL/a.ics"}, Title: "Lunch", Calendar: "General",
				Start: time.Date(2026, 12, 1, 12, 0, 0, 0, cph), End: time.Date(2026, 12, 1, 13, 0, 0, 0, cph),
				Location: "Café", Notes: "Two\nlines",
			},
		},
		{
			name: "all-day event without an end",
			lines: []string{
				"BEGIN:VEVENT", "UID:a", "DTSTAMP:20260101T000000Z", "SUMMARY:Off",
				"DTSTART;VALUE=DATE:20261201", "END:VEVENT",
			},
			want: Event{
				ID: EventID{Path: "CAL/a.ics"}, Title: "Off", Calendar: "General", AllDay: true,
				Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), End: time.Date(2026, 12, 2, 0, 0, 0, 0, time.Local),
			},
		},
		{
			name: "expanded occurrence of an all-day repeating event",
			lines: []string{
				"BEGIN:VEVENT", "UID:a", "DTSTAMP:20260101T000000Z", "SUMMARY:Birthday",
				"DTSTART;VALUE=DATE:20260316", "DTEND;VALUE=DATE:20260317",
				"RECURRENCE-ID:20260316T000000Z", "END:VEVENT",
			},
			want: Event{
				ID:    EventID{Path: "CAL/a.ics", Occurrence: time.Date(2026, 3, 16, 0, 0, 0, 0, time.UTC)},
				Title: "Birthday", Calendar: "General", AllDay: true, Recurring: true,
				Start: time.Date(2026, 3, 16, 0, 0, 0, 0, time.Local), End: time.Date(2026, 3, 17, 0, 0, 0, 0, time.Local),
			},
		},
		{
			name: "repeating event in a zone named by its offset, with a duration",
			lines: []string{
				"BEGIN:VEVENT", "UID:a", "DTSTAMP:20260101T000000Z", "SUMMARY:Standup",
				"DTSTART;TZID=GMT+0200:20260601T090000", "DURATION:PT15M", "RRULE:FREQ=DAILY", "END:VEVENT",
			},
			want: Event{
				ID:    EventID{Path: "CAL/a.ics", Occurrence: time.Date(2026, 6, 1, 7, 0, 0, 0, time.UTC)},
				Title: "Standup", Calendar: "General", Recurring: true,
				Start: time.Date(2026, 6, 1, 7, 0, 0, 0, time.UTC), End: time.Date(2026, 6, 1, 7, 15, 0, 0, time.UTC),
			},
		},
	}
	for _, tt := range tests {
		file := parseFile(t, tt.lines...)
		got, err := eventOf(file.Children[0], "CAL/a.ics", "General")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if !sameEvent(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func sameEvent(a, b Event) bool {
	return a.ID.Path == b.ID.Path && a.ID.Occurrence.Equal(b.ID.Occurrence) &&
		a.Title == b.Title && a.Calendar == b.Calendar && a.Start.Equal(b.Start) && a.End.Equal(b.End) &&
		a.AllDay == b.AllDay && a.Recurring == b.Recurring && a.Location == b.Location && a.Notes == b.Notes
}

// weekly is the file of a weekly event at 18:00 Copenhagen time from
// 2026-12-01.
func weekly(t *testing.T) *ical.Calendar {
	return parseFile(t,
		"BEGIN:VEVENT", "UID:w", "DTSTAMP:20260101T000000Z", "SUMMARY:Climbing", "LOCATION:Gym",
		"DTSTART;TZID=Europe/Copenhagen:20261201T180000", "DTEND;TZID=Europe/Copenhagen:20261201T200000",
		"RRULE:FREQ=WEEKLY", "END:VEVENT",
	)
}

func TestNewOverride(t *testing.T) {
	cph := copenhagen(t)
	file := weekly(t)
	m, err := master(file)
	if err != nil {
		t.Fatal(err)
	}
	occurrence := time.Date(2026, 12, 8, 18, 0, 0, 0, cph)
	o := newOverride(m, occurrence, occurrence, occurrence.Add(2*time.Hour))
	title := "Climbing with Ana"
	start, end := occurrence.Add(time.Hour), occurrence.Add(3*time.Hour)
	setFields(o, eventFields{Title: &title, Start: &start, End: &end}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	file.Children = append(file.Children, o)

	if got := override(file, occurrence); got != o {
		t.Fatalf("override(%s) = %v, want the new override", occurrence, got)
	}
	text := encode(t, file)
	for _, want := range []string{
		"RECURRENCE-ID;TZID=Europe/Copenhagen:20261208T180000",
		"DTSTART;TZID=Europe/Copenhagen:20261208T190000",
		"DTEND;TZID=Europe/Copenhagen:20261208T210000",
		"SUMMARY:Climbing with Ana",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the file is missing %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "RRULE") != 1 {
		t.Errorf("want only the event to have an RRULE:\n%s", text)
	}
	ev, err := eventOf(o, "CAL/w.ics", "General")
	if err != nil {
		t.Fatal(err)
	}
	if !ev.ID.Occurrence.Equal(occurrence) || ev.Location != "Gym" || !ev.Start.Equal(start) {
		t.Errorf("the override reads as %+v", ev)
	}
}

func TestExclude(t *testing.T) {
	cph := copenhagen(t)
	file := weekly(t)
	m, err := master(file)
	if err != nil {
		t.Fatal(err)
	}
	occurrence := time.Date(2026, 12, 8, 18, 0, 0, 0, cph)
	file.Children = append(file.Children, newOverride(m, occurrence, occurrence, occurrence.Add(time.Hour)))
	exclude(file, m, occurrence)

	if override(file, occurrence) != nil {
		t.Error("exclude left the occurrence's override")
	}
	if text := encode(t, file); !strings.Contains(text, "EXDATE;TZID=Europe/Copenhagen:20261208T180000") {
		t.Errorf("the file has no EXDATE for the occurrence:\n%s", text)
	}
}

func TestExcludeAllDay(t *testing.T) {
	file := parseFile(t,
		"BEGIN:VEVENT", "UID:b", "DTSTAMP:20260101T000000Z", "SUMMARY:Birthday",
		"DTSTART;VALUE=DATE:20260316", "RRULE:FREQ=YEARLY", "END:VEVENT",
	)
	m, err := master(file)
	if err != nil {
		t.Fatal(err)
	}
	exclude(file, m, time.Date(2027, 3, 16, 0, 0, 0, 0, time.UTC))
	if text := encode(t, file); !strings.Contains(text, "EXDATE;VALUE=DATE:20270316") {
		t.Errorf("the file has no EXDATE for the occurrence:\n%s", text)
	}
}

func TestNewEventFile(t *testing.T) {
	title, location, empty := "Haircut", "Falkonér Allé 37", ""
	start := time.Date(2026, 12, 1, 11, 45, 0, 0, copenhagen(t))
	end := start.Add(45 * time.Minute)
	file := newEventFile("U1", eventFields{Title: &title, Start: &start, End: &end, Location: &location, Notes: &empty}, start)
	text := encode(t, file)
	for _, want := range []string{"UID:U1", "SUMMARY:Haircut", "DTSTART:20261201T104500Z", "DTEND:20261201T113000Z", "LOCATION:Falkonér Allé 37"} {
		if !strings.Contains(text, want) {
			t.Errorf("the file is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "DESCRIPTION") {
		t.Errorf("empty notes wrote a DESCRIPTION:\n%s", text)
	}
}

func TestElementText(t *testing.T) {
	bare := `<multistatus xmlns="DAV:"><response><propstat><prop>` +
		`<schedule-default-calendar-URL xmlns="urn:ietf:params:xml:ns:caldav">/1/calendars/A/</schedule-default-calendar-URL>` +
		`</prop></propstat></response></multistatus>`
	wrapped := `<d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:response><d:propstat><d:prop>` +
		`<c:schedule-inbox-URL><d:href> /1/inbox/ </d:href></c:schedule-inbox-URL>` +
		`</d:prop></d:propstat></d:response></d:multistatus>`
	tests := []struct{ body, name, want string }{
		{bare, "schedule-default-calendar-URL", "/1/calendars/A/"},
		{wrapped, "schedule-inbox-URL", "/1/inbox/"},
	}
	for _, tt := range tests {
		got, err := elementText(strings.NewReader(tt.body), tt.name)
		if err != nil || got != tt.want {
			t.Errorf("elementText(%s) = %q, %v, want %q", tt.name, got, err, tt.want)
		}
	}
	if _, err := elementText(strings.NewReader(bare), "missing"); err == nil {
		t.Error("elementText found an element that isn't there")
	}
}
