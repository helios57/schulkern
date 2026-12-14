package seed

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// The lists of the school settings (seed v3, slice 1B.2; design/AUTHORING.md §6). The school has no
// site yet: UJ-17.S62 adds the first two. Zimmer 9 is the unused room UJ-17.S50 removes; Atelier is
// the room it adds, and Musik the subject UJ-17.S51 tries to add with the prefix of Mathematik.
var (
	Rooms = []string{"Aula", "Küche", "Labor", "Lernraum", "Werkraum", "Zimmer 2", "Zimmer 3", "Zimmer 4", "Zimmer 5", "Zimmer 9"}

	Subjects = []settings.Subject{
		{Name: "Deutsch", Prefix: "DEU"}, {Name: "Englisch", Prefix: "ENG"}, {Name: "Französisch", Prefix: "FRA"},
		{Name: "Geografie", Prefix: "GEO"}, {Name: "Geschichte", Prefix: "GES"}, {Name: "Gestalten", Prefix: "GST"},
		{Name: "Mathematik", Prefix: "MAT"}, {Name: "Naturlehre", Prefix: "NAT"}, {Name: "Sport", Prefix: "SPO"},
		{Name: "Technik", Prefix: "TEC"}, {Name: "Theater", Prefix: "THE"}, {Name: "Werken", Prefix: "WER"},
	}
)

// CoachingLabel is the label of the fixed block on Wednesday and Friday.
const CoachingLabel = "Coaching"

// Windows is the weekly grid: Monday, Tuesday and Thursday five windows of 60 minutes from 08:30;
// Wednesday and Friday two from 08:45, then the fixed block Coaching 11:00–11:45.
func Windows() []settings.TimeWindow {
	long := [][2]string{{"08:30", "09:30"}, {"09:45", "10:45"}, {"11:00", "12:00"}, {"13:30", "14:30"}, {"14:45", "15:45"}}
	short := [][2]string{{"08:45", "09:45"}, {"10:00", "11:00"}}
	var out []settings.TimeWindow
	for day := 1; day <= settings.Weekdays; day++ {
		times := long
		if day == 3 || day == 5 {
			times = short
		}
		for i, t := range times {
			out = append(out, settings.TimeWindow{Weekday: day, Position: i + 1, Start: t[0], End: t[1], Kind: settings.WindowModule})
		}
		if day == 3 || day == 5 {
			out = append(out, settings.TimeWindow{Weekday: day, Position: len(times) + 1, Start: "11:00", End: "11:45",
				Kind: settings.WindowFixed, Label: CoachingLabel})
		}
	}
	return out
}

// writeLists writes the rooms, subjects and time windows through the settings package.
func writeLists(ctx context.Context, tx pgx.Tx) error {
	rooms := make([]settings.Room, 0, len(Rooms))
	for _, name := range Rooms {
		rooms = append(rooms, settings.Room{Name: name})
	}
	if _, err := settings.SaveRooms(ctx, tx, rooms, settings.Uses{}); err != nil {
		return fmt.Errorf("rooms: %w", err)
	}
	if _, err := settings.SaveSubjects(ctx, tx, Subjects, settings.Uses{}); err != nil {
		return fmt.Errorf("subjects: %w", err)
	}
	if _, _, err := settings.SaveWindows(ctx, tx, "", Windows(), settings.Uses{}); err != nil {
		return fmt.Errorf("time windows: %w", err)
	}
	return nil
}
