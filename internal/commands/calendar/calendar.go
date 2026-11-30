// Package calendar reads and changes the calendars of David's iCloud account
// over CalDAV, so it works on any machine.
package calendar

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/davidpdrsn/ax/internal/output"
	"github.com/spf13/cobra"
)

// New returns the calendar command group.
func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "calendar",
		Short: "List, add, change and delete events in iCloud Calendar",
		Long: `List, add, change and delete events in iCloud Calendar.

The commands reach the calendars of an iCloud account over CalDAV, so they
work on any machine. They read the Apple ID and an app-specific password
from ~/.config/ax/icloud.json:

  {"username": "<Apple ID>", "app_password": "<app-specific password>"}

Make the password at account.apple.com, Sign-In and Security, App-Specific
Passwords.

Times are local. A time flag takes "YYYY-MM-DD HH:MM", or "HH:MM" for today.

Every event has an id, which list prints. One occurrence of a repeating
event has an id that ends in "@" and its original start in Unix seconds.
update and delete change only that occurrence.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newAddCommand(),
		newCalendarsCommand(),
		newDeleteCommand(),
		newGetCommand(),
		newListCommand(),
		newUpdateCommand(),
	)
	return cmd
}

func newCalendarsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "calendars",
		Short: "List the calendars",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			cals, err := s.calendars(cmd.Context())
			if err != nil {
				return err
			}
			return output.Print(cmd, cals, func(w io.Writer) error {
				for _, c := range cals {
					var notes []string
					if c.Default {
						notes = append(notes, "default")
					}
					if !c.Writable {
						notes = append(notes, "read-only")
					}
					line := fmt.Sprintf("%s (%s)", c.Name, c.Account)
					if len(notes) > 0 {
						line += ", " + strings.Join(notes, ", ")
					}
					if _, err := fmt.Fprintln(w, line); err != nil {
						return err
					}
				}
				return nil
			})
		},
	}
}

func newListCommand() *cobra.Command {
	var (
		from         day
		days         int
		calendarName string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the events in a range of days",
		Example: `  ax calendar list
  ax calendar list --from 2026-12-01 --days 7 --calendar Work`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.NoArgs(cmd, args); err != nil {
				return err
			}
			if days < 1 {
				return fmt.Errorf("--days must be at least 1, got %d", days)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			start := from.t
			if start.IsZero() {
				start = midnight(time.Now())
			}
			end := start.AddDate(0, 0, days)
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			events, err := s.list(cmd.Context(), start, end, calendarName)
			if err != nil {
				return err
			}
			slices.SortStableFunc(events, func(a, b Event) int { return a.Start.Compare(b.Start) })
			return output.Print(cmd, events, func(w io.Writer) error {
				for _, ev := range events {
					if err := writeEvent(w, ev); err != nil {
						return err
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().Var(&from, "from", `first day, "YYYY-MM-DD" (default today)`)
	cmd.Flags().IntVar(&days, "days", 1, "number of days")
	cmd.Flags().StringVar(&calendarName, "calendar", "", "only this calendar")
	return cmd
}

func newGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get ID",
		Short: "Print one event",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := ParseEventID(args[0])
			if err != nil {
				return err
			}
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			ev, err := s.get(cmd.Context(), id)
			if err != nil {
				return err
			}
			return printEvent(cmd, ev)
		},
	}
}

func newAddCommand() *cobra.Command {
	var (
		start        localTime
		duration     time.Duration
		calendarName string
		location     string
		notes        string
	)
	cmd := &cobra.Command{
		Use:   "add TITLE",
		Short: "Add an event",
		Example: `  ax calendar add "Lunch" --start 12:00
  ax calendar add "Review" --start "2026-12-01 14:30" --duration 30m --calendar Work`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			return checkDuration(duration)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			end := start.t.Add(duration)
			fields := eventFields{Title: &args[0], Start: &start.t, End: &end}
			if location != "" {
				fields.Location = &location
			}
			if notes != "" {
				fields.Notes = &notes
			}
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			ev, err := s.add(cmd.Context(), calendarName, fields)
			if err != nil {
				return err
			}
			return printEvent(cmd, ev)
		},
	}
	cmd.Flags().Var(&start, "start", `start, "YYYY-MM-DD HH:MM" or "HH:MM" for today`)
	cmd.Flags().DurationVar(&duration, "duration", time.Hour, "length, such as 30m or 2h")
	cmd.Flags().StringVar(&calendarName, "calendar", "", "name of the calendar (default: the account's default calendar)")
	cmd.Flags().StringVar(&location, "location", "", "location")
	cmd.Flags().StringVar(&notes, "notes", "", "notes")
	if err := cmd.MarkFlagRequired("start"); err != nil {
		panic(err) // Only fails if the flag doesn't exist.
	}
	return cmd
}

func newUpdateCommand() *cobra.Command {
	var (
		title    string
		start    localTime
		duration time.Duration
		location string
		notes    string
	)
	fieldFlags := []string{"title", "start", "duration", "location", "notes"}
	cmd := &cobra.Command{
		Use:   "update ID",
		Short: "Change an event",
		Long: `Change an event. Fields without a flag stay as they are.

