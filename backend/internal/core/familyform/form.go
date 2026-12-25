package familyform

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// section is a block of the form of a child with its fields.
type section struct {
	block
	fields []childdata.Field
}

// sections are the blocks that the level of the child shows, in their order: the level of the day whose class is hers (attending.At), and of her first day
// while she comes later.
func (s *Service) sections(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]section, error) {
	today := command.Today(now)
	here, _, err := attending.At(ctx, tx, today, student)
	if err != nil {
		return nil, err
	}
	day, ok := here[student]
	if !ok {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT min(lower(active_period)) FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) > $2::date), $2::date)`,
			student, command.ISO(today)).Scan(&day); err != nil {
			return nil, err
		}
	}
	level, err := people.ReadStudentLevel(ctx, tx, day, student)
	if err != nil {
		return nil, err
	}
	all, err := s.blocks(ctx, tx)
	if err != nil || level == nil {
		return all, err
	}
	chosen, err := readLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	l, ok := chosen[level.LevelID]
	if !ok {
		return all, nil
	}
	var out []section
	for _, id := range l.blocks {
		if i := slices.IndexFunc(all, func(x section) bool { return x.id == id }); i >= 0 {
			out = append(out, all[i])
		}
	}
	return out, nil
}

// blocks are all blocks that hold a field now, in the order of the school: a block of a feature that is off is missing.
func (s *Service) blocks(ctx context.Context, tx pgx.Tx) ([]section, error) {
	list, err := readBlocks(ctx, tx)
	if err != nil {
		return nil, err
	}
	fields, err := s.data.Fields(ctx, tx)
	if err != nil {
		return nil, err
	}
	var out []section
	for _, b := range list {
		x := section{block: b}
		for _, f := range fields {
			if f.Block == b.key() {
				x.fields = append(x.fields, f)
			}
		}
		if len(x.fields) > 0 {
			out = append(out, x)
		}
	}
	return out, nil
}

// answer is what a guardian has typed and not confirmed; over is the change that waited then.
type answer struct {
	id, over string
	version  int64
	payload
	unreadable bool
}

// answers reads the answers of a guardian about a child, by the key of the field.
func (s *Service) answers(ctx context.Context, tx pgx.Tx, student, user string) (map[string]answer, error) {
	rows, err := tx.Query(ctx, `SELECT field_key, answer_id::text, coalesce(over::text, ''), row_version, payload_sealed FROM family_form_answers
		WHERE student_id = $1::uuid AND user_id = $2::uuid`, student, user)
	if err != nil {
		return nil, err
	}
	out := map[string]answer{}
	var key string
	var sealed []byte
	var a answer
	_, err = pgx.ForEachRow(rows, []any{&key, &a.id, &a.over, &a.version, &sealed}, func() error {
		var err error
		a.payload, err = s.open(student, a.id, sealed)
		a.unreadable = errors.Is(err, childdata.ErrUnreadable)
		out[key] = a
		return nil
	})
	return out, err
}

// item is a field of the form as the guardian finds it.
type item struct {
	field      childdata.Field
	value      *corev1.ChildValue
	unreadable bool
	waiting    *row
	answer     *answer
	declined   *corev1.FamilyFormDeclined
}

// over is the ID of the change that waits, "" for none.
func (x item) over() string {
	if x.waiting == nil {
		return ""
	}
	return x.waiting.id
}

// stands is what the next answer is compared with: what waits, else what holds.
func (x item) stands() *corev1.ChildValue {
	if x.waiting != nil {
		return x.waiting.after
	}
	return x.value
}

func (x item) seen() string {
	return code([]byte(x.field.Key), wire(x.value), []byte(x.over()), []byte(x.field.Terms))
}

// outdated reports whether the answer was given to something else than what holds and waits now, or for other readers.
func (x item) outdated() bool {
	return x.answer != nil && (x.answer.unreadable || x.answer.over != x.over() || x.answer.lapsed(x.field) || !childdata.Equal(x.answer.before, x.value))
}

// read reads one field of the form.
func (s *Service) read(ctx context.Context, tx pgx.Tx, now time.Time, f childdata.Field, user, student string, wait []row, answers map[string]answer) (item, error) {
	x := item{field: f}
	var err error
	if x.value, err = f.Read(ctx, tx, now, user, student); errors.Is(err, childdata.ErrUnreadable) {
		x.value, x.unreadable = nil, true
	} else if err != nil {
		return x, err
	}
	if i := slices.IndexFunc(wait, func(w row) bool { return w.is(f, user) }); i >= 0 {
		x.waiting = &wait[i]
		x.unreadable = x.unreadable || wait[i].unreadable
	}
	if a, ok := answers[f.Key]; ok {
		x.answer = &a
	}
	return x, nil
}

func (x item) proto() *corev1.FamilyFormItem {
	out := &corev1.FamilyFormItem{Field: x.field.Proto(), Value: x.value, Unreadable: x.unreadable, Declined: x.declined, Seen: x.seen()}
	if w := x.waiting; w != nil {
		out.Waiting = &corev1.FamilyFormWaiting{ChangeId: w.id, Value: w.after, ByName: w.askerName, At: timestamppb.New(w.at), Lapsed: !w.unreadable && w.lapsed(x.field)}
	}
	if a := x.answer; a != nil {
		out.Answer = &corev1.FamilyFormAnswer{Value: a.after, RowVersion: a.version, Outdated: x.outdated(), Unreadable: a.unreadable, Lapsed: !a.unreadable && a.lapsed(x.field)}
	}
	return out
}

// form is the whole form of a child as a guardian finds it.
type form struct {
	sections []section
	items    [][]item // by section
	code     string
}

func (s *Service) form(ctx context.Context, tx pgx.Tx, now time.Time, user, student string) (form, error) {
	var out form
	var err error
	if out.sections, err = s.sections(ctx, tx, now, student); err != nil {
		return out, err
	}
	wait, err := s.waiting(ctx, tx, student)
	if err != nil {
		return out, err
	}
	answers, err := s.answers(ctx, tx, student, user)
	if err != nil {
		return out, err
	}
	declined, err := s.declined(ctx, tx, student, user)
	if err != nil {
		return out, err
	}
	var seen [][]byte
	for _, sec := range out.sections {
		var items []item
		for _, f := range sec.fields {
			x, err := s.read(ctx, tx, now, f, user, student, wait, answers)
			if err != nil {
				return out, err
			}
			if x.waiting == nil {
				x.declined = declined[f.Key]
			}
			seen = append(seen, []byte(x.seen()))
			if x.answer != nil {
				seen = append(seen, []byte(x.answer.id), wire(x.answer.after))
			}
			items = append(items, x)
		}
		out.items = append(out.items, items)
	}
	out.code = code(seen...)
	return out, nil
}

// declined are the changes that the office declined since the form was confirmed last, by the key of the field; of a personal field only her own.
func (s *Service) declined(ctx context.Context, tx pgx.Tx, student, user string) (map[string]*corev1.FamilyFormDeclined, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (field_key) field_key, change_id::text, state = 'DECLINED', decided_at, reason_sealed FROM family_form_changes
		WHERE student_id = $1::uuid AND state <> 'WAITING' AND (owner IS NULL OR owner = $2::uuid)
		  AND decided_at > coalesce((SELECT max(confirmed_at) FROM family_form_confirmations WHERE student_id = $1::uuid), '-infinity')
		ORDER BY field_key, decided_at DESC`, student, user)
	if err != nil {
		return nil, err
	}
	out := map[string]*corev1.FamilyFormDeclined{}
	var key, id string
	var no bool
	var at time.Time
	var sealed []byte
	_, err = pgx.ForEachRow(rows, []any{&key, &id, &no, &at, &sealed}, func() error {
		if no {
			reason := &corev1.ChildValue{}
			_ = s.unseal(student, id, sealed, reason) // one that does not open now leaves the decision without its reason
			out[key] = &corev1.FamilyFormDeclined{Reason: reason.GetText(), At: timestamppb.New(at)}
		}
		return nil
	})
	return out, err
}

