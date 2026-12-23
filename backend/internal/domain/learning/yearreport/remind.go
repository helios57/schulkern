package yearreport

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices to whoever writes (YEAR-REPORT §5; slice 6B.7; UJ-02.S89): a number and a day, never a child and never a text. Each one is about the
// reader's own work, so its subject is her account.

// KindReminded: somebody who answers for a report waits for a field. Params: Subject who, After the day it is due.
const KindReminded = "learning.year_report_reminded"

// pathOpen is the page *Noch offen*.
const pathOpen = "/year-reports/open"

// reminder names what somebody was reminded of: a field of a child, or the description of an offering, which is one text for all its children.
type reminder struct{ student, field, item, part string }

func (r reminder) id() string { return r.student + r.field + r.item + r.part }

func reminderOf(c *child, k fieldKey) reminder {
	if k.part == partGeneral {
		return reminder{field: k.item, part: k.part}
	}
	return reminder{student: c.id, field: k.block, item: k.item, part: k.part}
}

// remindedOn are the fields that were reminded of on a day.
func remindedOn(ctx context.Context, db Querier, yearID string, today time.Time) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT coalesce(student_id::text, '') || field_id::text || coalesce(item_id::text, '') || part FROM year_report_reminders WHERE academic_year_id = $1::uuid AND reminded_on = $2::date`,
		yearID, iso(today))
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var key string
	_, err = pgx.ForEachRow(rows, []any{&key}, func() error { out[key] = true; return nil })
	return out, err
}

// untilWords is the day of a notice, ", bis 31.05.2027"; "" for none.
func untilWords(l i18n.Locale, day string) string {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return i18n.T(l, i18n.NoticeYearReportUntil, map[string]string{"date": at.Format("02.01.2006")})
}

// ownWork renders a notice about the reader's own work: the text, and the one for a single thing.
func ownWork(link string, one, many i18n.Key) notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		key := many
		if v.Params.Before == "1" {
			key = one
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearReport, nil), Link: link,
			What: i18n.T(l, key, map[string]string{"name": v.Params.Subject, "n": v.Params.Before, "until": untilWords(l, v.Params.After)})}
	}}
}

// tellOwn adds a notice about her own work for each person.
func tellOwn(ctx context.Context, tx pgx.Tx, batch *notify.Batch, kind string, params notify.Params, who []person) error {
	for _, p := range who {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: p.id, Params: params}, p.id); err != nil {
			return err
		}
	}
	return nil
}

func nameOf(ctx context.Context, db Querier, userID string) (name string, err error) {
	err = db.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, userID).Scan(&name)
	return name, err
}

// RemindYearReportField tells the people of a field that somebody waits for it, once a day.
func (s *Reports) RemindYearReportField(ctx context.Context, req *learningv1.RemindYearReportFieldRequest) (*learningv1.RemindYearReportFieldResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.RemindYearReportFieldResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemindYearReportField", out, func(tx pgx.Tx, now time.Time) error {
		v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
		today := dayOf(now)
		switch {
		case err != nil:
			return err
		case !v.rights.coach:
			return errDenied
		case v.final:
			return errFinished
		case today.Before(v.template.opensOn):
			return errNotOpen // nobody could write it yet
		}
		k := keyFrom(req.GetKey())
		parts := v.template.parts(v.child, v.chapters, v.admins)
		i := slices.IndexFunc(parts, func(x part) bool { return x.field.key == k && !x.feedback })
		if i < 0 {
			return bad("field")
		}
		who := slices.DeleteFunc(slices.Clone(parts[i].who), func(x person) bool { return x.id == p.UserID })
		if len(who) == 0 {
			return bad("field")
		}
		r := reminderOf(v.child, k)
		tag, err := tx.Exec(ctx, `
			INSERT INTO year_report_reminders (student_id, academic_year_id, field_id, item_id, part, reminded_on, reminded_by)
			VALUES (NULLIF($1, '')::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, $5, $6::date, $7::uuid) ON CONFLICT DO NOTHING`, r.student, v.year.id, r.field, r.item, r.part, iso(today), p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return status.Error(codes.FailedPrecondition, "already_reminded")
		}
		name, err := nameOf(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		if err := tellOwn(ctx, tx, batch, KindReminded, notify.Params{Subject: name, After: dayWords(v.template.stages[parts[i].stage].due)}, who); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		out.People = int32(len(who))
		return reportChanged(ctx, tx, now, v.template.id, v.child.id, v.year.id, now.UnixMilli())
	})
	if err != nil {
		return nil, s.done("reminding of a field", err)
	}
	return out, nil
}
