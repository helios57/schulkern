package logins

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/crypto"
)

// ExampleLogin is an invented login of a child: the user name, what is covered, and the user name without special letters.
type ExampleLogin struct{ User, Covered, Plain string }

// Example are the invented services and logins of UJ-17.S130 to S139. No service of the world is meant.
var Example = struct {
	// Account holds for every level, Typing for the upper level alone.
	Account, AccountAddress, Typing, UpperLevel string
	// UserField, CoveredField and PlainField are the names of the fields.
	UserField, CoveredField, PlainField string
	Nora, Jonas, Leo, NoraTyping        ExampleLogin
}{
	Account: "Lernplattform", AccountAddress: "https://lernen.example.ch", Typing: "Tipptrainer", UpperLevel: "Orientierungsschule",
	UserField: "Benutzername", CoveredField: "Passwort", PlainField: "Benutzername ohne Umlaute",
	Nora:       ExampleLogin{User: "nora.keller", Covered: "Bamo-tige-47"},
	Jonas:      ExampleLogin{User: "jonas.flury", Covered: "Rodi-nema-82"},
	Leo:        ExampleLogin{User: "leo.keller", Covered: "Gosa-mibe-35"},
	NoraTyping: ExampleLogin{User: "Nörli08", Covered: "Dena-robi-19", Plain: "Noerli08"},
}

// WriteExample writes the services and the logins of three children into a database that holds the children of the fixtures (internal/seed). Without keys it writes the services alone.
func WriteExample(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time) error {
	x := Example
	student := func(first, last string) (id string, err error) {
		if err = tx.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name LIKE $1 || '%' AND last_name = $2`, first, last).Scan(&id); err != nil {
			err = fmt.Errorf("%s %s: %w", first, last, err)
		}
		return id, err
	}
	nora, err := student("Nora", "Keller")
	if err != nil {
		return err
	}
	jonas, err := student("Jonas", "Flury")
	if err != nil {
		return err
	}
	leo, err := student("Leo", "Keller")
	if err != nil {
		return err
	}
	if err := Write(ctx, tx, keys, now, Fixture{
		Name: x.Account, Address: x.AccountAddress, Fields: []FixtureField{{Name: x.UserField}, {Name: x.CoveredField, Secret: true}},
		Logins: map[string][]string{nora: {x.Nora.User, x.Nora.Covered}, jonas: {x.Jonas.User, x.Jonas.Covered}, leo: {x.Leo.User, x.Leo.Covered}},
	}); err != nil {
		return err
	}
	return Write(ctx, tx, keys, now, Fixture{
		Name: x.Typing, Levels: []string{x.UpperLevel}, Fields: []FixtureField{{Name: x.UserField}, {Name: x.CoveredField, Secret: true}, {Name: x.PlainField}},
		Logins: map[string][]string{nora: {x.NoraTyping.User, x.NoraTyping.Covered, x.NoraTyping.Plain}},
	})
}
