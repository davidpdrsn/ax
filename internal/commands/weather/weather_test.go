package weather

import (
	"bytes"
	"math"
	"testing"
	"time"
)

func TestSpells(t *testing.T) {
	loc := time.FixedZone("test", 3600)
	at := func(hour int) time.Time { return time.Date(2026, 11, 26, hour, 0, 0, 0, loc) }
	// Running totals in mm. Each hour's amount is the change from the hour
	// before.
	steps := []step{
		{at: at(9), totalMM: 0, solidMM: 0},
		{at: at(10), totalMM: 0.5, solidMM: 0},    // 09-10: 0.5 rain
		{at: at(11), totalMM: 1.5, solidMM: 0},    // 10-11: 1.0 rain
		{at: at(12), totalMM: 1.55, solidMM: 0},   // 11-12: dry, under 0.1
		{at: at(13), totalMM: 2.05, solidMM: 0.5}, // 12-13: 0.5 snow
		{at: at(14), totalMM: 2.55, solidMM: 0.7}, // 13-14: 0.5 sleet
		{at: at(15), totalMM: 3.05, solidMM: 1.2}, // 14-15: 0.5 snow
	}
	got := spells(steps, at(9).Add(30*time.Minute), at(15))
	want := []Spell{
		{Kind: Rain, Start: at(9), End: at(11), MM: 1.5},
		{Kind: Snow, Start: at(12), End: at(13), MM: 0.5},
		{Kind: Sleet, Start: at(13), End: at(14), MM: 0.5},
		{Kind: Snow, Start: at(14), End: at(15), MM: 0.5},
	}
	if len(got) != len(want) {
		t.Fatalf("spells = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Kind != w.Kind || !g.Start.Equal(w.Start) || !g.End.Equal(w.End) || math.Abs(g.MM-w.MM) > 1e-9 {
			t.Errorf("spell %d = %+v, want %+v", i, g, w)
		}
	}

	if got := spells(steps, at(11), at(12)); len(got) != 0 {
		t.Errorf("spells in a dry hour = %+v, want none", got)
	}
}

func TestParseSteps(t *testing.T) {
	body := []byte(`{"type":"FeatureCollection","features":[
		{"type":"Feature","properties":{"total-precipitation":0.5,"time-integral-of-total-solid-precipitation-flux":0.1,"step":"2026-11-26T13:00:00.000Z"}},
		{"type":"Feature","properties":{"total-precipitation":0.0,"time-integral-of-total-solid-precipitation-flux":0.0,"step":"2026-11-26T12:00:00.000Z"}}
	]}`)
	steps, err := parseSteps(body)
	if err != nil {
		t.Fatal(err)
	}
	want := []step{
		{at: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)},
		{at: time.Date(2026, 11, 26, 13, 0, 0, 0, time.UTC), totalMM: 0.5, solidMM: 0.1},
	}
	for i := range want {
		if !steps[i].at.Equal(want[i].at) || steps[i].totalMM != want[i].totalMM || steps[i].solidMM != want[i].solidMM {
			t.Errorf("step %d = %+v, want %+v", i, steps[i], want[i])
		}
	}
}

func TestWriteForecast(t *testing.T) {
	loc := time.FixedZone("test", 3600)
	at := func(hour, minute int) time.Time { return time.Date(2026, 11, 26, hour, minute, 0, 0, loc) }
	f := Forecast{From: at(9, 30), To: at(24, 0), Spells: []Spell{
		{Kind: Rain, Start: at(9, 0), End: at(11, 0), MM: 1.5},
		{Kind: Snow, Start: at(20, 0), End: at(22, 0), MM: 0.44},
	}}
	var buf bytes.Buffer
	if err := writeForecast(&buf, f); err != nil {
		t.Fatal(err)
	}
	want := "Rain now until 11:00, 1.5 mm\nSnow from 20:00 to 22:00, 0.4 mm\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}
