-- Adds an event to Calendar.app and prints the calendar's name and the
-- event's UID on two lines.
--
-- Arguments: year, month, day and seconds since midnight for the start and
-- for the end, then the calendar name (empty for the first writable one) and
-- the title.

on makeDate(y, m, d, secs)
	set t to current date
	-- Set the day first, so that changing the month can't overflow it.
	set day of t to 1
	set year of t to y as integer
	set month of t to m as integer
	set day of t to d as integer
	set time of t to secs as integer
	return t
end makeDate

on run argv
	set startDate to makeDate(item 1 of argv, item 2 of argv, item 3 of argv, item 4 of argv)
	set endDate to makeDate(item 5 of argv, item 6 of argv, item 7 of argv, item 8 of argv)
	set calendarName to item 9 of argv
	set theTitle to item 10 of argv
	tell application "Calendar"
		if calendarName is "" then
			set theCalendar to first calendar whose writable is true
		else
			set theCalendar to calendar calendarName
		end if
		set theEvent to make new event at end of events of theCalendar with properties {summary:theTitle, start date:startDate, end date:endDate}
		return (name of theCalendar) & linefeed & (uid of theEvent)
	end tell
end run
