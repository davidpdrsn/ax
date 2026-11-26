// Package calendar adds events to Apple Calendar through Calendar.app's
// AppleScript interface.
package calendar

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/davidpdrsn/ax/internal/output"
	"github.com/spf13/cobra"
)

// New returns the calendar command group.
func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "calendar",
		Short: "Work with Apple Calendar",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newAddCommand())
	return cmd
}

func newAddCommand() *cobra.Command {
	var (
		start        startTime
		duration     time.Duration
		calendarName string
	)
	cmd := &cobra.Command{
		Use:   "add TITLE",
		Short: "Add an event to Apple Calendar",
		Long: `Add an event to Apple Calendar.

--start takes local time as "YYYY-MM-DD HH:MM", or "HH:MM" for today.
Without --calendar the event goes in the first calendar that Calendar.app
can write to.`,
		Example: `  ax calendar add "Lunch" --start 12:00
  ax calendar add "Review" --start "2026-12-01 14:30" --duration 30m --calendar Work`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if duration <= 0 {
				return fmt.Errorf("--duration must be positive, got %s", duration)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ev := event{
				Title:    args[0],
				Calendar: calendarName,
				Start:    start.t,
				End:      start.t.Add(duration),
			}
			added, err := addEvent(cmd.Context(), ev)
			if err != nil {
				return err
			}
			return output.Print(cmd, added, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "Added %q to %s, %s to %s\n",
					added.Title, added.Calendar,
					added.Start.Format("2006-01-02 15:04"), added.End.Format("15:04"))
				return err
			})
		},
	}
	cmd.Flags().Var(&start, "start", `start in local time, "YYYY-MM-DD HH:MM" or "HH:MM" for today`)
	cmd.Flags().DurationVar(&duration, "duration", time.Hour, "length of the event, such as 30m or 2h")
	cmd.Flags().StringVar(&calendarName, "calendar", "", "name of the calendar (default: the first writable one)")
	if err := cmd.MarkFlagRequired("start"); err != nil {
		panic(err) // Only fails if the flag doesn't exist.
	}
	return cmd
}

// startTime is a flag value for a local date and time.
type startTime struct{ t time.Time }

func (s *startTime) String() string {
	if s.t.IsZero() {
		return ""
	}
	return s.t.Format("2006-01-02 15:04")
}

func (s *startTime) Type() string { return "time" }

func (s *startTime) Set(v string) error {
	t, err := parseStart(v, time.Now())
	if err != nil {
		return err
	}
	s.t = t
	return nil
}

// parseStart reads v as local time. "HH:MM" means that time on the day of now.
func parseStart(v string, now time.Time) (time.Time, error) {
	if t, err := time.ParseInLocation("2006-01-02 15:04", v, now.Location()); err == nil {
		return t, nil
	}
	if clock, err := time.Parse("15:04", v); err == nil {
		y, m, d := now.Date()
		return time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, now.Location()), nil
	}
	return time.Time{}, fmt.Errorf(`%q is not "YYYY-MM-DD HH:MM" or "HH:MM"`, v)
}

type event struct {
	Title string `json:"title"`
	// Calendar is the calendar's name. Empty means the first writable one.
	Calendar string    `json:"calendar"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	// UID is Calendar.app's id for the event. addEvent sets it.
	UID string `json:"uid,omitempty"`
}

//go:embed add.applescript
var addScript string

// addEvent creates ev in Calendar.app and returns it with the calendar's name
// and the event's UID filled in.
func addEvent(ctx context.Context, ev event) (event, error) {
	cmd := exec.CommandContext(ctx, "osascript", append([]string{"-e", addScript}, scriptArgs(ev)...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return event{}, fmt.Errorf("adding the event in Calendar.app: %s", msg)
		}
		return event{}, fmt.Errorf("adding the event in Calendar.app: %w", err)
	}
	calendarName, uid, ok := strings.Cut(strings.TrimSpace(stdout.String()), "\n")
	if !ok {
		return event{}, errors.New("osascript printed no event UID")
	}
	ev.Calendar = calendarName
	ev.UID = uid
	return ev, nil
}

// scriptArgs are the arguments add.applescript takes. Times go as local wall
// clock parts, because AppleScript dates have no time zone. The numbers come
// first: osascript stops reading options at the first argument that isn't
// one, so a title such as "-x" can't be taken for an option.
func scriptArgs(ev event) []string {
	var args []string
	for _, t := range []time.Time{ev.Start.Local(), ev.End.Local()} {
		y, m, d := t.Date()
		secs := t.Hour()*3600 + t.Minute()*60 + t.Second()
		args = append(args, strconv.Itoa(y), strconv.Itoa(int(m)), strconv.Itoa(d), strconv.Itoa(secs))
	}
	return append(args, ev.Calendar, ev.Title)
}
