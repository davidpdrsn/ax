package calendar

import (
	"slices"
	"testing"
	"time"
)

func TestParseStart(t *testing.T) {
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
		got, err := parseStart(tt.in, now)
		if err != nil {
			t.Errorf("parseStart(%q): %v", tt.in, err)
			continue
		}
		if !got.Equal(tt.want) {
			t.Errorf("parseStart(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
	for _, bad := range []string{"", "noon", "25:00", "2026-13-01 12:00", "2026-12-01"} {
		if got, err := parseStart(bad, now); err == nil {
			t.Errorf("parseStart(%q) = %s, want an error", bad, got)
		}
	}
}

func TestScriptArgs(t *testing.T) {
	start := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	got := scriptArgs(event{
		Title:    "-x",
		Calendar: "Work",
		Start:    start,
		End:      start.Add(90 * time.Minute),
	})
	want := []string{"2026", "11", "26", "43200", "2026", "11", "26", "48600", "Work", "-x"}
	if !slices.Equal(got, want) {
		t.Errorf("scriptArgs = %q, want %q", got, want)
	}
}
