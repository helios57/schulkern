package ical

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func dayFile(lines ...string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VCALENDAR\r\n")
}

func dayEntry(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT"
}

func TestReadDays(t *testing.T) {
	long := strings.Repeat("ä", 120)
	for _, c := range []struct {
		name, file, want string
		skipped          int
		err              error
	}{
		{name: "the end is the day after the last one", file: string(dayFile(dayEntry("UID:a", "DTSTART;VALUE=DATE:20271011", "DTEND;VALUE=DATE:20271023", "SUMMARY;LANGUAGE=de:Herbstferien"))),
			want: "a|Herbstferien|2027-10-11|2027-10-22"},
		{name: "one day without an end, or with the same end", file: string(dayFile(dayEntry("UID:b", "DTSTART:20280501", "DTEND:20280501", "SUMMARY:Brücke"), dayEntry("UID:a", "DTSTART;VALUE=DATE:20271101", "SUMMARY:Allerheiligen"))),
			want: "a|Allerheiligen|2027-11-01|2027-11-01 b|Brücke|2028-05-01|2028-05-01"},
		{name: "a duration", file: string(dayFile(dayEntry("UID:a", "DTSTART:20280501", "DURATION:P2W", "SUMMARY:x"), dayEntry("UID:b", "DTSTART:20280502", "DURATION:P3D", "SUMMARY:x"))),
			want: "a|x|2028-05-01|2028-05-14 b|x|2028-05-02|2028-05-04"},
		{name: "folded, escaped, with control characters, line ends of Unix and a byte order mark",
			file: "\xef\xbb\xbfBEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a\nDTSTART;X=\"a:b\":20280501\nSUMMARY:Ferien\\, lang\n  und\\nschön\x07\\; ja\nEND:VEVENT\nEND:VCALENDAR", want: "a|Ferien, lang und schön ; ja|2028-05-01|2028-05-01"},
		{name: "a line that goes on within a letter", file: "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a\nDTSTART:20280501\nSUMMARY:Fr\xc3\r\n \xbchlingsferien\nEND:VEVENT\nEND:VCALENDAR", want: "a|Frühlingsferien|2028-05-01|2028-05-01"},
		{name: "a time zone repeats itself, and an alarm has a title", file: string(dayFile("BEGIN:VTIMEZONE", "BEGIN:STANDARD", "DTSTART:19701025T030000", "RRULE:FREQ=YEARLY", "END:STANDARD", "END:VTIMEZONE",
			dayEntry("UID:a", "DTSTART:20280501", "BEGIN:VALARM", "SUMMARY:Alarm", "END:VALARM", "SUMMARY:x"))), want: "a|x|2028-05-01|2028-05-01"},
		{name: "a time, no title, no day, a bad end, a bad duration", skipped: 7, file: string(dayFile(dayEntry("UID:a", "DTSTART:20280501T080000Z", "SUMMARY:x"), dayEntry("UID:b", "DTSTART:20280501"), dayEntry("UID:c", "SUMMARY:x"),
			dayEntry("UID:d", "DTSTART:20280501", "DTEND:x", "SUMMARY:x"), dayEntry("UID:e", "DTSTART:20280501", "DURATION:PT5H", "SUMMARY:x"), dayEntry("UID:f", "DTSTART:20280501", "DURATION:P3M", "SUMMARY:x"), dayEntry("UID:g", "DTSTART:20280501", "DURATION:5", "SUMMARY:x")))},
		{name: "what is cancelled is not there", file: string(dayFile(dayEntry("UID:a", "STATUS:CANCELLED", "DTSTART:20280501", "SUMMARY:x")))},
		{name: "without a UID, with the same one, and twice the same", file: string(dayFile(dayEntry("DTSTART:20280501", "SUMMARY:ohne"), dayEntry("UID:a", "DTSTART:20280502", "SUMMARY:x"), dayEntry("UID:a", "DTSTART:20280503", "SUMMARY:y"), dayEntry("UID:z", "DTSTART:20280503", "SUMMARY:y"))),
			want: "2028-05-01/ohne|ohne|2028-05-01|2028-05-01 a/2028-05-02|x|2028-05-02|2028-05-02 a/2028-05-03|y|2028-05-03|2028-05-03"},
		{name: "a long title and a long UID", file: string(dayFile(dayEntry("UID:"+strings.Repeat("u", 300), "DTSTART:20280501", "SUMMARY:"+long))),
			want: strings.Repeat("u", 255) + "|" + strings.Repeat("ä", 99) + "…|2028-05-01|2028-05-01"},
		{name: "it repeats itself", file: string(dayFile(dayEntry("UID:a", "DTSTART:20280501", "RRULE:FREQ=YEARLY", "SUMMARY:x"))), err: ErrRepeats},
		{name: "no calendar", file: "%PDF-1.7\n", err: ErrNoCalendar},
		{name: "nothing", file: "", err: ErrNoCalendar},
		{name: "cut off", file: "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:a", err: ErrNoCalendar},
		{name: "crossed", file: "BEGIN:VCALENDAR\nBEGIN:VEVENT\nEND:VCALENDAR\nEND:VEVENT", err: ErrNoCalendar},
		{name: "no text", file: "BEGIN:VCALENDAR\n\xff\nEND:VCALENDAR", err: ErrNoCalendar},
		{name: "too long", file: strings.Repeat("x", MaxFile+1), err: ErrFileSize},
		{name: "too many", file: string(dayFile(strings.Repeat("BEGIN:VEVENT\r\nEND:VEVENT\r\n", MaxFileEntries+1))), err: ErrEntries},
	} {
		days, skipped, err := ReadDays([]byte(c.file))
		var got []string
		for _, d := range days {
			got = append(got, d.Key+"|"+d.Title+"|"+d.First.Format(time.DateOnly)+"|"+d.Last.Format(time.DateOnly))
		}
		if text := strings.Join(got, " "); text != c.want || skipped != c.skipped || !errors.Is(err, c.err) {
			t.Errorf("%s: %q, %d skipped, %v; want %q, %d, %v", c.name, text, skipped, err, c.want, c.skipped, c.err)
		}
	}
}
