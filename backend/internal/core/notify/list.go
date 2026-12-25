package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/outbox"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notification list (slice 1A.9; REQ-CUST-COMM-005; UJ-11.S17, E13, E14, E15, E18): a person's
// own entries, newest first, read ones included, each rendered in her language by the renderer of its
// kind, and listed only while she may still see its subject (authz.SeesStudent).

// EventChanged is the type of the live change of a person's list (scope user:<id>): a new entry or a
// read state. Its payload is the empty message NotificationsChanged; the list loads again.
const EventChanged = "schulkern.account.v1.NotificationsChanged"

// The size of a list: the default and the most a request gets.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Entry is one listed entry, rendered for its reader.
type Entry struct {
	ID        string
	Kind      string
	CreatedAt time.Time
	Read      bool
	Text
	By      string
	Message string
	// View is the role in whose view the link opens, for a reader with several; 0 for any (UJ-11.E50).
	View authz.Role
}

// Errors of MarkRead.
var (
	// ErrForeign: an entry of another person (PERMISSION_DENIED, UJ-11.E15).
	ErrForeign = errors.New("notify: another person's entry")
	// ErrNotFound: no such entry, or one the reader may no longer see (NOT_FOUND, UJ-11.E14).
	ErrNotFound = errors.New("notify: no such entry")
	// ErrInvalid: an ID that is not one.
	ErrInvalid = errors.New("notify: not an entry ID")
)

// Reader reads the list: the registry of the renderers.
type Reader struct {
	registry *Registry
}

// NewReader returns the reader of the lists.
func NewReader(registry *Registry) *Reader { return &Reader{registry: registry} }

// row is one stored entry with what decides whether it is listed.
type row struct {
	id, kind, subjectKind, subjectID, relatedID string
	createdAt                                   time.Time
	read                                        bool
	payload                                     []byte
	actorFirst, actorLast                       string
	actorRoles                                  int32
	hasStudent                                  bool
	student                                     Student
	roleNames                                   i18n.RoleNames
	restricted                                  bool // the student is kept from the reader
	named                                       bool // some student is
	visitor                                     string
}

// schoolDaySQL is the day whose enrolments decide what staff may see: the day $2, or in the summer, when no school year holds it and nobody
// is enrolled, the last day of the school year that ended last. A coach told in July of the completions of the last epoch finds the
// notice (UJ-16.S55).
const schoolDaySQL = `SELECT CASE WHEN EXISTS (SELECT 1 FROM academic_years y WHERE y.period @> $2::date) THEN $2::date
	ELSE coalesce((SELECT max(upper(y.period)) - 1 FROM academic_years y WHERE upper(y.period) <= $2::date), $2::date) END`

// EnrolledDay is that day for a list of the children of the school (REQ-CUST-GOV-049): today, or in the summer the last day of the school year
// that ended last, so the telephone list still finds everybody in the holidays. A year whose enrolments end before its last day is asked for the last
// day that has some.
func EnrolledDay(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, today time.Time) (time.Time, error) {
	var day time.Time
	if err := db.QueryRow(ctx, `
		SELECT least(d.day, (SELECT max(upper(e.active_period)) - 1 FROM student_enrollments e JOIN classes c USING (class_id) JOIN academic_years y USING (academic_year_id)
		                     WHERE y.period @> d.day))
		FROM (SELECT (`+strings.ReplaceAll(schoolDaySQL, "$2", "$1")+`) AS day) d`, today.Format(time.DateOnly)).Scan(&day); err != nil {
		return time.Time{}, fmt.Errorf("notify: reading the school year: %w", err)
	}
	return day, nil
}

