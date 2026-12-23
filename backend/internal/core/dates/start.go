package dates

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// StartKind is a kind of the list a new school begins with (migration 0398).
type StartKind struct {
	Name, Description string
	DayOff            bool
}

// StartKinds is that list, in its order.
var StartKinds = []StartKind{
	{"Schulanfang", "Der erste Tag, zum Beispiel mit der Begrüssung der neuen Kinder.", false},
	{"Elternabend", "Abend für die Eltern, mit oder ohne Thema.", false},
	{"Elterngespräche", "Ein Tag mit Gesprächen; für jeden Tag ein eigener Termin.", false},
	{"Weiterbildung für Eltern", "Vortrag oder Kurs für die Eltern.", false},
	{"Aufführung", "Theater, Konzert oder Ausstellung der Kinder.", false},
	{"Abschlussfest", "Das Fest am Ende des Schuljahres.", false},
	{"Landschulwoche/Lager", "Mehrere Tage auswärts.", false},
	{"Ferien", "Mehrere Tage ohne Schule für alle.", true},
	{"schulfreier Tag", "Einzelne Tage ohne Schule für alle.", true},
	{"Spezialdatum", "Alles, was sonst noch wichtig ist.", false},
}

// ResetKinds takes the kinds back to that list; no date may name one any more (the reset of a demo).
func ResetKinds(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `DELETE FROM date_kinds`); err != nil {
		return err
	}
	for i, k := range StartKinds {
		if _, err := tx.Exec(ctx, `INSERT INTO date_kinds (position, name, description, day_off) VALUES ($1, $2, $3, $4)`, i+1, k.Name, k.Description, k.DayOff); err != nil {
			return err
		}
	}
	return nil
}
