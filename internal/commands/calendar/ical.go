package calendar

// CalDAV stores each event as an iCalendar file (RFC 5545). The file of a
// repeating event has the event with its RRULE, and a VEVENT for each
// occurrence that differs from the rule, with a RECURRENCE-ID that is the
// occurrence's original start. The functions here read and change those
// components and don't do any I/O.

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"strconv"
	"time"
	// Embeds the time zone database, so a TZID such as Europe/Copenhagen
	// loads on a machine without one.
	_ "time/tzdata"

	"github.com/emersion/go-ical"
)

// productID is the PRODID of files ax writes.
const productID = "-//davidpdrsn//ax//EN"

// eventOf reads a VEVENT in the file at path in calendar.
func eventOf(c *ical.Component, path, calendar string) (Event, error) {
	start, end, err := span(c)
	if err != nil {
		return Event{}, fmt.Errorf("reading the time of %s: %w", path, err)
	}
	occurrence, err := occurrenceOf(c)
	if err != nil {
		return Event{}, fmt.Errorf("reading the occurrence of %s: %w", path, err)
	}
	return Event{
		ID:        EventID{Path: path, Occurrence: occurrence},
		Title:     text(c, ical.PropSummary),
		Calendar:  calendar,
		Start:     start.Local(),
		End:       end.Local(),
		AllDay:    isDate(c.Props.Get(ical.PropDateTimeStart)),
		Recurring: !occurrence.IsZero(),
		Location:  text(c, ical.PropLocation),
		Notes:     text(c, ical.PropDescription),
	}, nil
}

