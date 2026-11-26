package calendar

import (
	"testing"
	"time"
)

func TestParseLocalTime(t *testing.T) {
	loc := time.FixedZone("test", 3600)
	now := time.Date(2026, 11, 26, 9, 30, 0, 0, loc)
	tests := []struct {
		in   string
		want time.Time
	}{
		{"2026-12-01 14:30", time.Date(2026, 12, 1, 14, 30, 0, 0, loc)},
		{"12:00", time.Date(2026, 11, 26, 12, 0, 0, 0, loc)},
	}
	for _, tt := range tests {
		got, err := parseLocalTime(tt.in, now)
		if err != nil {
			t.Errorf("parseLocalTime(%q): %v", tt.in, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("parseLocalTime(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
	for _, bad := range []string{"", "noon", "25:00", "2026-13-01 12:00", "2026-12-01"} {
		if got, err := parseLocalTime(bad, now); err == nil {
			t.Errorf("parseLocalTime(%q) = %s, want an error", bad, got)
		}
	}
}

func TestEventIDRoundTrip(t *testing.T) {
	ids := []EventID{
		{Identifier: "ABC:DEF"},
		{Identifier: "ABC:abc123@google.com"},
		{Identifier: "ABC:DEF", Occurrence: time.Unix(1795690800, 0)},
		{Identifier: "ABC:abc123@google.com", Occurrence: time.Unix(1795690800, 0)},
	}
	for _, id := range ids {
		got, err := ParseEventID(id.String())
		if err != nil {
			t.Errorf("ParseEventID(%q): %v", id, err)
			continue
		}
		if got.Identifier != id.Identifier || !got.Occurrence.Equal(id.Occurrence) {
			t.Errorf("ParseEventID(%q) = %+v, want %+v", id, got, id)
		}
	}
	if _, err := ParseEventID(""); err == nil {
		t.Error("ParseEventID(\"\") didn't fail")
	}
}

func TestReschedule(t *testing.T) {
	start := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	ev := Event{Start: start, End: start.Add(90 * time.Minute)}
	later := start.Add(3 * time.Hour)
	tests := []struct {
		name               string
		start              time.Time
		duration           time.Duration
		wantStart, wantEnd time.Time
	}{
		{"move keeps the length", later, 0, later, later.Add(90 * time.Minute)},
		{"new length keeps the start", time.Time{}, 30 * time.Minute, start, start.Add(30 * time.Minute)},
		{"both", later, time.Hour, later, later.Add(time.Hour)},
	}
	for _, tt := range tests {
		gotStart, gotEnd := reschedule(ev, tt.start, tt.duration)
		if !gotStart.Equal(tt.wantStart) || !gotEnd.Equal(tt.wantEnd) {
			t.Errorf("%s: got %s to %s, want %s to %s", tt.name, gotStart, gotEnd, tt.wantStart, tt.wantEnd)
		}
	}
}

func TestWhen(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, time.Local) }
	tests := []struct {
		ev   Event
		want string
	}{
		{Event{Start: at(26, 12, 0), End: at(26, 13, 0)}, "2026-11-26 12:00-13:00"},
		{Event{Start: at(26, 23, 0), End: at(27, 1, 0)}, "2026-11-26 23:00 to 2026-11-27 01:00"},
		{Event{Start: at(26, 0, 0), End: at(27, 0, 0), AllDay: true}, "2026-11-26 all day"},
		{Event{Start: at(26, 0, 0), End: at(28, 0, 0), AllDay: true}, "2026-11-26 to 2026-11-27 all day"},
	}
	for _, tt := range tests {
		if got := when(tt.ev); got != tt.want {
			t.Errorf("when(%s to %s) = %q, want %q", tt.ev.Start, tt.ev.End, got, tt.want)
		}
	}
}
