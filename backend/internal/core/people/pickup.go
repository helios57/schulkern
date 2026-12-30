package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Who may collect a child, and whom the school does not hand her over to (REQ-CUST-SAFE-012; UJ-10.S2, S3).

// EventPickup is the type of the live event of a change to who may collect a child (payload PickupChanged, scopes office and care).
var EventPickup = string((&corev1.PickupChanged{}).ProtoReflect().Descriptor().FullName())

const (
	maxPersonName = 120
	maxQuery      = 100
)

// NotTo is somebody whom the school does not hand a child over to: a guardian with her account and numbers, or a name alone. It is a hint for whoever hands
// the child over, and says no more about her rights than the telephone lists and the logins ask of it.
type NotTo struct {
	ID, GuardianID, UserID, Name string
	Phones                       []string
}

// NotHandedTo returns the notes of the children, by child and by name.
func NotHandedTo(ctx context.Context, db Querier, students []string) (map[string][]NotTo, error) {
	rows, err := db.Query(ctx, `
		SELECT n.student_id::text, n.no_handover_id::text, coalesce(n.guardian_id::text, ''), coalesce(g.user_id::text, ''),
		       coalesce(n.person_name, u.first_name || ' ' || u.last_name) AS name,
		       ARRAY(SELECT p.number FROM guardian_phones p WHERE p.guardian_id = n.guardian_id)
		FROM no_handovers n LEFT JOIN guardians g USING (guardian_id) LEFT JOIN users u ON u.user_id = g.user_id
		WHERE n.student_id = ANY($1::uuid[]) ORDER BY name, n.no_handover_id`, students)
	if err != nil {
		return nil, fmt.Errorf("people: reading whom a child is not handed to: %w", err)
	}
	out := map[string][]NotTo{}
	var student string
	var n NotTo
	if _, err := pgx.ForEachRow(rows, []any{&student, &n.ID, &n.GuardianID, &n.UserID, &n.Name, &n.Phones}, func() error {
		x := n
		x.Phones = slices.Clone(n.Phones)
		out[student] = append(out[student], x)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading whom a child is not handed to: %w", err)
	}
	return out, nil
}

// Names reports whether the notes of a child mean the guardian ("" for none) or somebody with the name.
func Names(list []NotTo, guardianID, name string) bool {
	return slices.ContainsFunc(list, func(n NotTo) bool {
		return guardianID != "" && n.GuardianID == guardianID || SameName(n.Name, name)
	})
}

// SameName reports whether two names are the same words, without case, accents and their order.
func SameName(a, b string) bool {
	words := func(name string) []string { return slices.Sorted(slices.Values(strings.Fields(Sorted(name)))) }
	return slices.Equal(words(a), words(b))
}

// NamesAccount reports whether the notes of a child mean the account.
func NamesAccount(list []NotTo, userID string) bool {
	return slices.ContainsFunc(list, func(n NotTo) bool { return n.UserID != "" && n.UserID == userID })
}

// pickupChanged tells the open lists of who may collect a child that they changed; the event names nobody.
func pickupChanged(ctx context.Context, tx pgx.Tx, now time.Time) error {
	payload, err := proto.Marshal(&corev1.PickupChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeCare}, Type: EventPickup, EntityID: audit.SchoolID,
		RowVersion: 1, Payload: payload})
}

// Pickup implements PickupService.
type Pickup struct {
	corev1.UnimplementedPickupServiceServer
	people *Service
}

// AddNoHandover notes at a child whom she must not be handed to.
func (x *Pickup) AddNoHandover(ctx context.Context, req *corev1.AddNoHandoverRequest) (*corev1.AddNoHandoverResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, guardian, person := req.GetStudentId(), req.GetGuardianId(), strings.TrimSpace(req.GetPersonName())
	if !isUUID(student) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	if (guardian == "") == (person == "") || guardian != "" && !isUUID(guardian) || utf8.RuneCountInString(person) > maxPersonName {
		return nil, status.Error(codes.InvalidArgument, "person")
	}
	out := &corev1.AddNoHandoverResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AddNoHandover", out, func(tx pgx.Tx, now time.Time) error {
		var known, hers bool
		var name string
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid),
			       $2 = '' OR EXISTS (SELECT 1 FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = NULLIF($2, '')::uuid),
			       coalesce(NULLIF($3, ''), (SELECT u.first_name || ' ' || u.last_name FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = NULLIF($2, '')::uuid), '')`,
			student, guardian, person).Scan(&known, &hers, &name); err != nil {
			return fmt.Errorf("people: reading a child and her guardian: %w", err)
		}
		if !known {
			return invalid("student_id")
		}
		if !hers {
			return invalid("person")
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO no_handovers (student_id, guardian_id, person_name, entered_by, entered_at)
			VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, ''), $4::uuid, $5) ON CONFLICT DO NOTHING`, student, guardian, person, p.UserID, now)
		if err != nil {
			return fmt.Errorf("people: noting whom a child is not handed to: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil // it stands already
		}
		return s.noHandoverChanged(ctx, tx, now, p, student, "", name)
	})
	if err != nil {
		return nil, s.commandError(err, "noting whom a child is not handed to")
	}
	return out, nil
}