// load reads the reader's stored entries, newest first; with ids only those.
func load(ctx context.Context, db DB, userID string, today time.Time, ids []string) ([]row, error) {
	filter := ""
	args := []any{userID, today.Format(time.DateOnly)}
	if ids != nil {
		filter = " AND n.notification_id = ANY($3::uuid[])"
		args = append(args, ids)
	}
	rows, err := db.Query(ctx, `
		SELECT n.notification_id::text, n.kind, n.subject_kind, n.subject_id::text, coalesce(n.related_id::text, ''),
		       n.created_at, n.read_at IS NOT NULL, n.payload,
		       coalesce(a.first_name, ''), coalesce(a.last_name, ''), coalesce(a.roles, 0),
		       st.student_id IS NOT NULL, coalesce(st.student_id::text, ''), coalesce(st.first_name, ''), coalesce(st.last_name, ''),
		       coalesce(st.user_id = n.user_id, false),
		       EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
		               WHERE sg.student_id = st.student_id AND g.user_id = n.user_id AND sg.valid_period @> $2::date),
		       EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = st.student_id AND e.active_period @> (`+schoolDaySQL+`)),
		       EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
		               WHERE sg.student_id = st.student_id AND g.user_id = n.user_id AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only),
		       st.student_id IS NOT NULL AND pickup_restricted(st.student_id, n.user_id, daterange($2::date, NULL)),
		       coalesce(current_setting('schulkern.named', true), '') = 'yes' OR (SELECT count(*) > 0 FROM pickup_restrictions r WHERE pickup_restricted(r.student_id, $1::uuid, daterange($2::date, NULL))),
		       coalesce((SELECT v.first_name || ' ' || left(v.last_name, 1) || '.' FROM visits v WHERE v.visit_id = n.related_id AND v.day >= $2::date), '')
		FROM notifications n
		LEFT JOIN users a ON a.user_id = n.actor_user_id
		LEFT JOIN students st ON st.student_id = CASE WHEN n.subject_kind = 'STUDENT' THEN n.subject_id ELSE n.related_id END
		WHERE n.user_id = $1::uuid`+filter+`
		ORDER BY n.created_at DESC, n.notification_id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("notify: reading the list: %w", err)
	}
	var out []row
	var r row
	_, err = pgx.ForEachRow(rows, []any{&r.id, &r.kind, &r.subjectKind, &r.subjectID, &r.relatedID, &r.createdAt, &r.read, &r.payload,
		&r.actorFirst, &r.actorLast, &r.actorRoles, &r.hasStudent, &r.student.ID, &r.student.FirstName, &r.student.LastName,
		&r.student.Sight.Own, &r.student.Sight.Guardian, &r.student.Sight.Enrolled, &r.student.Keeps, &r.restricted, &r.named, &r.visitor}, func() error {
		out = append(out, r)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("notify: reading the list: %w", err)
	}
	names, err := settings.ReadRoleNames(ctx, db)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].roleNames = names
	}
	return out, nil
}

// render returns the entry as the reader may see it; ok is false for one that is not listed: a kind
// without a renderer, another account's subject, or a student she may no longer see.
func (rd *Reader) render(l i18n.Locale, reader authz.Subject, r row) (Entry, bool) {
	renderer, ok := rd.registry.lookup(r.kind)
	if !ok {
		return Entry{}, false
	}
	if r.subjectKind == SubjectAccount && r.subjectID != reader.UserID {
		return Entry{}, false
	}
	v := View{Kind: r.kind, SubjectKind: r.subjectKind, SubjectID: r.subjectID, RelatedID: r.relatedID, Reader: reader, RoleNames: r.roleNames, Visitor: r.visitor}
	// Whoever may not open the visits any more reads no name of a visitor, also in what she was told before.
	if !authz.Allow(reader, authz.ActionVisits) {
		v.Visitor = ""
	}
	if r.hasStudent {
		s := r.student
		v.Student = &s
	}
	if renderer.AboutStudent && (v.Student == nil || !authz.SeesStudent(reader, v.Student.Sight)) {
		return Entry{}, false
	}
	if r.restricted && !(renderer.Own && r.subjectKind == SubjectAccount) {
		return Entry{}, false
	}
	if renderer.Whereabouts && r.named && !r.hasStudent && reader.Roles.Has(authz.RoleGuardian) {
		return Entry{}, false
	}
	if renderer.Children && r.named {
		return Entry{}, false
	}
	params, err := ParseParams(r.payload)
	if err != nil {
		return Entry{}, false
	}
	v.Params = params
	v.By = by(l, r.roleNames, r.actorFirst, r.actorLast, authz.Role(r.actorRoles))
	message := params.Message
	if renderer.MessageInText {
		message = ""
	}
	return Entry{
		ID: r.id, Kind: r.kind, CreatedAt: r.createdAt, Read: r.read, Text: renderer.Render(l, v),
		By: v.By, Message: message, View: viewOf(renderer, v),
	}, true
}

// viewOf is the view an entry belongs to when its reader has several roles.
func viewOf(r Renderer, v View) authz.Role {
	switch {
	case len(v.Reader.Roles.Each()) < 2:
		return 0
	case r.View&v.Reader.Roles != 0:
		return (r.View & v.Reader.Roles).Each()[0]
	case r.AboutStudent && v.family() && v.Reader.Roles.Has(authz.RoleGuardian):
		return authz.RoleGuardian
	case r.AboutStudent && !v.family() && v.Reader.Roles&(authz.RoleGuardian|authz.RoleStudentOS) != 0:
		// About a student who is not her own child: read as staff, so a link to the start page never opens her own child's week.
		if v.Reader.Roles.Has(authz.RoleTeacher) {
			return authz.RoleTeacher
		}
		for _, role := range v.Reader.Roles.Each() {
			if role.Staff() {
				return role
			}
		}
	}
	return 0
}

// List returns the reader's listed entries, newest first (at most limit; 0 for DefaultLimit), and how
// many listed entries are unread, also beyond the limit. today is the injected clock's day.
func (rd *Reader) List(ctx context.Context, db DB, reader authz.Subject, today time.Time, l i18n.Locale, limit int) ([]Entry, int, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	rows, err := load(ctx, db, reader.UserID, today, nil)
	if err != nil {
		return nil, 0, err
	}
	out := []Entry{}
	unread := 0
	for _, r := range rows {
		e, ok := rd.render(l, reader, r)
		if !ok {
			continue
		}
		if !e.Read {
			unread++
		}
		if len(out) < limit {
			out = append(out, e)
		}
	}
	return out, unread, nil
}

// MarkRead marks the reader's entries read at now, in the caller's transaction, and tells her other
// open devices: the given ones (returned, rendered), or every listed one with all. An entry of
// another person is ErrForeign and marks nothing; one that does not exist or is not listed for her,
// ErrNotFound. It returns how many listed entries stay unread.
func (rd *Reader) MarkRead(ctx context.Context, tx pgx.Tx, reader authz.Subject, now, today time.Time, l i18n.Locale,
	ids []string, all bool) ([]Entry, int, error) {
	var marked []Entry
	var mark []string
	if all {
		rows, err := load(ctx, tx, reader.UserID, today, nil)
		if err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			if e, ok := rd.render(l, reader, r); ok && !e.Read {
				mark = append(mark, e.ID)
			}
		}
	} else {
		if len(ids) == 0 {
			return nil, 0, ErrInvalid
		}
		for _, id := range ids {
			if !isUUID(id) {
				return nil, 0, ErrInvalid
			}
		}
		var foreign bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM notifications WHERE notification_id = ANY($1::uuid[]) AND user_id <> $2::uuid)`,
			ids, reader.UserID).Scan(&foreign); err != nil {
			return nil, 0, fmt.Errorf("notify: reading the entries: %w", err)
		}
		if foreign {
			return nil, 0, ErrForeign
		}
		rows, err := load(ctx, tx, reader.UserID, today, ids)
		if err != nil {
			return nil, 0, err
		}
		found := map[string]bool{}
		for _, r := range rows {
			e, ok := rd.render(l, reader, r)
			if !ok {
				return nil, 0, ErrNotFound
			}
			found[e.ID] = true
			e.Read = true
			marked = append(marked, e)
			mark = append(mark, e.ID)
		}
		for _, id := range ids {
			if !found[id] {
				return nil, 0, ErrNotFound
			}
		}
	}
	if len(mark) > 0 {
		tag, err := tx.Exec(ctx, `
			UPDATE notifications SET read_at = $3 WHERE user_id = $1::uuid AND notification_id = ANY($2::uuid[]) AND read_at IS NULL`,
			reader.UserID, mark, now)
		if err != nil {
			return nil, 0, fmt.Errorf("notify: marking entries read: %w", err)
		}
		if tag.RowsAffected() > 0 {
			if err := changed(ctx, tx, now, reader.UserID); err != nil {
				return nil, 0, err
			}
		}
	}
	_, unread, err := rd.List(ctx, tx, reader, today, l, 1)
	if err != nil {
		return nil, 0, err
	}
	return marked, unread, nil
}

