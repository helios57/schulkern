package logins

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

const (
	// MaxValue is the longest value of a field.
	MaxValue = 200
	// MaxRows is how many children one save holds.
	MaxRows = 300
)

// GetLoginEntry reads one service for the table in which the logins are entered.
func (s *Service) GetLoginEntry(ctx context.Context, req *loginsv1.GetLoginEntryRequest) (*loginsv1.GetLoginEntryResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetServiceId()) {
		return nil, command.Invalid("service_id")
	}
	out := &loginsv1.GetLoginEntryResponse{}
	if err := s.run.Read(ctx, "reading a service", func(tx pgx.Tx, now time.Time) error {
		x, err := readService(ctx, tx, req.GetServiceId(), "")
		if err != nil {
			return err
		}
		children, err := s.children(ctx, tx, now, p)
		if err != nil {
			return err
		}
		logins, err := readLogins(ctx, tx, x.id, children...)
		if err != nil {
			return err
		}
		for _, c := range children {
			l := logins.of(c.id, x.id)
			if !c.write || (len(l.values) == 0 && !x.holdsFor(c.level)) {
				continue
			}
			out.Rows = append(out.Rows, &loginsv1.LoginEntryRow{StudentId: c.id, RowVersion: l.version, Values: s.values(c.id, x, l)})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// row is one child of a save, checked.
type row struct {
	studentID string
	version   int64
	values    []typed
}

// typed is a value to store; clear empties the field.
type typed struct {
	fieldID, text string
	clear         bool
}

// checkRows reads the children of a save in the order of their IDs, so two saves take their rows in the same order.
func checkRows(list []*loginsv1.NewLogin) (rows []row, ids []string, err error) {
	if len(list) == 0 || len(list) > MaxRows {
		return nil, nil, command.Invalid("rows")
	}
	for _, in := range list {
		id, err := uuid.Parse(in.GetStudentId())
		if err != nil {
			return nil, nil, command.Invalid("student_id")
		}
		r := row{studentID: id.String(), version: in.GetRowVersion()}
		for _, v := range in.GetValues() {
			fieldID, err := uuid.Parse(v.GetFieldId())
			x := typed{fieldID.String(), strings.TrimSpace(v.GetText()), v.GetClear()}
			switch {
			case err != nil || slices.ContainsFunc(r.values, func(o typed) bool { return o.fieldID == x.fieldID }):
				return nil, nil, command.Invalid("field_id")
			case utf8.RuneCountInString(x.text) > MaxValue || (x.clear && x.text != ""):
				return nil, nil, command.Invalid("value")
			case !pdf.Printable(x.text):
				return nil, nil, command.Invalid("characters")
			}
			r.values = append(r.values, x)
		}
		if slices.Contains(ids, r.studentID) {
			return nil, nil, command.Invalid("rows")
		}
		rows, ids = append(rows, r), append(ids, r.studentID)
	}
	slices.SortFunc(rows, func(a, b row) int { return strings.Compare(a.studentID, b.studentID) })
	return rows, ids, nil
}

// SaveLogins saves the logins of one service, for all children of the request or for none.
func (s *Service) SaveLogins(ctx context.Context, req *loginsv1.SaveLoginsRequest) (*loginsv1.SaveLoginsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetServiceId()) {
		return nil, command.Invalid("service_id")
	}
	rows, ids, err := checkRows(req.GetRows())
	if err != nil {
		return nil, err
	}
	writable := func(tx pgx.Tx, now time.Time) (map[string]child, error) {
		children, err := s.children(ctx, tx, now, p, ids...)
		if err != nil {
			return nil, err
		}
		out := map[string]child{}
		for _, c := range children {
			if c.write {
				out[c.id] = c
			}
		}
		if len(out) != len(ids) {
			return nil, errDenied
		}
		return out, nil
	}
	out := &loginsv1.SaveLoginsResponse{}
	// A repeated call of somebody who lost the right meanwhile is refused too.
	recall := command.Recall{Again: func(tx pgx.Tx, now time.Time) error {
		_, err := writable(tx, now)
		return err
	}}
	if err := s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "SaveLogins", out, recall, func(tx pgx.Tx, now time.Time) error {
		children, err := writable(tx, now)
		if err != nil {
			return err
		}
		// Held, so its fields and levels stay what they are until the save is over.
		x, err := readService(ctx, tx, req.GetServiceId(), " FOR SHARE OF s")
		if err != nil {
			return err
		}
		if x.secrets(rows) {
			if err := confirmed(ctx, tx, p, now); err != nil {
				return err
			}
		}
		for _, r := range rows {
			version, err := s.save(ctx, tx, now, p, x, children[r.studentID], r)
			if err != nil {
				return err
			}
			out.Rows = append(out.Rows, &loginsv1.SavedLogin{StudentId: r.studentID, RowVersion: version})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// change is a value to write; without sealed the field is emptied. same is a secret value that is stored already.
type change struct {
	fieldID string
	sealed  []byte
	same    bool
}

// secrets reports whether the save writes a covered field of the service.
func (x service) secrets(rows []row) bool {
	return slices.ContainsFunc(rows, func(r row) bool {
		return slices.ContainsFunc(r.values, func(v typed) bool {
			return (v.text != "" || v.clear) && slices.ContainsFunc(x.fields, func(f field) bool { return f.id == v.fieldID && f.secret })
		})
	})
}

// changes are the typed values to write. An open value that is stored already is no change; a secret one is written like any other, so that nothing
// tells somebody who guesses a password that she guessed right.
func (s *Service) changes(studentID string, x service, before map[string][]byte, values []typed) ([]change, error) {
	var out []change
	for _, v := range values {
		at := slices.IndexFunc(x.fields, func(f field) bool { return f.id == v.fieldID })
		if at < 0 {
			return nil, command.Stale() // the school admin removed the field meanwhile
		}
		held, same := before[v.fieldID], false
		if v.clear && held != nil {
			out = append(out, change{fieldID: v.fieldID})
		}
		if v.text == "" {
			continue
		}
		if held != nil {
			plain, err := s.keys.Open(held, aad(studentID, x.id, v.fieldID))
			if same = err == nil && string(plain) == v.text; same && !x.fields[at].secret {
				continue
			}
		}
		value, err := s.keys.Seal([]byte(v.text), aad(studentID, x.id, v.fieldID))
		if err != nil {
			return nil, err
		}
		out = append(out, change{v.fieldID, value, same})
	}
	return out, nil
}

// save writes the login of one child and returns its version. When nothing changes, nothing is written, noted or told.
func (s *Service) save(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x service, c child, r row) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM student_logins WHERE student_id = $1::uuid AND service_id = $2::uuid FOR UPDATE`, c.id, x.id).Scan(&version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("logins: reading a login: %w", err)
	}
	if version != r.version {
		return 0, command.Stale()
	}
	logins, err := readLogins(ctx, tx, x.id, c)
	if err != nil {
		return 0, err
	}
	before := logins.of(c.id, x.id).values
	if len(before) == 0 && !x.holdsFor(c.level) {
		return 0, command.Stale() // the levels of the service or of the child changed meanwhile
	}
	list, err := s.changes(c.id, x, before, r.values)
	if err != nil || len(list) == 0 {
		return version, err
	}
	if version == 0 {
		tag, err := tx.Exec(ctx, `INSERT INTO student_logins (student_id, service_id, updated_at) VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT DO NOTHING`, c.id, x.id, now)
		if err != nil {
			return 0, fmt.Errorf("logins: saving a login: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return 0, command.Stale() // somebody else entered the first one at the same moment
		}
	} else if _, err := tx.Exec(ctx, `UPDATE student_logins SET row_version = row_version + 1, updated_at = $3 WHERE student_id = $1::uuid AND service_id = $2::uuid`,
		c.id, x.id, now); err != nil {
		return 0, fmt.Errorf("logins: saving a login: %w", err)
	}
	for _, v := range list {
		if v.sealed == nil {
			_, err = tx.Exec(ctx, `DELETE FROM student_login_values WHERE student_id = $1::uuid AND field_id = $2::uuid`, c.id, v.fieldID)
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO student_login_values (student_id, service_id, field_id, value_sealed) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
				ON CONFLICT (student_id, field_id) DO UPDATE SET value_sealed = EXCLUDED.value_sealed`, c.id, x.id, v.fieldID, v.sealed)
		}
		if err != nil {
			return 0, fmt.Errorf("logins: saving a value: %w", err)
		}
	}
	version++
	if err := note(ctx, tx, now, p, actionChanged, c, x.name); err != nil {
		return 0, err
	}
	family, err := familyOf(ctx, tx, command.Today(now), c.id)
	if err != nil {
		return 0, err
	}
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	for _, id := range family {
		scopes = append(scopes, events.UserScope(id))
	}
	what := &loginsv1.LoginsChanged{StudentId: c.id, ServiceId: x.id}
	for _, v := range list {
		what.FieldIds = append(what.FieldIds, v.fieldID)
	}
	if err := changed(ctx, tx, now, what, c.id, version, scopes...); err != nil {
		return 0, err
	}
	// A first entry tells nobody: the school hands out the slip. Neither does a password that stays what it is.
	if len(before) == 0 || !slices.ContainsFunc(list, func(v change) bool { return !v.same }) {
		return version, nil
	}
	return version, tellChanged(ctx, tx, now, p.UserID, c.id, x.name, family)
}
