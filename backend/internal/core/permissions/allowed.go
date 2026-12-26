package permissions

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// *Was ist erlaubt* (REQ-CUST-GOV-084, UJ-17.S196, S197): the team reads what is allowed for each child, never who said no; the office takes over what waits.

// ListAllowed lists what is allowed. See the contract in permissions.proto.
func (s *Service) ListAllowed(ctx context.Context, req *corev1.ListAllowedRequest) (*corev1.ListAllowedResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	one := command.Canonical(req.GetStudentId())
	if one == "" && req.GetStudentId() != "" {
		return nil, command.Invalid("student_id")
	}
	out := &corev1.ListAllowedResponse{MayTakeOver: p.Roles&authz.Office != 0}
	return out, s.run.Read(ctx, "listing what is allowed", func(tx pgx.Tx, now time.Time) error {
		return list(ctx, tx, now, p, one, out)
	})
}

func list(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, one string, out *corev1.ListAllowedResponse) error {
	today := command.Today(now)
	days, left, err := attending.At(ctx, tx, today)
	if err != nil {
		return err
	}
	coming := map[string]time.Time{}
	if p.Roles&authz.Office != 0 {
		// Their families answer already, and the office takes it over.
		if coming, err = attending.Coming(ctx, tx, today); err != nil {
			return err
		}
		maps.Copy(days, coming)
		if x, gone := left[one]; gone {
			days[one] = x.Last // on her own page, where the office enters what still ends a permission
		}
	}
	here, err := people.ListedOn(ctx, tx, days)
	if err != nil {
		return err
	}
	own, err := people.OwnChildren(ctx, tx, today, p.UserID)
	if err != nil {
		return err
	}
	if out.Topics, err = topics(ctx, tx); err != nil {
		return err
	}
	of, ids, sites, levels := map[string]*corev1.AllowedChild{}, []string{}, map[string]bool{}, map[string]bool{}
	for _, x := range here {
		if own[x.ID] || one != "" && x.ID != one {
			continue
		}
		c := &corev1.AllowedChild{StudentId: x.ID, FirstName: x.FirstName, LastName: x.LastName, ClassName: x.ClassName, SiteId: x.SiteID, LevelId: x.LevelID}
		if p.Roles&(authz.Office|authz.RoleTeacher) == 0 {
			c.LastName = initial(x.LastName) // the care staff reads no last names of all children (people.ShortNames)
		}
		if day, later := coming[x.ID]; later {
			c.ComesOn = &commonv1.LocalDate{Year: int32(day.Year()), Month: int32(day.Month()), Day: int32(day.Day())}
		}
		of[x.ID], ids, sites[x.SiteID], levels[x.LevelID] = c, append(ids, x.ID), true, true
		out.Children = append(out.Children, c)
	}
	rows, err := tx.Query(ctx, `
		SELECT a.student::text, a.topic_id::text, a.choice::int, coalesce(q.least < a.choice, false)
		FROM (SELECT s AS student, t.topic_id, t.offered, permission_choice(t.topic_id, s, $2::date) AS choice FROM unnest($1::uuid[]) s CROSS JOIN permission_texts t
		      WHERE permission_asked(t.topic_id, s, $2::date) OFFSET 0) a
		LEFT JOIN (SELECT student_id, topic_id, min(choice) AS least FROM permission_waiting($2::date) GROUP BY student_id, topic_id) q ON q.student_id = a.student AND q.topic_id = a.topic_id
		WHERE a.offered OR a.choice IS NOT NULL`, ids, command.ISO(today))
	if err != nil {
		return err
	}
	var student string
	for rows.Next() {
		a := &corev1.AllowedAnswer{}
		if err := rows.Scan(&student, &a.TopicId, &a.Choice, &a.WithdrawalReported); err != nil {
			return err
		}
		of[student].Answers = append(of[student].Answers, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	all, err := people.Sites(ctx, tx)
	if err != nil {
		return err
	}
	for _, x := range all {
		if sites[x.ID] {
			out.Sites = append(out.Sites, &corev1.FamilyFormPlace{Id: x.ID, Name: x.Name})
		}
	}
	order, err := settings.ReadLevels(ctx, tx)
	if err != nil {
		return err
	}
	for _, x := range order {
		if levels[x.ID] {
			out.Levels = append(out.Levels, &corev1.FamilyFormPlace{Id: x.ID, Name: x.Name})
		}
	}
	if _, gone := left[one]; gone || !out.MayTakeOver {
		return nil
	}
	out.Requests, err = waiting(ctx, tx, today, ids, of)
	return err
}

func initial(name string) string {
	r, n := utf8.DecodeRuneInString(name)
	if n == 0 {
		return ""
	}
	return string(r) + "."
}

// topics are those that are asked, or were and still hold.
func topics(ctx context.Context, tx pgx.Tx) ([]*corev1.AllowedTopic, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.topic_id::text, t.name, coalesce(t.options, '{}'), t.reach IS NOT NULL FROM permission_texts t
		WHERE t.offered OR EXISTS (SELECT 1 FROM permission_held h WHERE h.topic_id = t.topic_id) ORDER BY t.position, t.topic_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.AllowedTopic, error) {
		x := &corev1.AllowedTopic{}
		return x, r.Scan(&x.Id, &x.Name, &x.Options, &x.Photo)
	})
}