// MarkSeen marks the person's entries of these kinds about a record read, because she has just seen the record itself, and tells her open
// devices. It runs in the caller's transaction.
func MarkSeen(ctx context.Context, tx pgx.Tx, now time.Time, userID, relatedID string, kinds ...string) error {
	tag, err := tx.Exec(ctx, `
		UPDATE notifications SET read_at = $3 WHERE user_id = $1::uuid AND related_id = $2::uuid AND kind = ANY($4::text[]) AND read_at IS NULL`, userID, relatedID, now, kinds)
	if err != nil {
		return fmt.Errorf("notify: marking entries read: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return changed(ctx, tx, now, userID)
}

// ListChanged tells the open devices of an account that its list shows something else for another reason than a new or read entry: a pickup
// restriction hides or gives back entries (REQ-CUST-SAFE-012).
func ListChanged(ctx context.Context, db outbox.DB, now time.Time, userID string) error {
	return changed(ctx, db, now, userID)
}

// changed tells the open devices of each account that her list changed: one event per account, on
// her own scope and with her own ID as the entity, so no event names another recipient.
func changed(ctx context.Context, db outbox.DB, now time.Time, userIDs ...string) error {
	for _, id := range userIDs {
		if err := outbox.Append(ctx, db, now, outbox.New{Scopes: []string{outbox.UserScope(id)}, Type: EventChanged,
			EntityID: id, RowVersion: 1, Payload: []byte{}}); err != nil {
			return err
		}
	}
	return nil
}
