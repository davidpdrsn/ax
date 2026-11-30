package calendar

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"
)

// icloudURL is where iCloud's CalDAV server starts. It sends each account
// on to the server that holds its calendars.
const icloudURL = "https://caldav.icloud.com/"

// account is the Account of every calendar.
const account = "iCloud"

// occurrenceWindow is how far from an occurrence's original start to look
// for it. A moved occurrence further away than this can't be found by its
// id.
const occurrenceWindow = 7 * 24 * time.Hour

// credentials are an Apple ID and an app-specific password for it.
type credentials struct {
	Username    string `json:"username"`
	AppPassword string `json:"app_password"`
}

func credentialsPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "ax", "icloud.json"), nil
}

func readCredentials() (credentials, error) {
	p, err := credentialsPath()
	if err != nil {
		return credentials{}, err
	}
	howTo := fmt.Sprintf(`%s holds {"username": "<Apple ID>", "app_password": "<app-specific password>"}. `+
		"Make the password at account.apple.com, Sign-In and Security, App-Specific Passwords", p)
	data, err := os.ReadFile(p)
	if err != nil {
		return credentials{}, fmt.Errorf("reading the iCloud credentials: %w. %s", err, howTo)
	}
	var c credentials
	if err := json.Unmarshal(data, &c); err != nil {
		return credentials{}, fmt.Errorf("reading %s: %w. %s", p, err, howTo)
	}
	if c.Username == "" || c.AppPassword == "" {
		return credentials{}, fmt.Errorf("%s has no username or app_password. %s", p, howTo)
	}
	return c, nil
}

// store reads and changes the calendars of an iCloud account over CalDAV.
type store struct {
	http   webdav.HTTPClient
	client *caldav.Client
	// server is the URL of the server with the account's calendars, without
	// a path.
	server string
	// home is the path of the folder with the account's calendars. It ends
	// in "/". Event ids are paths in it.
	home string
}

// collection is a calendar and the path of its folder.
type collection struct {
	Calendar
	path string
}

func openStore(ctx context.Context) (*store, error) {
	creds, err := readCredentials()
	if err != nil {
		return nil, err
	}
	hc := webdav.HTTPClientWithBasicAuth(&http.Client{Timeout: 30 * time.Second}, creds.Username, creds.AppPassword)
	start, err := caldav.NewClient(hc, icloudURL)
	if err != nil {
		return nil, err
	}
	principal, err := start.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return nil, fmt.Errorf("signing in to iCloud as %s: %w", creds.Username, err)
	}
	home, err := start.FindCalendarHomeSet(ctx, principal)
	if err != nil {
		return nil, fmt.Errorf("finding the iCloud calendars: %w", err)
	}
	homeURL, err := url.Parse(icloudURL)
	if err != nil {
		return nil, err
	}
	if homeURL, err = homeURL.Parse(home); err != nil {
		return nil, fmt.Errorf("reading the address of the iCloud calendars, %q: %w", home, err)
	}
	server := homeURL.Scheme + "://" + homeURL.Host
	client, err := caldav.NewClient(hc, server)
	if err != nil {
		return nil, err
	}
	return &store{http: hc, client: client, server: server, home: homeURL.Path}, nil
}

// collections returns the calendars that hold events. Default is false on
// all of them; calendars sets it.
func (s *store) collections(ctx context.Context) ([]collection, error) {
	cals, err := s.client.FindCalendars(ctx, s.home)
	if err != nil {
		return nil, fmt.Errorf("listing the calendars: %w", err)
	}
	var cols []collection
	for _, c := range cals {
		if len(c.SupportedComponentSet) > 0 && !slices.Contains(c.SupportedComponentSet, ical.CompEvent) {
			continue
		}
		cols = append(cols, collection{
			Calendar: Calendar{Name: c.Name, Account: account, Writable: !c.ReadOnly},
			path:     c.Path,
		})
	}
	return cols, nil
}

func (s *store) calendars(ctx context.Context) ([]Calendar, error) {
	cols, err := s.collections(ctx)
	if err != nil {
		return nil, err
	}
	def, err := s.defaultPath(ctx)
	if err != nil {
		return nil, err
	}
	cals := make([]Calendar, len(cols))
	for i, c := range cols {
		cals[i] = c.Calendar
		cals[i].Default = c.path == def
	}
	return cals, nil
}

// defaultPath returns the path of the calendar that new events go in. CalDAV
// scheduling (RFC 6638) puts it on the account's inbox.
func (s *store) defaultPath(ctx context.Context) (string, error) {
	principal, err := s.client.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return "", err
	}
	inbox, err := s.propfindHref(ctx, principal, "schedule-inbox-URL")
	if err != nil {
		return "", fmt.Errorf("finding the default calendar: %w", err)
	}
	def, err := s.propfindHref(ctx, inbox, "schedule-default-calendar-URL")
	if err != nil {
		return "", fmt.Errorf("finding the default calendar: %w", err)
	}
	return def, nil
}

