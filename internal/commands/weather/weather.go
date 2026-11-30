// Package weather says when it rains or snows in Copenhagen, from DMI's
// forecast.
package weather

import (
	"fmt"
	"io"
	"strings"
	"time"
	// Embeds the time zone database, so Europe/Copenhagen loads on a
	// machine without one.
	_ "time/tzdata"

	"github.com/davidpdrsn/ax/internal/output"
	"github.com/spf13/cobra"
)

// wetHourMM is the least precipitation in an hour that counts as rain or
// snow. 0.1 mm is the smallest amount a rain gauge measures.
const wetHourMM = 0.1

// New returns the weather command.
func New() *cobra.Command {
	return &cobra.Command{
		Use:   "weather",
		Short: "Say if and when it rains or snows in Copenhagen for the rest of today",
		Long: `Say if and when it rains or snows in Copenhagen for the rest of today.

It reads the newest HARMONIE forecast from DMI's open data API, which DMI
updates every 3 hours. Each spell is a run of hours with at least 0.1 mm of
the same kind: rain, sleet or snow. Times and "today" are Copenhagen time,
whatever the machine's time zone.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			copenhagen, err := time.LoadLocation("Europe/Copenhagen")
			if err != nil {
				return err
			}
			steps, err := fetchSteps(cmd.Context())
			if err != nil {
				return err
			}
			now := time.Now().In(copenhagen)
			f := Forecast{Run: steps[0].at.In(copenhagen), From: now, To: midnightAfter(now)}
			f.Spells = spells(steps, f.From, f.To)
			return output.Print(cmd, f, func(w io.Writer) error {
				return writeForecast(w, f)
			})
		},
	}
}

// Forecast is the rain and snow forecast for Copenhagen from From to To.
type Forecast struct {
	// Run is when the forecast model ran.
	Run    time.Time `json:"forecast_run"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Spells []Spell   `json:"spells"`
}

// Kind is the kind of precipitation.
type Kind string

const (
	Rain  Kind = "rain"
	Sleet Kind = "sleet"
	Snow  Kind = "snow"
)

// kindOf says what falls, from how much of it is solid.
func kindOf(totalMM, solidMM float64) Kind {
	switch share := solidMM / totalMM; {
	case share < 0.25:
		return Rain
	case share > 0.75:
		return Snow
	default:
		return Sleet
	}
}

// Spell is a run of wet hours with the same kind of precipitation.
type Spell struct {
	Kind  Kind      `json:"kind"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	MM    float64   `json:"mm"`
}

// spells returns the spells in the hours of steps that overlap from to to.
// The hour that ends at a step is the change from the step before it.
func spells(steps []step, from, to time.Time) []Spell {
	result := []Spell{}
	for i := 1; i < len(steps); i++ {
		start, end := steps[i-1].at.In(from.Location()), steps[i].at.In(from.Location())
		if !end.After(from) || !start.Before(to) {
			continue
		}
		total := steps[i].totalMM - steps[i-1].totalMM
		if total < wetHourMM {
			continue
		}
		solid := max(0, steps[i].solidMM-steps[i-1].solidMM)
		kind := kindOf(total, solid)
		if n := len(result); n > 0 && result[n-1].Kind == kind && result[n-1].End.Equal(start) {
			result[n-1].End = end
			result[n-1].MM += total
			continue
		}
		result = append(result, Spell{Kind: kind, Start: start, End: end, MM: total})
	}
	return result
}

func writeForecast(w io.Writer, f Forecast) error {
	if len(f.Spells) == 0 {
		_, err := fmt.Fprintln(w, "No rain or snow in Copenhagen for the rest of today.")
		return err
	}
	for _, s := range f.Spells {
		when := fmt.Sprintf("from %s to %s", s.Start.Format("15:04"), s.End.Format("15:04"))
		if !s.Start.After(f.From) {
			when = "now until " + s.End.Format("15:04")
		}
		name := string(s.Kind)
		if _, err := fmt.Fprintf(w, "%s %s, %.1f mm\n", strings.ToUpper(name[:1])+name[1:], when, s.MM); err != nil {
			return err
		}
	}
	return nil
}

func midnightAfter(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, t.Location())
}
