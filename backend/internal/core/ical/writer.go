// Package ical is the calendar of core (slice 2E.2; REQ-CUST-COMM-009, REQ-TECH-SEC-004, ADR-24): the writer of RFC 5545 files, the
// CalendarSource the enabled features fill, the subscription links of the persons and the HTTP route that serves them. It writes its own
// files, without a library (AGENTS.md §4), and knows no feature: what an event is comes from the sources at every fetch.
package ical

import (
	"bytes"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Event is one entry of a calendar: a title, a place and a time of the school's wall clock. It carries no note, warning or name
// of a participant; a source never hands over more than a title, a time and a room.
type Event struct {
	// UID is stable for the same entry on the same day, so a client replaces an event instead of adding a second one.
	UID string
	// Summary is the title.
	Summary string
	// Location is the room, empty for none.
	Location string
	// Start and End are the times of the day; the writer takes them in Europe/Zurich. With AllDay they are the first and the last day (UTC
	// midnight), both included.
	Start, End time.Time
	AllDay     bool
	// Title is the neutral title in the reader's language, for an entry without a Summary of its own.
	Title i18n.Key
	// Kind is what the entry is, for the page (KindMeal …); the file does not hold it.
	Kind string
	// Shared: it is the same entry for every child it is for, so the calendar of a family shows it once.
	Shared bool
}

// maxLine is the longest content line in octets without its line break (RFC 5545 §3.1).
const maxLine = 75

// crlf ends every line of a file.
const crlf = "\r\n"

// timezone is the VTIMEZONE of Europe/Zurich: CET with the change on the last Sunday of October at 03:00 and CEST on the last Sunday
// of March at 02:00, the rules since 1981 (the test compares them with the time zone database).
const timezone = "BEGIN:VTIMEZONE\r\n" +
	"TZID:Europe/Zurich\r\n" +
	"BEGIN:STANDARD\r\n" +
	"DTSTART:19701025T030000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU\r\n" +
	"TZOFFSETFROM:+0200\r\n" +
	"TZOFFSETTO:+0100\r\n" +
	"TZNAME:CET\r\n" +
	"END:STANDARD\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:19700329T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU\r\n" +
	"TZOFFSETFROM:+0100\r\n" +
	"TZOFFSETTO:+0200\r\n" +
	"TZNAME:CEST\r\n" +
	"END:DAYLIGHT\r\n" +
	"END:VTIMEZONE\r\n"

// Write returns the file of a calendar: its name, the events and the instant of writing (DTSTAMP). Lines end with CR LF and are folded
// at 75 octets; the times are Europe/Zurich wall-clock with the TZID of the VTIMEZONE.
func Write(name string, events []Event, stamp time.Time) []byte {
	var b bytes.Buffer
	line := func(s string) {
		fold(&b, s)
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Schulkern//Kalender//DE")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escape(name))
	line("X-WR-TIMEZONE:Europe/Zurich")
	// A client that honours these asks again within the hour.
	line("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	line("X-PUBLISHED-TTL:PT1H")
	b.WriteString(timezone)
	for _, e := range events {
		line("BEGIN:VEVENT")
		line("UID:" + escape(e.UID))
		line("DTSTAMP:" + stamp.UTC().Format("20060102T150405Z"))
		if e.AllDay {
			// The end of a day entry is the day after (RFC 5545 §3.6.1).
			line("DTSTART;VALUE=DATE:" + e.Start.Format("20060102"))
			line("DTEND;VALUE=DATE:" + e.End.AddDate(0, 0, 1).Format("20060102"))
		} else {
			line("DTSTART;TZID=Europe/Zurich:" + e.Start.In(clock.Zurich).Format("20060102T150405"))
			line("DTEND;TZID=Europe/Zurich:" + e.End.In(clock.Zurich).Format("20060102T150405"))
		}
		line("SUMMARY:" + escape(e.Summary))
		if e.Location != "" {
			line("LOCATION:" + escape(e.Location))
		}
		if e.AllDay {
			line("TRANSP:TRANSPARENT") // a day at school does not make her busy
		} else {
			line("TRANSP:OPAQUE")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.Bytes()
}

// escape writes a TEXT value (RFC 5545 §3.3.11): backslash, semicolon and comma are escaped and a line break is `\n`.
func escape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// fold writes a content line, cut so that no line is longer than 75 octets: a cut never splits a UTF-8 character, and each
// continuation line starts with one space (which counts toward its 75 octets).
func fold(b *bytes.Buffer, s string) {
	limit := maxLine
	for len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		b.WriteString(s[:cut])
		b.WriteString(crlf + " ")
		s = s[cut:]
		limit = maxLine - 1
	}
	b.WriteString(s)
	b.WriteString(crlf)
}