// states are the forms of children at a glance, for one of their guardians. A field whose feature is off counts nowhere, as in waitingOf.
func (s *Service) states(ctx context.Context, tx pgx.Tx, user string, students []string) ([]*corev1.FamilyFormState, error) {
	keys, err := s.keysOn(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name, c.confirmed_at, coalesce(u.first_name || ' ' || u.last_name, ''),
		       (SELECT count(*) FROM family_form_answers a WHERE a.student_id = s.student_id AND a.user_id = $2::uuid AND a.field_key = ANY($3::text[]))::int,
		       (SELECT count(*) FROM family_form_changes w WHERE w.student_id = s.student_id AND w.state = 'WAITING' AND w.field_key = ANY($3::text[]) AND (w.owner IS NULL OR w.owner = $2::uuid))::int
		FROM students s
		LEFT JOIN LATERAL (SELECT confirmed_at, user_id FROM family_form_confirmations f WHERE f.student_id = s.student_id ORDER BY confirmed_at DESC LIMIT 1) c ON true
		LEFT JOIN users u ON u.user_id = c.user_id
		WHERE s.student_id = ANY($1::uuid[]) ORDER BY s.first_name, s.student_id`, students, user, keys)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.FamilyFormState, error) {
		x := &corev1.FamilyFormState{}
		var at *time.Time
		err := r.Scan(&x.StudentId, &x.FirstName, &at, &x.ConfirmedByName, &x.Answers, &x.Waiting)
		if at != nil {
			x.ConfirmedAt = timestamppb.New(*at)
		}
		return x, err
	})
}

// ListFamilyForms lists the children of the caller. See the contract in family_form.proto.
func (s *Service) ListFamilyForms(ctx context.Context, _ *corev1.ListFamilyFormsRequest) (*corev1.ListFamilyFormsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListFamilyFormsResponse{}
	return out, s.run.Read(ctx, "listing the forms", func(tx pgx.Tx, now time.Time) error {
		of, err := custodyOf(ctx, tx, now, p.UserID)
		if err != nil || len(of) == 0 {
			return err
		}
		var ids []string
		for id := range of {
			ids = append(ids, id)
		}
		_, left, err := attending.At(ctx, tx, command.Today(now), ids...)
		if err != nil {
			return err
		}
		out.Forms, err = s.states(ctx, tx, p.UserID, slices.DeleteFunc(ids, func(id string) bool { _, gone := left[id]; return gone }))
		return err
	})
}

// GetFamilyForm reads the form of a child. See the contract in family_form.proto.
func (s *Service) GetFamilyForm(ctx context.Context, req *corev1.GetFamilyFormRequest) (*corev1.GetFamilyFormResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.GetFamilyFormResponse{}
	return out, s.logged(ctx, "reading a form", func(tx pgx.Tx, now time.Time) error {
		if err := family(ctx, tx, now, p, student); err != nil {
			return err
		}
		f, err := s.form(ctx, tx, now, p.UserID, student)
		if err != nil {
			return err
		}
		all, err := s.states(ctx, tx, p.UserID, []string{student})
		if err != nil {
			return err
		}
		out.State, out.Seen = all[0], f.code
		for i, sec := range f.sections {
			x := &corev1.FamilyFormSection{Block: sec.block.proto()}
			for _, it := range f.items[i] {
				x.Items = append(x.Items, it.proto())
			}
			out.Sections = append(out.Sections, x)
		}
		// The entries of the access log come last: they lock its end.
		return sawAll(ctx, tx, now, p, student, slices.Concat(f.items...))
	})
}

// sawAll keeps in the access log which health data somebody saw: what holds, what waits and what she typed are one look at the field.
func sawAll(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, items []item) error {
	for _, x := range items {
		if x.field.Seen == nil || x.value == nil && x.waiting == nil && x.answer == nil && !x.unreadable {
			continue
		}
		if err := x.field.Seen(ctx, tx, now, p, student, !x.unreadable); err != nil {
			return err
		}
	}
	return nil
}

// find is the field of the form of a child with the key, as the guardian finds it.
func (s *Service) find(ctx context.Context, tx pgx.Tx, now time.Time, user, student, key string) (item, error) {
	list, err := s.sections(ctx, tx, now, student)
	if err != nil {
		return item{}, err
	}
	for _, sec := range list {
		i := slices.IndexFunc(sec.fields, func(f childdata.Field) bool { return f.Key == key })
		if i < 0 {
			continue
		}
		wait, err := s.waiting(ctx, tx, student)
		if err != nil {
			return item{}, err
		}
		answers, err := s.answers(ctx, tx, student, user)
		if err != nil {
			return item{}, err
		}
		return s.read(ctx, tx, now, sec.fields[i], user, student, wait, answers)
	}
	return item{}, command.Missing("field")
}

// SaveFamilyFormAnswer keeps an answer that is not confirmed. See the contract in family_form.proto.
func (s *Service) SaveFamilyFormAnswer(ctx context.Context, req *corev1.SaveFamilyFormAnswerRequest) (*corev1.SaveFamilyFormAnswerResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveFamilyFormAnswerResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveFamilyFormAnswer", out, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{student}); err != nil {
			return err
		}
		if err := family(ctx, tx, now, p, student); err != nil {
			return err
		}
		x, err := s.find(ctx, tx, now, p.UserID, student, req.GetFieldKey())
		if err != nil {
			return err
		}
		a := answer{id: uuid.NewV7().String(), over: x.over()}
		if x.answer != nil {
			a.id, a.version = x.answer.id, x.answer.version
		}
		if a.version != req.GetRowVersion() {
			return command.Stale()
		}
		drop := req.GetDrop()
		if !drop {
			if x.unreadable {
				return command.Refused("unreadable")
			}
			if a.after, err = x.field.Clean(ctx, tx, now, student, req.GetValue()); err != nil {
				return err
			}
			a.before, a.terms = x.value, x.field.Terms
			if out.Outdated = req.GetSeen() != x.seen(); out.Outdated {
				// She answered something else than what holds now: until she has seen it, her answer stands beside it (item.outdated).
				a.over = uuid.Nil().String()
			} else {
				// What waits for other readers than those of now does not stand: she agrees anew.
				drop = childdata.Equal(a.after, x.stands()) && (x.waiting == nil || !x.waiting.lapsed(x.field))
			}
		}
		if drop {
			_, err := tx.Exec(ctx, `DELETE FROM family_form_answers WHERE student_id = $1::uuid AND user_id = $2::uuid AND field_key = $3`, student, p.UserID, x.field.Key)
			return err
		}
		sealed, err := s.seal(student, a.id, a.payload)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO family_form_answers (answer_id, student_id, user_id, field_key, payload_sealed, over, saved_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, NULLIF($6, '')::uuid, $7)
			ON CONFLICT (answer_id) DO UPDATE SET payload_sealed = EXCLUDED.payload_sealed, over = EXCLUDED.over, saved_at = EXCLUDED.saved_at,
				row_version = family_form_answers.row_version + 1 RETURNING row_version`, a.id, student, p.UserID, x.field.Key, sealed, a.over, now).Scan(&out.RowVersion)
	})
}

