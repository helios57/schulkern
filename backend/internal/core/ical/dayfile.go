package ical

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The limits of a calendar file that somebody uploads.
const (
	MaxFile        = 150 << 10 // a message holds 256 KiB, and an import sends the choices too
	MaxFileEntries = 1000
)

// What is wrong with a calendar file; the texts are the codes of the answer (SchoolDatesService.PreviewHolidayFile).
var (
	ErrNoCalendar = errors.New("file")
	ErrFileSize   = errors.New("file_size")
	ErrRepeats    = errors.New("file_repeats")
	ErrEntries    = errors.New("file_entries")
)

// FileDay is an all-day entry of a calendar file: First and Last are days (UTC midnight), both inclusive. Key names it in the file: its UID, with the first
// day where the file gives several entries the same one, or its title and first day without one.
type FileDay struct {
	Key, Title  string
	First, Last time.Time
}

// maxKey is the longest UID that is kept whole.
const maxKey = 255

// ReadDays reads the all-day entries of a calendar file (RFC 5545), in the order of time, each once. skipped counts those that have a time, no title or no
// usable day. The file comes from outside: it is read as text and nothing in it is followed. An entry that repeats itself is refused, because half of it
// would be missing.
func ReadDays(file []byte) (days []FileDay, skipped int, err error) {
	if len(file) > MaxFile {
		return nil, 0, ErrFileSize
	}
	file = bytes.TrimPrefix(file, []byte("\xef\xbb\xbf"))
	// A long line goes on in the next one, also within a letter: the bytes are put together before they are read as text.
	for _, x := range [][2]string{{"\r\n", "\n"}, {"\r", "\n"}, {"\n ", ""}, {"\n\t", ""}} {
		file = bytes.ReplaceAll(file, []byte(x[0]), []byte(x[1]))
	}
	if !utf8.Valid(file) {
		return nil, 0, ErrNoCalendar
	}
	var inside []string // the components the line is in
	calendar, entries := false, 0
	var e map[string]string // the properties of the entry
	for line := range strings.SplitSeq(string(file), "\n") {
		name, value := property(line)
		switch {
		case name == "BEGIN":
			value = strings.ToUpper(strings.TrimSpace(value))
			calendar = calendar || value == "VCALENDAR" && len(inside) == 0
			if inside = append(inside, value); value == "VEVENT" {
				if entries++; entries > MaxFileEntries {
					return nil, 0, ErrEntries
				}
				e = map[string]string{}
			}
		case name == "END":
			if len(inside) == 0 || inside[len(inside)-1] != strings.ToUpper(strings.TrimSpace(value)) {
				return nil, 0, ErrNoCalendar
			}
			if inside = inside[:len(inside)-1]; strings.EqualFold(strings.TrimSpace(value), "VEVENT") {
				if d, ok := fileDay(e); ok {
					days = append(days, d)
				} else if !strings.EqualFold(e["STATUS"], "CANCELLED") {
					skipped++
				}
			}
		case len(inside) == 0 || inside[len(inside)-1] != "VEVENT": // of the calendar, a time zone or an alarm
		case name == "RRULE" || name == "RDATE":
			return nil, 0, ErrRepeats
		default:
			if _, twice := e[name]; !twice {
				e[name] = value
			}
		}
	}
	if !calendar || len(inside) > 0 {
		return nil, 0, ErrNoCalendar
	}
	return once(days), skipped, nil
}

// once names every entry by a key of its own and leaves out what stands there twice.
func once(days []FileDay) []FileDay {
	uses := map[string]int{}
	for _, d := range days {
		uses[d.Key]++
	}
	for i, d := range days {
		if d.Key == "" || uses[d.Key] > 1 {
			days[i].Key = strings.Trim(d.Key+"/"+d.First.Format(time.DateOnly), "/")
		}
		if d.Key == "" {
			days[i].Key += "/" + d.Title
		}
	}
	slices.SortStableFunc(days, func(a, b FileDay) int {
		if c := a.First.Compare(b.First); c != 0 {
			return c
		}
		return strings.Compare(a.Title, b.Title)
	})
	seen := map[string]bool{}
	return slices.DeleteFunc(days, func(d FileDay) bool {
		what := d.Title + "\n" + d.First.Format(time.DateOnly) + d.Last.Format(time.DateOnly)
		again := seen[d.Key] || seen["\n"+what]
		seen[d.Key], seen["\n"+what] = true, true
		return again
	})
}

// property splits a line into its name and its value, without the parameters: "DTSTART;VALUE=DATE:20271011". A colon in quotes belongs to a parameter.
func property(line string) (name, value string) {
	quoted := false
	at := strings.IndexFunc(line, func(r rune) bool {
		if r == '"' {
			quoted = !quoted
		}
		return r == ':' && !quoted
	})
	if at < 0 {
		return "", ""
	}
	name, _, _ = strings.Cut(line[:at], ";")
	return strings.ToUpper(strings.TrimSpace(name)), line[at+1:]
}

func fileDay(e map[string]string) (d FileDay, ok bool) {
	if strings.EqualFold(strings.TrimSpace(e["STATUS"]), "CANCELLED") {
		return d, false
	}
	if d.Title = title(e["SUMMARY"]); d.Title == "" {
		return d, false
	}
	if d.First, ok = wholeDay(e["DTSTART"]); !ok {
		return d, false
	}
	d.Last = d.First
	if end := e["DTEND"]; end != "" { // the day after the last one
		day, ok := wholeDay(end)
		if !ok {
			return d, false
		}
		d.Last = day.AddDate(0, 0, -1)
	} else if long := e["DURATION"]; long != "" {
		n, ok := duration(long)
		if !ok {
			return d, false
		}
		d.Last = d.First.AddDate(0, 0, n-1)
	}
	if d.Last.Before(d.First) { // some programs write the first day again
		d.Last = d.First
	}
	if d.Key = clean(e["UID"]); utf8.RuneCountInString(d.Key) > maxKey {
		d.Key = string([]rune(d.Key)[:maxKey])
	}
	return d, true
}

func wholeDay(value string) (time.Time, bool) {
	t, err := time.Parse("20060102", strings.TrimSpace(value))
	return t, err == nil && t.Year() >= 1900
}

// duration reads "P5D" or "P2W" as days.
func duration(value string) (int, bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) < 3 || value[0] != 'P' {
		return 0, false
	}
	n, err := strconv.Atoi(value[1 : len(value)-1])
	if err != nil || n < 1 || n > 366 {
		return 0, false
	}
	switch value[len(value)-1] {
	case 'D':
		return n, true
	case 'W':
		return 7 * n, true
	}
	return 0, false
}

// maxFileTitle is the longest title of a date (dates.MaxTitle).
const maxFileTitle = 100

// title is the text of a summary on one line.
func title(value string) string {
	text := clean(strings.NewReplacer(`\\`, `\`, `\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";").Replace(value))
	if r := []rune(text); len(r) > maxFileTitle {
		text = strings.TrimSpace(string(r[:maxFileTitle-1])) + "…"
	}
	return text
}

// clean leaves out what cannot be seen and joins the words with single spaces.
func clean(value string) string {
	return strings.Join(strings.FieldsFunc(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value), unicode.IsSpace), " ")
}
