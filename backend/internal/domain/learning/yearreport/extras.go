package yearreport

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// A field that stands only in the report of one child (YEAR-REPORT §4; slice 6B.6; REQ-CUST-ACAD-077; UJ-02.S97): whoever writes the whole report adds
// it at the end of a section and names who writes it, the coach or a teacher.

// kindExtra is the kind of such a field. It is no block of the template.
const kindExtra = "EXTRA"

// maxExtras is the most such fields of a report.
const maxExtras = 20

type extra struct {
	id, section string
	block       *block
}

// loadExtras reads the fields of reports that stand only in them. Whoever is no active teacher on the day writes none any more.
func loadExtras(ctx context.Context, db Querier, today time.Time, reports []string) (map[string][]extra, error) {
	rows, err := db.Query(ctx, `
		SELECT x.report_id::text, x.extra_id::text, x.section_id::text, x.title, coalesce(u.user_id::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''),
		       coalesce(u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $3::date::timestamp AT TIME ZONE 'Europe/Zurich') & $2 <> 0, false)
		FROM year_report_extras x LEFT JOIN users u ON u.user_id = x.responsible_user_id WHERE x.report_id = ANY($1::uuid[]) ORDER BY x.position, x.extra_id`,
		reports, int32(authz.RoleTeacher), iso(today))
	if err != nil {
		return nil, err
	}
	out := map[string][]extra{}
	var in, title string
	var x extra
	var p person
	_, err = pgx.ForEachRow(rows, []any{&in, &x.id, &x.section, &title, &p.id, &p.name, &p.active}, func() error {
		x.block = &block{id: x.id, section: x.section, kind: kindExtra, name: title, heading: title, responsible: byCoach}
		if p.id != "" {
			x.block.responsible, x.block.people = byPeople, []person{p}
		}
		out[in] = append(out[in], x)
		return nil
	})
	return out, err
}

// extrasOf are the fields of the child's own at the end of a section; those of a section that was taken out stand at the end of the last one, so
// no text goes.
func (r *report) extrasOf(t *template, in string, last bool) []*block {
	if r == nil {
		return nil
	}
	var out []*block
	for _, x := range r.extras {
		if x.section == in || (last && !slices.ContainsFunc(t.live(), func(s *section) bool { return s.id == x.section })) {
			out = append(out, x.block)
		}
	}
	return out
}