// waiting are the answers that wait for the office: what holds now, and what will once she takes the answer over.
func waiting(ctx context.Context, tx pgx.Tx, today time.Time, students []string, of map[string]*corev1.AllowedChild) ([]*corev1.PermissionRequest, error) {
	rows, err := tx.Query(ctx, `
		SELECT q.request_id::text, q.student_id::text, s.first_name || ' ' || s.last_name, q.topic_id::text, coalesce(u.first_name || ' ' || u.last_name, s.first_name || ' ' || s.last_name),
		       q.user_id IS NULL, q.choice::int, q.asked_at, permission_choice(q.topic_id, q.student_id, $2::date)::int,
		       permission_choice_with(q.topic_id, q.student_id, q.user_id, q.choice, $2::date)::int
		FROM permission_waiting($2::date) q JOIN students s USING (student_id) LEFT JOIN users u ON u.user_id = q.user_id WHERE q.student_id = ANY($1::uuid[])
		ORDER BY q.asked_at, q.request_id`, students, command.ISO(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.PermissionRequest, error) {
		x, at := &corev1.PermissionRequest{}, time.Time{}
		err := r.Scan(&x.Id, &x.StudentId, &x.StudentName, &x.TopicId, &x.ByName, &x.ByChild, &x.Choice, &at, &x.Before, &x.After)
		if err != nil {
			return x, err
		}
		x.At, x.ClassName = timestamppb.New(at), of[x.StudentId].ClassName
		return x, nil
	})
}

const maxTaken = 500

// TakeOverPermissions lets answers hold that wait. See the contract in permissions.proto.
func (s *Service) TakeOverPermissions(ctx context.Context, req *corev1.TakeOverPermissionsRequest) (*corev1.TakeOverPermissionsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(req.GetRequestIds())
	for i, id := range ids {
		if ids[i] = command.Canonical(id); ids[i] == "" {
			return nil, command.Invalid("request_ids")
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 || len(ids) > maxTaken {
		return nil, command.Invalid("request_ids")
	}
	out := &corev1.TakeOverPermissionsResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "TakeOverPermissions", out, func(tx pgx.Tx, now time.Time) error {
		return s.takeOver(ctx, tx, now, p, ids)
	})
}

func (s *Service) takeOver(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, ids []string) error {
	children, err := column(ctx, tx, `SELECT DISTINCT student_id::text FROM permission_requests WHERE request_id = ANY($1::uuid[]) ORDER BY 1`, ids)
	if err != nil {
		return err
	}
	r, err := readerOf(ctx, tx, p, now)
	if err != nil {
		return err
	}
	for _, c := range children {
		if !r.desk(c) || r.left[c] {
			return errDenied
		}
		// In one order for everybody; the guardians do not change their answers meanwhile.
		if err := lock(ctx, tx, c); err != nil {
			return err
		}
	}
	taken, err := taken(ctx, tx, r.today, ids)
	if err != nil {
		return err
	}
	if len(taken) != len(ids) {
		return command.Refused("gone") // the page asks again, and she sees what waits now
	}
	for _, c := range children {
		var hers []request
		for _, x := range taken {
			if x.Student == c {
				hers = append(hers, x)
			}
		}
		if err := s.apply(ctx, tx, now, p, c, hers, false); err != nil {
			return err
		}
		if err := announce(ctx, tx, now, c); err != nil {
			return err
		}
	}
	return nil
}

// taken takes the answers that still count out of what waits, the oldest first; the caller lets them hold.
func taken(ctx context.Context, tx pgx.Tx, today string, ids []string) ([]request, error) {
	rows, err := tx.Query(ctx, `
		DELETE FROM permission_requests q USING permission_texts t
		WHERE q.request_id = ANY($1::uuid[]) AND t.topic_id = q.topic_id AND q.request_id IN (SELECT w.request_id FROM permission_waiting($2::date) w)
		RETURNING q.request_id::text, q.student_id::text, q.topic_id::text, coalesce(q.user_id::text, ''), q.choice::int, q.text_version, q.asked_at, coalesce(t.reach, ''), t.name, coalesce(t.options, '{}')`,
		ids, today)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (x request, err error) {
		err = row.Scan(&x.id, &x.Student, &x.Topic, &x.User, &x.Choice, &x.TextVersion, &x.at, &x.topic.reach, &x.topic.name, &x.topic.options)
		x.topic.id = x.Topic
		return x, err
	})
	slices.SortFunc(out, func(a, b request) int { return strings.Compare(a.id, b.id) })
	return out, err
}