// span returns when c starts and ends. Dates are local midnights.
func span(c *ical.Component) (time.Time, time.Time, error) {
	startProp := c.Props.Get(ical.PropDateTimeStart)
	if startProp == nil {
		return time.Time{}, time.Time{}, fmt.Errorf("it has no DTSTART")
	}
	start, err := timeOf(startProp, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if p := c.Props.Get(ical.PropDateTimeEnd); p != nil {
		end, err := timeOf(p, time.Local)
		return start, end, err
	}
	if p := c.Props.Get(ical.PropDuration); p != nil {
		d, err := p.Duration()
		return start, start.Add(d), err
	}
	if isDate(startProp) {
		return start, start.AddDate(0, 0, 1), nil
	}
	return start, start, nil
}

// timeOf reads a time property. It reads a date, or a time without a time
// zone, in loc.
func timeOf(p *ical.Prop, loc *time.Location) (time.Time, error) {
	tzid := p.Params.Get(ical.ParamTimezoneID)
	if tzid == "" || isDate(p) || len(p.Value) > 0 && p.Value[len(p.Value)-1] == 'Z' {
		return p.DateTime(loc)
	}
	zone, err := zoneNamed(tzid)
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation("20060102T150405", p.Value, zone)
}

// fixedZoneName matches a time zone name that is an offset from UTC, such as
// "GMT+0200", which some apps write instead of an IANA name.
var fixedZoneName = regexp.MustCompile(`^(?:GMT|UTC)([+-])(\d{2}):?(\d{2})$`)

// zoneNamed returns the time zone of a TZID: an IANA zone, or an offset from
// UTC such as "GMT+0200".
func zoneNamed(tzid string) (*time.Location, error) {
	if loc, err := time.LoadLocation(tzid); err == nil {
		return loc, nil
	}
	m := fixedZoneName.FindStringSubmatch(tzid)
	if m == nil {
		return nil, fmt.Errorf("unknown time zone %q", tzid)
	}
	hours, _ := strconv.Atoi(m[2])
	minutes, _ := strconv.Atoi(m[3])
	offset := hours*3600 + minutes*60
	if m[1] == "-" {
		offset = -offset
	}
	return time.FixedZone(tzid, offset), nil
}

// occurrenceOf returns the original start of the occurrence c is, or zero if
// c doesn't repeat. An occurrence that a server expanded and one that
// differs from the rule have a RECURRENCE-ID. The event of a repeating file
// is its first occurrence.
func occurrenceOf(c *ical.Component) (time.Time, error) {
	if p := c.Props.Get(ical.PropRecurrenceID); p != nil {
		return instant(p)
	}
	if repeats(c) {
		return instant(c.Props.Get(ical.PropDateTimeStart))
	}
	return time.Time{}, nil
}

// instant reads a time property and reads a date as midnight UTC. iCloud
// writes the RECURRENCE-ID of an expanded all-day occurrence that way, so an
// occurrence reads the same from expanded and stored files.
func instant(p *ical.Prop) (time.Time, error) {
	return timeOf(p, time.UTC)
}

func repeats(c *ical.Component) bool {
	return c.Props.Get(ical.PropRecurrenceRule) != nil || c.Props.Get(ical.PropRecurrenceDates) != nil
}

func isDate(p *ical.Prop) bool {
	return p != nil && p.ValueType() == ical.ValueDate
}

// text returns the text of the property name, and "" if c doesn't have it
// or it doesn't parse.
func text(c *ical.Component, name string) string {
	s, _ := c.Props.Text(name)
	return s
}

// master returns the event of a file, the VEVENT without a RECURRENCE-ID.
func master(file *ical.Calendar) (*ical.Component, error) {
	for _, c := range file.Children {
		if c.Name == ical.CompEvent && c.Props.Get(ical.PropRecurrenceID) == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("the file has no event")
}

// override returns the VEVENT for the occurrence at occurrence, or nil if
// that occurrence follows the rule.
func override(file *ical.Calendar, occurrence time.Time) *ical.Component {
	for _, c := range file.Children {
		if c.Name != ical.CompEvent {
			continue
		}
		if p := c.Props.Get(ical.PropRecurrenceID); p != nil {
			if t, err := instant(p); err == nil && t.Equal(occurrence) {
				return c
			}
		}
	}
	return nil
}

// newOverride returns a VEVENT for one occurrence of the repeating event m:
// a copy of m without its rule, at start to end.
func newOverride(m *ical.Component, occurrence, start, end time.Time) *ical.Component {
	c := ical.NewComponent(ical.CompEvent)
	for name, props := range m.Props {
		switch name {
		case ical.PropRecurrenceRule, ical.PropRecurrenceDates, ical.PropExceptionDates,
			ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration:
			continue
		}
		c.Props[name] = append([]ical.Prop(nil), props...)
	}
	c.Children = append(c.Children, m.Children...)
	like := m.Props.Get(ical.PropDateTimeStart)
	c.Props.Set(timeProp(ical.PropRecurrenceID, occurrence, like, time.UTC))
	c.Props.Set(timeProp(ical.PropDateTimeStart, start, like, time.Local))
	c.Props.Set(timeProp(ical.PropDateTimeEnd, end, like, time.Local))
	return c
}

// exclude removes the occurrence at occurrence from the repeating event m in
// file: it drops the occurrence's VEVENT, if it has one, and adds an EXDATE
// for it to m.
func exclude(file *ical.Calendar, m *ical.Component, occurrence time.Time) {
	if o := override(file, occurrence); o != nil {
		children := file.Children[:0]
		for _, c := range file.Children {
			if c != o {
				children = append(children, c)
			}
		}
		file.Children = children
	}
	m.Props.Add(timeProp(ical.PropExceptionDates, occurrence, m.Props.Get(ical.PropDateTimeStart), time.UTC))
}

// setFields sets the fields f has on c. A missing field stays as it is. An
// empty location or notes removes it.
func setFields(c *ical.Component, f eventFields, now time.Time) {
	like := c.Props.Get(ical.PropDateTimeStart)
	if f.Title != nil {
		c.Props.SetText(ical.PropSummary, *f.Title)
	}
	if f.Start != nil {
		c.Props.Set(timeProp(ical.PropDateTimeStart, *f.Start, like, time.Local))
	}
	if f.End != nil {
		c.Props.Del(ical.PropDuration)
		c.Props.Set(timeProp(ical.PropDateTimeEnd, *f.End, like, time.Local))
	}
	setText(c, ical.PropLocation, f.Location)
	setText(c, ical.PropDescription, f.Notes)
	c.Props.SetDateTime(ical.PropDateTimeStamp, now.UTC())
}

func setText(c *ical.Component, name string, value *string) {
	switch {
	case value == nil:
	case *value == "":
		c.Props.Del(name)
	default:
		c.Props.SetText(name, *value)
	}
}

// timeProp returns the property name with t, written the way the property
// like is: as a date in dateLoc, as a time in like's time zone, or in UTC.
// A RECURRENCE-ID or EXDATE has to match the form of the event's DTSTART,
// and a changed DTSTART or DTEND keeps it.
func timeProp(name string, t time.Time, like *ical.Prop, dateLoc *time.Location) *ical.Prop {
	p := ical.NewProp(name)
	switch {
	case isDate(like):
		p.SetDate(t.In(dateLoc))
	case like != nil && like.Params.Get(ical.ParamTimezoneID) != "":
		tzid := like.Params.Get(ical.ParamTimezoneID)
		zone, err := zoneNamed(tzid)
		if err != nil {
			p.SetDateTime(t.UTC())
			break
		}
		p.SetDateTime(t.In(zone))
		// SetDateTime names the zone after the Location, which is the
		// TZID itself for every zone zoneNamed returns.
		p.Params.Set(ical.ParamTimezoneID, tzid)
	default:
		p.SetDateTime(t.UTC())
	}
	return p
}

// newEventFile returns the file of a new event with uid and the fields f,
// which has every field but Location and Notes.
func newEventFile(uid string, f eventFields, now time.Time) *ical.Calendar {
	c := ical.NewComponent(ical.CompEvent)
	c.Props.SetText(ical.PropUID, uid)
	setFields(c, f, now)
	file := ical.NewCalendar()
	file.Props.SetText(ical.PropVersion, "2.0")
	file.Props.SetText(ical.PropProductID, productID)
	file.Children = append(file.Children, c)
	return file
}

// newUID returns a random UUID in upper case, as Apple Calendar writes them.
func newUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // Never fails.
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