// RemoveNoHandover removes such a note.
func (x *Pickup) RemoveNoHandover(ctx context.Context, req *corev1.RemoveNoHandoverRequest) (*corev1.RemoveNoHandoverResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	out := &corev1.RemoveNoHandoverResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveNoHandover", out, func(tx pgx.Tx, now time.Time) error {
		var student, name string
		err := tx.QueryRow(ctx, `DELETE FROM no_handovers n WHERE n.no_handover_id = $1::uuid RETURNING n.student_id::text,
			coalesce(n.person_name, (SELECT u.first_name || ' ' || u.last_name FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = n.guardian_id), '')`,
			req.GetId()).Scan(&student, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("people: removing whom a child is not handed to: %w", err)
		}
		return s.noHandoverChanged(ctx, tx, now, p, student, name, "")
	})
	if err != nil {
		return nil, s.commandError(err, "removing whom a child is not handed to")
	}
	return out, nil
}

// noHandoverChanged writes the audit row of a note, before and after as the name, and lets the open pages follow. Nobody is told.
func (s *Service) noHandoverChanged(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, before, after string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.PersonUpdated, SubjectKind: audit.KindStudent,
		SubjectID: student, Field: "no_handover", Before: before, After: after}); err != nil {
		return err
	}
	if err := pickupChanged(ctx, tx, now); err != nil {
		return err
	}
	return changed(ctx, tx, now, student)
}

// mayCollect is the rule who may collect a child today (sg a link of today): with the pickup right, or with custody and not for information only.
const mayCollect = `(sg.pickup OR sg.custody AND NOT sg.info_only)`

// NewCollector is how many days somebody who may collect a child is marked as new.
const NewCollector = 30

// Collectors are the guardians who may collect a child on the day, by the same rule as the list of the care staff.
func Collectors(ctx context.Context, db Querier, day time.Time, studentID string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT g.guardian_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND `+mayCollect, studentID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading who may collect: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading who may collect: %w", err)
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// GetPickupList lists the children with who may collect them.
func (x *Pickup) GetPickupList(ctx context.Context, req *corev1.GetPickupListRequest) (*corev1.GetPickupListResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(req.GetQuery())
	if utf8.RuneCountInString(query) > maxQuery {
		return nil, status.Error(codes.InvalidArgument, "query")
	}
	out := &corev1.GetPickupListResponse{}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return s.pickupList(ctx, tx, p, query, out)
	})
	if err != nil {
		return nil, s.internal("the pickup list", err)
	}
	return out, nil
}

func (s *Service) pickupList(ctx context.Context, tx pgx.Tx, p session.Principal, query string, out *corev1.GetPickupListResponse) error {
	today := s.today()
	day := today.Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(c.name, ''),
		       `+foundSQL("$2", `s.first_name || ' ' || s.last_name || ' ' || coalesce(c.name, '')`)+`
		FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $1::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`, day, patterns(query))
	if err != nil {
		return err
	}
	at := map[string]*corev1.PickupChild{}
	ids := []string{}
	var id, name, class string
	var match bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &name, &class, &match}, func() error {
		out.Total++
		if match {
			c := &corev1.PickupChild{StudentId: id, Name: name, ClassName: class}
			at[id], ids, out.Children = c, append(ids, id), append(out.Children, c)
		}
		return nil
	}); err != nil {
		return err
	}
	notTo, err := NotHandedTo(ctx, tx, ids)
	if err != nil {
		return err
	}
	// Since when somebody may collect her: the day of the last change that gave the right (the bits of Flags.Mask).
	rows, err = tx.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, u.first_name || ' ' || u.last_name,
		       (SELECT coalesce(h.valid_from, (h.changed_at AT TIME ZONE 'Europe/Zurich')::date) FROM guardian_link_history h
		        WHERE h.student_id = sg.student_id AND h.guardian_id = sg.guardian_id AND h.changed_by IS NOT NULL
		          AND (h.flags_after & 8 <> 0 OR h.flags_after & 33 = 1) AND NOT coalesce(h.flags_before & 8 <> 0 OR h.flags_before & 33 = 1, false)
		        ORDER BY h.changed_at DESC, h.history_id DESC LIMIT 1)
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND `+mayCollect+`
		ORDER BY u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", g.guardian_id`, ids, day)
	if err != nil {
		return err
	}
	collectors := map[string][]*corev1.PickupPerson{}
	guardians := []string{}
	var guardian string
	var since *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &guardian, &name, &since}, func() error {
		if Names(notTo[id], guardian, name) {
			return nil // never allowed below a note that says her name
		}
		x := &corev1.PickupPerson{Name: name}
		if since != nil && !since.After(today) && since.AddDate(0, 0, NewCollector).After(today) {
			x.Since = dateProto(since)
		}
		at[id].Allowed = append(at[id].Allowed, x)
		collectors[guardian], guardians = append(collectors[guardian], x), append(guardians, guardian)
		return nil
	}); err != nil {
		return err
	}
	contacts, err := contactOf(ctx, tx, guardians)
	if err != nil {
		return err
	}
	for g, list := range collectors {
		for _, x := range list {
			x.Phones = phonesProto(contacts[g].Phones)
		}
	}
	for id, list := range notTo {
		for _, n := range list {
			if n.UserID == "" || n.UserID != p.UserID {
				at[id].NotTo = append(at[id].NotTo, n.Name)
			}
		}
	}
	return nil
}
