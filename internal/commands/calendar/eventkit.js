// Runs one calendar operation through EventKit. ax runs this file with
// `osascript -l JavaScript` and passes the request as one JSON argument,
// such as {"op":"list","from":1764111600,"to":1764198000}. Times are Unix
// seconds. The script prints the result as JSON, or throws an Error whose
// message ax shows.

ObjC.import("EventKit");

const ENTITY_EVENT = 0; // EKEntityTypeEvent
const FULL_ACCESS = 3; // EKAuthorizationStatusFullAccess
const SPAN = { this: 0, future: 1 }; // EKSpanThisEvent, EKSpanFutureEvents
// How far from an occurrence's original start to look for it. A moved
// occurrence further away than this can't be found by its id.
const OCCURRENCE_WINDOW = 7 * 24 * 3600;

function run(argv) {
	const req = JSON.parse(argv[0]);
	const op = ops[req.op];
	if (!op) throw new Error(`unknown op ${req.op}`);
	return JSON.stringify(op(openStore(), req));
}

const ops = {
	calendars(store) {
		const defaultCalendar = store.defaultCalendarForNewEvents;
		const defaultId = defaultCalendar.isNil() ? "" : text(defaultCalendar.calendarIdentifier);
		return calendars(store).map((c) => ({
			name: text(c.title),
			account: text(c.source.title),
			writable: c.allowsContentModifications,
			default: text(c.calendarIdentifier) === defaultId,
		}));
	},

	list(store, req) {
		const cals = req.calendar
			? $([calendarNamed(store, req.calendar)])
			: store.calendarsForEntityType(ENTITY_EVENT);
		const pred = store.predicateForEventsWithStartDateEndDateCalendars(date(req.from), date(req.to), cals);
		return ObjC.unwrap(store.eventsMatchingPredicate(pred)).map(eventJSON);
	},

	get(store, req) {
		return eventJSON(findEvent(store, req));
	},

	add(store, req) {
		const ev = $.EKEvent.eventWithEventStore(store);
		ev.calendar = req.calendar ? calendarNamed(store, req.calendar) : store.defaultCalendarForNewEvents;
		if (ev.calendar.isNil()) throw new Error("there is no default calendar; pass --calendar");
		if (!ev.calendar.allowsContentModifications) {
			throw new Error(`the calendar ${JSON.stringify(text(ev.calendar.title))} is read-only`);
		}
		setFields(ev, req);
		save(store, ev, SPAN.this);
		return eventJSON(ev);
	},

	update(store, req) {
		const ev = findWritableEvent(store, req);
		setFields(ev, req);
		save(store, ev, SPAN[req.span]);
		return eventJSON(ev);
	},

	delete(store, req) {
		const ev = findWritableEvent(store, req);
		const deleted = eventJSON(ev);
		const err = Ref();
		if (!store.removeEventSpanCommitError(ev, SPAN[req.span], true, err)) {
			throw new Error(`deleting the event: ${text(err[0].localizedDescription)}`);
		}
		return deleted;
	},
};

// openStore returns an event store with full access to the calendars. The
// first time, macOS asks the human to allow it.
function openStore() {
	// The status comes back as an object, so Number makes it comparable.
	const status = Number($.EKEventStore.authorizationStatusForEntityType(ENTITY_EVENT));
	if (status === NOT_DETERMINED) {
		requestAccess();
	} else if (status !== FULL_ACCESS) {
		throw new Error(NO_ACCESS);
	}
	return $.EKEventStore.alloc.init;
}

const NOT_DETERMINED = 0; // EKAuthorizationStatusNotDetermined
const NO_ACCESS =
	"no full access to calendars. Allow it in System Settings, Privacy & Security, Calendars";
// How long to wait for the human to answer macOS's access prompt.
const ACCESS_PROMPT_TIMEOUT_MS = 5 * 60 * 1000;

function requestAccess() {
	let answered = false;
	let granted = false;
	$.EKEventStore.alloc.init.requestFullAccessToEventsWithCompletion((ok) => {
		granted = ok;
		answered = true;
	});
	const deadline = Date.now() + ACCESS_PROMPT_TIMEOUT_MS;
	while (!answered && Date.now() < deadline) {
		$.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(0.1));
	}
	if (!answered) throw new Error("macOS's prompt for access to calendars got no answer");
	if (!granted) throw new Error(NO_ACCESS);
}

function calendars(store) {
	return ObjC.unwrap(store.calendarsForEntityType(ENTITY_EVENT));
}

function calendarNamed(store, name) {
	const matches = calendars(store).filter((c) => text(c.title) === name);
	if (matches.length === 0) throw new Error(`no calendar named ${JSON.stringify(name)}`);
	if (matches.length > 1) {
		const accounts = matches.map((c) => text(c.source.title)).join(", ");
		throw new Error(`more than one calendar is named ${JSON.stringify(name)}, in ${accounts}`);
	}
	return matches[0];
}

// findEvent finds the event req.identifier names. For one occurrence of a
// repeating event, req.occurrence is the occurrence's original start.
function findEvent(store, req) {
	if (req.occurrence == null) {
		const ev = store.eventWithIdentifier(req.identifier);
		if (ev.isNil()) throw new Error(`no event with id ${req.identifier}`);
		return ev;
	}
	const pred = store.predicateForEventsWithStartDateEndDateCalendars(
		date(req.occurrence - OCCURRENCE_WINDOW),
		date(req.occurrence + OCCURRENCE_WINDOW),
		store.calendarsForEntityType(ENTITY_EVENT),
	);
	const ev = ObjC.unwrap(store.eventsMatchingPredicate(pred)).find(
		(e) => text(e.eventIdentifier) === req.identifier && seconds(e.occurrenceDate) === req.occurrence,
	);
	if (!ev) throw new Error(`no occurrence of event ${req.identifier} at ${req.occurrence}`);
	return ev;
}

// findWritableEvent is findEvent for an event in a calendar that can change.
// Changing an event in a read-only calendar crashes osascript.
function findWritableEvent(store, req) {
	const ev = findEvent(store, req);
	if (!ev.calendar.allowsContentModifications) {
		throw new Error(`the calendar ${JSON.stringify(text(ev.calendar.title))} is read-only`);
	}
	return ev;
}

// setFields sets the fields req has. A missing field stays as it is.
function setFields(ev, req) {
	if (req.title != null) ev.title = $(req.title);
	if (req.start != null) ev.startDate = date(req.start);
	if (req.end != null) ev.endDate = date(req.end);
	if (req.location != null) ev.location = $(req.location);
	if (req.notes != null) ev.notes = $(req.notes);
}

function save(store, ev, span) {
	const err = Ref();
	if (!store.saveEventSpanCommitError(ev, span, true, err)) {
		throw new Error(`saving the event: ${text(err[0].localizedDescription)}`);
	}
}

function eventJSON(ev) {
	const recurring = ev.hasRecurrenceRules;
	return {
		identifier: text(ev.eventIdentifier),
		occurrence: recurring ? seconds(ev.occurrenceDate) : null,
		title: text(ev.title),
		calendar: text(ev.calendar.title),
		start: seconds(ev.startDate),
		end: seconds(ev.endDate),
		all_day: ev.allDay,
		recurring,
		location: text(ev.location),
		notes: text(ev.notes),
	};
}

function date(unixSeconds) {
	return $.NSDate.dateWithTimeIntervalSince1970(unixSeconds);
}

function seconds(nsdate) {
	return Math.round(nsdate.timeIntervalSince1970);
}

// text unwraps an NSString, and returns "" for nil.
function text(s) {
	return ObjC.unwrap(s) ?? "";
}