// loadTeachers are the active teachers by name: whom a field of one child can be given to.
func loadTeachers(ctx context.Context, db Querier, now time.Time) ([]*learningv1.YearReportPerson, error) {
	rows, err := db.Query(ctx, `SELECT `+personColumns+` FROM users u WHERE u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $2) & $1 <> 0
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, int32(authz.RoleTeacher), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*learningv1.YearReportPerson, error) {
		var p person
		var roles int32
		var active bool
		err := r.Scan(&p.id, &p.name, &roles, &active)
		p.from(roles, active)
		return personProto(p), err
	})
}

// ofChild opens the report of a child for a change of her own fields: whoever writes the whole report, while no version of it is finished.
func (s *Reports) ofChild(ctx context.Context, tx pgx.Tx, now time.Time, open func() (*view, error)) (*view, string, error) {
	look := func() (*view, error) {
		v, err := open()
		switch {
		case err != nil:
			return nil, err
		case !v.rights.whole:
			return nil, errDenied
		case v.final:
			return nil, errFinished
		case v.child.report.correcting():
			return nil, status.Error(codes.FailedPrecondition, "correcting")
		}
		return v, nil
	}
	v, err := look()
	if err != nil {
		return nil, "", err
	}
	reportID, err := lockReport(ctx, tx, now, v.child.id, v.year.id, v.template.id)
	if isForeignKey(err) {
		return nil, "", errStale
	}
	if err != nil {
		return nil, "", err
	}
	v, err = look()
	return v, reportID, err
}

// SaveYearReportExtraField adds a field to the report of one child, or renames it and gives it to somebody else.
func (s *Reports) SaveYearReportExtraField(ctx context.Context, req *learningv1.SaveYearReportExtraFieldRequest) (*learningv1.SaveYearReportExtraFieldResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	title := strings.Join(strings.Fields(req.GetTitle()), " ")
	switch {
	case title == "" || tooLong(title, maxHeading):
		return nil, bad("title")
	case req.GetExtraId() != "" && !isUUID(req.GetExtraId()):
		return nil, bad("extra_id")
	case req.GetResponsibleUserId() != "" && !isUUID(req.GetResponsibleUserId()):
		return nil, bad("responsible_user_id")
	}
	out := &learningv1.SaveYearReportExtraFieldResponse{ExtraId: req.GetExtraId()}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportExtraField", out, func(tx pgx.Tx, now time.Time) error {
		v, reportID, err := s.ofChild(ctx, tx, now, func() (*view, error) { return s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId()) })
		if err != nil {
			return err
		}
		if id := req.GetResponsibleUserId(); id != "" {
			all, err := loadTeachers(ctx, tx, now)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(all, func(x *learningv1.YearReportPerson) bool { return x.UserId == id }) {
				return bad("responsible_user_id")
			}
		}
		if req.GetExtraId() != "" {
			tag, err := tx.Exec(ctx, `UPDATE year_report_extras SET title = $3, responsible_user_id = NULLIF($4, '')::uuid, updated_by = $5::uuid, updated_at = $6
				WHERE extra_id = $1::uuid AND report_id = $2::uuid`, req.GetExtraId(), reportID, title, req.GetResponsibleUserId(), p.UserID, now)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return status.Error(codes.NotFound, "extra")
			}
			return s.touched(ctx, tx, now, reportID, v)
		}
		if !slices.ContainsFunc(v.template.live(), func(x *section) bool { return x.id == req.GetSectionId() }) {
			return bad("section_id")
		}
		if v.child.report != nil && len(v.child.report.extras) >= maxExtras {
			return bad("too_many")
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO year_report_extras (report_id, section_id, position, title, responsible_user_id, updated_by, updated_at)
			VALUES ($1::uuid, $2::uuid, (SELECT coalesce(max(position), 0) + 1 FROM year_report_extras WHERE report_id = $1::uuid), $3, NULLIF($4, '')::uuid, $5::uuid, $6)
			RETURNING extra_id::text`, reportID, req.GetSectionId(), title, req.GetResponsibleUserId(), p.UserID, now).Scan(&out.ExtraId); err != nil {
			return err
		}
		return s.touched(ctx, tx, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("saving a field of one child", err)
	}
	return out, nil
}

// RemoveYearReportExtraField takes a field of one child out of her report, with its text. While it holds one, the caller says that she knows.
func (s *Reports) RemoveYearReportExtraField(ctx context.Context, req *learningv1.RemoveYearReportExtraFieldRequest) (*learningv1.RemoveYearReportExtraFieldResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetExtraId()) {
		return nil, bad("extra_id")
	}
	out := &learningv1.RemoveYearReportExtraFieldResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveYearReportExtraField", out, func(tx pgx.Tx, now time.Time) error {
		v, reportID, err := s.ofChild(ctx, tx, now, func() (*view, error) { return s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId()) })
		if err != nil {
			return err
		}
		f := v.find(fieldKey{block: req.GetExtraId(), part: partText})
		if f == nil || f.block.kind != kindExtra {
			return status.Error(codes.NotFound, "extra")
		}
		if f.saved.text != nil && *f.saved.text != "" && !req.GetWithText() {
			return status.Error(codes.FailedPrecondition, "has_text")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM year_report_extras WHERE extra_id = $1::uuid AND report_id = $2::uuid`, req.GetExtraId(), reportID); err != nil {
			return err
		}
		return s.touched(ctx, tx, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("removing a field of one child", err)
	}
	return out, nil
}