--start moves the event and keeps its length. --duration changes its length
and keeps its start.`,
		Example: `  ax calendar update ID --start 15:00
  ax calendar update ID --title "Lunch with Ana" --location Café`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if !slices.ContainsFunc(fieldFlags, cmd.Flags().Changed) {
				return fmt.Errorf("nothing to change; pass at least one of --%s", strings.Join(fieldFlags, ", --"))
			}
			if cmd.Flags().Changed("duration") {
				return checkDuration(duration)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := ParseEventID(args[0])
			if err != nil {
				return err
			}
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			changed := cmd.Flags().Changed
			var fields eventFields
			if changed("start") || changed("duration") {
				ev, err := s.get(cmd.Context(), id)
				if err != nil {
					return err
				}
				newStart, newEnd := reschedule(ev, start.t, duration)
				fields.Start, fields.End = &newStart, &newEnd
			}
			if changed("title") {
				fields.Title = &title
			}
			if changed("location") {
				fields.Location = &location
			}
			if changed("notes") {
				fields.Notes = &notes
			}
			ev, err := s.update(cmd.Context(), id, fields)
			if err != nil {
				return err
			}
			return printEvent(cmd, ev)
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "new title")
	cmd.Flags().Var(&start, "start", `new start, "YYYY-MM-DD HH:MM" or "HH:MM" for today`)
	cmd.Flags().DurationVar(&duration, "duration", 0, "new length, such as 30m or 2h")
	cmd.Flags().StringVar(&location, "location", "", `new location, "" to clear it`)
	cmd.Flags().StringVar(&notes, "notes", "", `new notes, "" to clear them`)
	return cmd
}

// reschedule returns ev's new start and end. A zero start keeps ev's start,
// and a zero duration keeps its length.
func reschedule(ev Event, start time.Time, duration time.Duration) (time.Time, time.Time) {
	if start.IsZero() {
		start = ev.Start
	}
	if duration == 0 {
		duration = ev.End.Sub(ev.Start)
	}
	return start, start.Add(duration)
}

func newDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete ID",
		Short: "Delete an event",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := ParseEventID(args[0])
			if err != nil {
				return err
			}
			s, err := openStore(cmd.Context())
			if err != nil {
				return err
			}
			ev, err := s.delete(cmd.Context(), id)
			if err != nil {
				return err
			}
			return output.Print(cmd, ev, func(w io.Writer) error {
				_, err := fmt.Fprint(w, "Deleted ")
				if err != nil {
					return err
				}
				return writeEvent(w, ev)
			})
		},
	}
}

func checkDuration(d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("--duration must be positive, got %s", d)
	}
	return nil
}

func printEvent(cmd *cobra.Command, ev Event) error {
	return output.Print(cmd, ev, func(w io.Writer) error { return writeEvent(w, ev) })
}

// writeEvent writes ev on one line: when, title, calendar and id.
func writeEvent(w io.Writer, ev Event) error {
	_, err := fmt.Fprintf(w, "%s  %s  (%s)  %s\n", when(ev), ev.Title, ev.Calendar, ev.ID)
	return err
}

func when(ev Event) string {
	const day, clock = "2006-01-02", "15:04"
	start, end := ev.Start.Local(), ev.End.Local()
	if ev.AllDay {
		// An all-day event ends at midnight after its last day.
		last := end.Add(-time.Second)
		if last.Format(day) == start.Format(day) {
			return start.Format(day) + " all day"
		}
		return start.Format(day) + " to " + last.Format(day) + " all day"
	}
	if end.Format(day) == start.Format(day) {
		return start.Format(day+" "+clock) + "-" + end.Format(clock)
	}
	return start.Format(day+" "+clock) + " to " + end.Format(day+" "+clock)
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// localTime is a flag value for a local date and time.
type localTime struct{ t time.Time }

func (l *localTime) String() string {
	if l.t.IsZero() {
		return ""
	}
	return l.t.Format("2006-01-02 15:04")
}

func (l *localTime) Type() string { return "time" }

func (l *localTime) Set(v string) error {
	t, err := parseLocalTime(v, time.Now())
	if err != nil {
		return err
	}
	l.t = t
	return nil
}

// parseLocalTime reads v as local time. "HH:MM" means that time on the day
// of now.
func parseLocalTime(v string, now time.Time) (time.Time, error) {
	if t, err := time.ParseInLocation("2006-01-02 15:04", v, now.Location()); err == nil {
		return t, nil
	}
	if clock, err := time.Parse("15:04", v); err == nil {
		y, m, d := now.Date()
		return time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, now.Location()), nil
	}
	return time.Time{}, fmt.Errorf(`%q is not "YYYY-MM-DD HH:MM" or "HH:MM"`, v)
}

// day is a flag value for the start of a local day.
type day struct{ t time.Time }

func (d *day) String() string {
	if d.t.IsZero() {
		return ""
	}
	return d.t.Format("2006-01-02")
}

func (d *day) Type() string { return "date" }

func (d *day) Set(v string) error {
	t, err := time.ParseInLocation("2006-01-02", v, time.Local)
	if err != nil {
		return fmt.Errorf(`%q is not "YYYY-MM-DD"`, v)
	}
	d.t = t
	return nil
}