// propfindHref returns the path in the CalDAV property name of the resource
// at p. go-webdav has no call for these properties.
func (s *store) propfindHref(ctx context.Context, p, name string) (string, error) {
	body := `<?xml version="1.0" encoding="utf-8"?>` +
		`<d:propfind xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><c:` + name + `/></d:prop></d:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", s.server+p, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Depth", "0")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMultiStatus {
		return "", fmt.Errorf("asking for %s: %s", name, resp.Status)
	}
	value, err := elementText(resp.Body, name)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("reading %s %q: %w", name, value, err)
	}
	return u.Path, nil
}

// elementText returns the text in the first element called name, with the
// text of the elements in it. A server can write an href with or without a
// DAV:href element around it.
func elementText(r io.Reader, name string) (string, error) {
	dec := xml.NewDecoder(r)
	inside := false
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("the server didn't send %s", name)
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			inside = inside || t.Name.Local == name
		case xml.CharData:
			if inside {
				text.Write(t)
			}
		case xml.EndElement:
			if inside && t.Name.Local == name {
				return strings.TrimSpace(text.String()), nil
			}
		}
	}
}

func named(cols []collection, name string) (collection, error) {
	var matches []collection
	for _, c := range cols {
		if c.Name == name {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 0:
		return collection{}, fmt.Errorf("no calendar named %q", name)
	case 1:
		return matches[0], nil
	default:
		return collection{}, fmt.Errorf("more than one calendar is named %q", name)
	}
}

// collectionAt returns the calendar with the folder at p.
func collectionAt(cols []collection, p string) (collection, error) {
	for _, c := range cols {
		if c.path == p {
			return c, nil
		}
	}
	return collection{}, fmt.Errorf("no calendar at %s", p)
}

// writable returns the calendar called name, or the default calendar for
// "", and fails if it's read-only.
func (s *store) writable(ctx context.Context, cols []collection, name string) (collection, error) {
	var c collection
	var err error
	if name != "" {
		c, err = named(cols, name)
	} else {
		var def string
		if def, err = s.defaultPath(ctx); err == nil {
			c, err = collectionAt(cols, def)
		}
	}
	if err != nil {
		return collection{}, err
	}
	if !c.Writable {
		return collection{}, fmt.Errorf("the calendar %q is read-only", c.Name)
	}
	return c, nil
}

// fullPath returns the path on the server of the event id names.
func (s *store) fullPath(id EventID) string { return s.home + id.Path }

// idPath returns the id path of the event file at p on the server.
func (s *store) idPath(p string) string { return strings.TrimPrefix(p, s.home) }

// expandQuery asks for the events from from to to, with each occurrence of a
// repeating event on its own. It asks for whole files: iCloud sends empty
// ones to a request that names the components it wants.
func expandQuery(from, to time.Time) *caldav.CalendarQuery {
	return &caldav.CalendarQuery{
		CompRequest: caldav.CalendarCompRequest{
			Expand: &caldav.CalendarExpandRequest{Start: from, End: to},
		},
		CompFilter: caldav.CompFilter{
			Name:  ical.CompCalendar,
			Comps: []caldav.CompFilter{{Name: ical.CompEvent, Start: from, End: to}},
		},
	}
}

// query returns the events in c from from to to.
func (s *store) query(ctx context.Context, c collection, from, to time.Time) ([]Event, error) {
	objs, err := s.client.QueryCalendar(ctx, c.path, expandQuery(from, to))
	if err != nil {
		return nil, fmt.Errorf("listing the events in %s: %w", c.Name, err)
	}
	var events []Event
	for _, obj := range objs {
		for _, comp := range obj.Data.Children {
			if comp.Name != ical.CompEvent {
				continue
			}
			ev, err := eventOf(comp, s.idPath(obj.Path), c.Name)
			if err != nil {
				return nil, err
			}
			events = append(events, ev)
		}
	}
	return events, nil
}

func (s *store) list(ctx context.Context, from, to time.Time, calendar string) ([]Event, error) {
	cols, err := s.collections(ctx)
	if err != nil {
		return nil, err
	}
	if calendar != "" {
		c, err := named(cols, calendar)
		if err != nil {
			return nil, err
		}
		cols = []collection{c}
	}
	var events []Event
	for _, c := range cols {
		evs, err := s.query(ctx, c, from, to)
		if err != nil {
			return nil, err
		}
		events = append(events, evs...)
	}
	return events, nil
}

func (s *store) get(ctx context.Context, id EventID) (Event, error) {
	f, err := s.open(ctx, id)
	if err != nil {
		return Event{}, err
	}
	return s.occurrence(ctx, f, id)
}

// eventFile is the file of an event, as the server has it.
type eventFile struct {
	calendar collection
	obj      *caldav.CalendarObject
	master   *ical.Component
}

func (s *store) open(ctx context.Context, id EventID) (eventFile, error) {
	cols, err := s.collections(ctx)
	if err != nil {
		return eventFile{}, err
	}
	p := s.fullPath(id)
	c, err := collectionAt(cols, path.Dir(p)+"/")
	if err != nil {
		return eventFile{}, fmt.Errorf("no event with id %s: %w", id.Path, err)
	}
	obj, err := s.client.GetCalendarObject(ctx, p)
	if err != nil {
		return eventFile{}, fmt.Errorf("no event with id %s: %w", id.Path, err)
	}
	m, err := master(obj.Data)
	if err != nil {
		return eventFile{}, fmt.Errorf("reading event %s: %w", id.Path, err)
	}
	return eventFile{calendar: c, obj: obj, master: m}, nil
}

// occurrence returns the event or occurrence id names in f. An id without an
// occurrence names a repeating event's first occurrence.
func (s *store) occurrence(ctx context.Context, f eventFile, id EventID) (Event, error) {
	if id.Occurrence.IsZero() {
		return eventOf(f.master, id.Path, f.calendar.Name)
	}
	if !repeats(f.master) {
		return Event{}, fmt.Errorf("event %s doesn't repeat", id.Path)
	}
	// Only the server knows the occurrences of a rule, so ask it for the
	// events around the occurrence and pick it out.
	events, err := s.query(ctx, f.calendar, id.Occurrence.Add(-occurrenceWindow), id.Occurrence.Add(occurrenceWindow))
	if err != nil {
		return Event{}, err
	}
	for _, ev := range events {
		if ev.ID.Path == id.Path && ev.ID.Occurrence.Equal(id.Occurrence) {
			return ev, nil
		}
	}
	return Event{}, fmt.Errorf("no occurrence of event %s at %d", id.Path, id.Occurrence.Unix())
}

// openWritable is open for an event in a calendar that can change, with
// id's occurrence filled in for a repeating event.
func (s *store) openWritable(ctx context.Context, id EventID) (eventFile, EventID, error) {
	f, err := s.open(ctx, id)
	if err != nil {
		return eventFile{}, id, err
	}
	if !f.calendar.Writable {
		return eventFile{}, id, fmt.Errorf("the calendar %q is read-only", f.calendar.Name)
	}
	if id.Occurrence.IsZero() && repeats(f.master) {
		if id.Occurrence, err = occurrenceOf(f.master); err != nil {
			return eventFile{}, id, err
		}
	}
	return f, id, nil
}

func (s *store) save(ctx context.Context, f eventFile) error {
	_, err := s.client.PutCalendarObject(ctx, f.obj.Path, f.obj.Data, &caldav.PutCalendarObjectOptions{
		IfMatch: webdav.ConditionalMatch(strconv.Quote(f.obj.ETag)),
	})
	if err != nil {
		return fmt.Errorf("saving the event: %w", err)
	}
	return nil
}

func (s *store) add(ctx context.Context, calendar string, fields eventFields) (Event, error) {
	cols, err := s.collections(ctx)
	if err != nil {
		return Event{}, err
	}
	c, err := s.writable(ctx, cols, calendar)
	if err != nil {
		return Event{}, err
	}
	uid := newUID()
	file := newEventFile(uid, fields, time.Now())
	p := c.path + uid + "." + ical.Extension
	_, err = s.client.PutCalendarObject(ctx, p, file, &caldav.PutCalendarObjectOptions{IfNoneMatch: "*"})
	if err != nil {
		return Event{}, fmt.Errorf("saving the event: %w", err)
	}
	return eventOf(file.Children[0], s.idPath(p), c.Name)
}

// update changes the event id names, or only its occurrence for one
// occurrence of a repeating event.
func (s *store) update(ctx context.Context, id EventID, fields eventFields) (Event, error) {
	f, id, err := s.openWritable(ctx, id)
	if err != nil {
		return Event{}, err
	}
	c := f.master
	if !id.Occurrence.IsZero() {
		current, err := s.occurrence(ctx, f, id)
		if err != nil {
			return Event{}, err
		}
		c = override(f.obj.Data, id.Occurrence)
		if c == nil {
			c = newOverride(f.master, id.Occurrence, current.Start, current.End)
			f.obj.Data.Children = append(f.obj.Data.Children, c)
		}
	}
	setFields(c, fields, time.Now())
	if err := s.save(ctx, f); err != nil {
		return Event{}, err
	}
	return eventOf(c, id.Path, f.calendar.Name)
}

// delete deletes the event id names, or only its occurrence for one
// occurrence of a repeating event, and returns what it deleted.
func (s *store) delete(ctx context.Context, id EventID) (Event, error) {
	f, id, err := s.openWritable(ctx, id)
	if err != nil {
		return Event{}, err
	}
	ev, err := s.occurrence(ctx, f, id)
	if err != nil {
		return Event{}, err
	}
	if id.Occurrence.IsZero() {
		err := s.client.RemoveAll(ctx, f.obj.Path, &webdav.RemoveAllOptions{
			IfMatch: webdav.ConditionalMatch(strconv.Quote(f.obj.ETag)),
		})
		if err != nil {
			return Event{}, fmt.Errorf("deleting the event: %w", err)
		}
		return ev, nil
	}
	exclude(f.obj.Data, f.master, id.Occurrence)
	f.master.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	if err := s.save(ctx, f); err != nil {
		return Event{}, err
	}
	return ev, nil
}
