package seed

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
)

// Logins are the invented services and logins of UJ-17.S130 to S139.
var Logins = logins.Example

// WriteDemoLogins gives a demo that Reset has just restored the services of logins.WriteExample and an invented login of the first one for every child, so
// the pages show a school that works with them. The reset clears what the visitors entered; without keys (a demo whose reset job has none) the
// demo has the services alone. Nobody's real login ever comes here.
func WriteDemoLogins(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearLogins(ctx, tx); err != nil {
			return err
		}
		// The demo shows the partner school's choice: the log holds changes alone.
		if _, err := tx.Exec(ctx, `INSERT INTO login_settings (log_reads) VALUES (false)`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT s.student_id::text, lower(translate(s.first_name || '.' || s.last_name, 'äöüéèçÄÖÜÉ ', 'aoueecaoue-')) FROM students s
			WHERE EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = s.student_id) ORDER BY s.last_name, s.first_name, s.student_id`)
		if err != nil {
			return err
		}
		children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, User string }])
		if err != nil {
			return err
		}
		all := map[string][]string{}
		for i, c := range children {
			all[c.ID] = []string{c.User, inventedWord(i)}
		}
		x := Logins
		if err := logins.Write(ctx, tx, keys, now, logins.Fixture{Name: x.Account, Address: x.AccountAddress,
			Fields: []logins.FixtureField{{Name: x.UserField}, {Name: x.CoveredField, Secret: true}}, Logins: all}); err != nil {
			return err
		}
		return logins.Write(ctx, tx, keys, now, logins.Fixture{Name: x.Typing, Levels: []string{x.UpperLevel, "Oberstufe"},
			Fields: []logins.FixtureField{{Name: x.UserField}, {Name: x.CoveredField, Secret: true}, {Name: x.PlainField}}})
	})
}

// inventedWord is the nth word of the shape the page makes up.
func inventedWord(n int) string {
	const first, vowels = "BDFGMNRST", "aeio"
	letter := func(i int) string { return string(first[i%len(first)]) + string(vowels[i/3%len(vowels)]) }
	return letter(n) + strings.ToLower(letter(n+4)) + "-" + strings.ToLower(letter(n+7)+letter(n+2)) + "-" + strconv.Itoa(20+n%80)
}

// clearLogins empties what the visitors of a demo entered: the services with every login, the log, and what they narrowed the list to.
func clearLogins(ctx context.Context, tx pgx.Tx) error {
	for _, table := range []string{"login_services", "login_log", "login_list_scopes", "login_settings"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	return nil
}