// ConfirmFamilyForm sends the answers to the office. See the contract in family_form.proto.
func (s *Service) ConfirmFamilyForm(ctx context.Context, req *corev1.ConfirmFamilyFormRequest) (*corev1.ConfirmFamilyFormResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.ConfirmFamilyFormResponse{}
	recall := command.Recall{Keep: func() proto.Message { return &corev1.ConfirmFamilyFormResponse{Changes: out.Changes} }}
	return out, s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "ConfirmFamilyForm", out, recall, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{student}); err != nil {
			return err
		}
		if err := family(ctx, tx, now, p, student); err != nil {
			return err
		}
		f, err := s.form(ctx, tx, now, p.UserID, student)
		if err != nil {
			return err
		}
		if f.code != req.GetSeen() {
			return command.Stale()
		}
		theirs := false // something changes that the other guardians read too
		for _, x := range slices.Concat(f.items...) {
			switch {
			case x.answer == nil:
				continue
			case x.outdated():
				return command.Stale()
			case x.unreadable:
				return command.Refused("unreadable")
			}
			// Her answer takes the place of what waits; what holds already needs nobody.
			if x.waiting != nil {
				if _, err := tx.Exec(ctx, `DELETE FROM family_form_changes WHERE change_id = $1::uuid`, x.waiting.id); err != nil {
					return err
				}
			}
			theirs = theirs || !x.field.Personal
			if childdata.Equal(x.answer.after, x.value) {
				continue
			}
			id, owner := uuid.NewV7().String(), ""
			if x.field.Personal {
				owner = p.UserID
			}
			sealed, err := s.seal(student, id, payload{x.value, x.answer.after, x.field.Terms})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO family_form_changes (change_id, student_id, field_key, owner, payload_sealed, asked_by, asked_at)
				VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, '')::uuid, $5, $6::uuid, $7)`, id, student, x.field.Key, owner, sealed, p.UserID, now); err != nil {
				return err
			}
			out.Changes++
		}
		// An answer to a field that the form does not show any more goes with the others.
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_answers WHERE student_id = $1::uuid AND user_id = $2::uuid`, student, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO family_form_confirmations (student_id, user_id, confirmed_at) VALUES ($1::uuid, $2::uuid, $3)`, student, p.UserID, now); err != nil {
			return err
		}
		if out.ToldNames, err = tellConfirmed(ctx, tx, now, p.UserID, student, theirs, out.Changes > 0); err != nil {
			return err
		}
		return announce(ctx, tx, now, student)
	})
}

// Example writes the answers of a guardian about a child by the keys of the fields, as if she had typed them, and confirms them when confirmed is set: for the
// invented data of a demo. It tells nobody.
func (s *Service) Example(ctx context.Context, tx pgx.Tx, now time.Time, user, student string, answers map[string]*corev1.ChildValue, confirmed bool) error {
	for _, key := range slices.Sorted(maps.Keys(answers)) {
		x, err := s.find(ctx, tx, now, user, student, key)
		if err != nil {
			return err
		}
		after, err := x.field.Clean(ctx, tx, now, student, answers[key])
		if err != nil {
			return err
		}
		id := uuid.NewV7().String()
		sealed, err := s.seal(student, id, payload{x.value, after, x.field.Terms})
		if err != nil {
			return err
		}
		sql := `INSERT INTO family_form_answers (answer_id, student_id, field_key, payload_sealed, user_id, saved_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6)`
		if confirmed {
			sql = `INSERT INTO family_form_changes (change_id, student_id, field_key, payload_sealed, asked_by, asked_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6)`
		}
		if _, err := tx.Exec(ctx, sql, id, student, key, sealed, user, now); err != nil {
			return err
		}
	}
	if !confirmed {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO family_form_confirmations (student_id, user_id, confirmed_at) VALUES ($1::uuid, $2::uuid, $3)`, student, user, now)
	return err
}
