package papers

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// side is one sort of people whose documents the school keeps: the children (slice 9B.47) or the team (slice 9B.48). The kinds, the status, the bin, the archive and the
// letters are the same for both; the tables, who hears of something, and where an access is noted are not.
type side struct {
	about           string
	store           documents.Store
	marks, warnings string
}

var (
	children = &side{about: "CHILD", store: documents.Children, marks: "student_document_marks", warnings: "document_warnings"}
	team     = &side{about: "TEAM", store: documents.Team, marks: "staff_document_marks", warnings: "staff_document_warnings"}
	sides    = []*side{children, team}
)

// id is the column that names the person.
func (sd *side) id() string { return sd.store.Sealed.ID }

// who is somebody whose documents are asked for.
type who struct {
	side *side
	id   string
}

// owned is a request about the documents of a child or of a member of the team.
type owned interface {
	GetStudentId() string
	GetUserId() string
}

// whose reads of whom a request is: exactly one of the two.
func whose(req owned) (who, error) { return named(req.GetStudentId(), req.GetUserId()) }

func named(student, user string) (who, error) {
	if user == "" {
		id, err := canonical(student, "student_id")
		return who{children, id}, err
	}
	if student != "" {
		return who{}, command.Invalid("user_id")
	}
	id, err := canonical(user, "user_id")
	return who{team, id}, err
}

// denied is the answer to whoever is nobody to her: a child, or a member of the team.
func (w who) denied() error {
	if w.side == team {
		return command.Denied("user")
	}
	return errDenied
}

// lock holds the rows of the people, so two changes about one of them come one after the other.
func (sd *side) lock(ctx context.Context, tx pgx.Tx, ids ...string) error {
	if sd == children {
		return people.LockStudents(ctx, tx, ids)
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR NO KEY UPDATE`, ids)
	return err
}

// logs notes an access or a change; call it last. For a child it goes to the access log of the health tier, for a member of the team to the audit trail, but for what she
// looks at herself. It names no kind and no file. reason stands there only for a single case that the leadership corrects.
func logs(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st sight, w who, action accesslog.Action, purpose, reason string) error {
	if w.side == children {
		_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: w.id, Fields: []string{field}, Purpose: purpose, Reason: reason})
		return err
	}
	if w.id == p.UserID && action == accesslog.Read {
		return nil
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StaffDocuments, SubjectKind: audit.KindStaff, SubjectID: w.id,
		Field: "document", After: purpose, Reason: reason})
}

// readTeam reads the members of the team, nil for everybody who works here today. A locked account stands on no list. Of the IDs it knows only who works here, who left, and of whom there is something:
// anybody else with an account is nobody whose documents the school keeps this way.
func readTeam(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) (map[string]person, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.* FROM (
		    SELECT u.user_id::text, u.first_name, u.last_name, roles_at(u.user_id, u.roles, $1) & $2 AS roles, u.status <> 'LOCKED' AS acts,
		           ARRAY(SELECT DISTINCT p.site_id::text FROM staff_places p WHERE p.user_id = u.user_id
		                 AND NOT EXISTS (SELECT 1 FROM staff_places a WHERE a.user_id = u.user_id AND a.site_id IS NULL)),
		           (SELECT max(e.last_day) FROM staff_exits e WHERE e.user_id = u.user_id AND e.state IN ('ENDED', 'DONE')) AS last_day
		    FROM users u WHERE $3::uuid[] IS NULL OR u.user_id = ANY($3)) x
		WHERE x.roles <> 0 AND x.acts OR $3 IS NOT NULL AND (x.roles <> 0 OR x.last_day IS NOT NULL OR EXISTS (SELECT 1 FROM staff_documents d WHERE d.user_id = x.user_id::uuid)
		      OR EXISTS (SELECT 1 FROM staff_document_marks m WHERE m.user_id = x.user_id::uuid))`, now, int32(authz.StaffRoles), ids)
	if err != nil {
		return nil, err
	}
	out := map[string]person{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
		x := person{grade: -1}
		var roles int32
		var acts bool
		var last *time.Time
		if err := r.Scan(&x.ID, &x.FirstName, &x.LastName, &roles, &acts, &x.sites, &last); err != nil {
			return "", err
		}
		x.roles = authz.Role(roles)
		if x.here = roles != 0 && acts; roles == 0 && last != nil {
			x.since = last.AddDate(0, 0, 1)
		}
		out[x.ID] = x
		return x.ID, nil
	})
	return out, err
}

// gone are the people who have left, with the first day on which they were not there any more. Of the team it is who has an exit that was carried out and works here no
// more: whoever lost her roles without one is still there for the retention, and nothing of hers is deleted.
func (sd *side) gone(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	if sd == children {
		_, left, err := attending.At(ctx, tx, command.Today(now))
		for id, x := range left {
			out[id] = x.Since
		}
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT user_id::text FROM staff_exits WHERE state IN ('ENDED', 'DONE')`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	all, err := readTeam(ctx, tx, now, ids)
	for id, x := range all {
		if x.left() {
			out[id] = x.since
		}
	}
	return out, err
}

// everybody are the IDs of the people who are there, always in the same order.
func (c school) everybody(fits func(x person) bool) []string {
	ids := []string{}
	for id, x := range c.people {
		if x.here && fits(x) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// rolesOf is the mask of the staff roles of a request.
func rolesOf(list []corev1.Role) (out authz.Role, ok bool) {
	for _, r := range list {
		if r <= corev1.Role_ROLE_UNSPECIFIED || int(r) > len(authz.RoleNames()) {
			return 0, false
		}
		out |= authz.Role(1) << (r - 1)
	}
	return out, out&^authz.StaffRoles == 0
}
