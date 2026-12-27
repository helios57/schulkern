package letters

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindSent tells a guardian that the school sent her a letter: it says neither which nor about whom. It belongs to the topic of the documents, for which she chooses
// how the email comes.
const KindSent = papers.Category + ".school_letter"

// NewService returns the service; data is the directory of what the school keeps about a child, wake starts the job runner after a commit.
func NewService(pool command.DB, c clock.Clock, log *slog.Logger, keys *crypto.Keys, data *childdata.Directory, wake func()) *Service {
	return &Service{clock: c, keys: keys, data: data, run: command.Runner{Feature: "letters", Pool: pool, Clock: c, Log: log, Wake: wake}}
}

// Register registers the text of the notice; papers.Register has named the topic.
func Register(notices *notify.Registry) {
	notify.RegisterTopic(KindSent, i18n.NoticeTopicDocuments)
	notices.Register(KindSent, notify.Renderer{AboutStudent: true, View: authz.RoleGuardian, Render: func(l i18n.Locale, _ notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, i18n.NoticeLetter, nil), Link: "/letters/mine"}
	}})
}

// longGone are the children who left so long ago that the school keeps their letters no longer on the day (attending.At, the rule of the documents of a child).
func longGone(ctx context.Context, tx pgx.Tx, years int, day time.Time) ([]string, error) {
	_, left, err := attending.At(ctx, tx, day)
	out := []string{}
	for id, x := range left {
		if !x.Since.AddDate(years, 0, 0).After(day) {
			out = append(out, id)
		}
	}
	return out, err
}

// Maintain deletes the trial children whose period is over, with their letters (DATA-MODEL §5, APPLICANT), the letters of the children who left long ago, and the
// signatures of whoever no longer belongs to the school leadership. The record of a trial child who is admitted holds the only address of her parents until a guardian
// has one: it stays while she waits for her year and as long as nobody has an address, but not longer than her letters, and not for one whose entry was taken back.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		today := command.Today(now)
		var years int
		if err := tx.QueryRow(ctx, `SELECT letter_years FROM letter_settings`).Scan(&years); err != nil {
			return err
		}
		old, err := longGone(ctx, tx, years, today)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			DELETE FROM trial_children t USING letter_settings s WHERE (t.last_day + make_interval(months => s.trial_months))::date <= $1::date
			  AND (t.student_id IS NULL OR t.student_id = ANY($2::uuid[]) OR NOT EXISTS (SELECT 1 FROM student_entries e WHERE e.student_id = t.student_id)
			       AND (`+people.AddressKnown("t.student_id", "$1")+` OR NOT EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = t.student_id)))
			RETURNING t.trial_child_id::text, t.student_id IS NOT NULL`, command.ISO(today), old)
		if err != nil {
			return err
		}
		var id string
		var enrolled bool
		var gone []string
		if _, err := pgx.ForEachRow(rows, []any{&id, &enrolled}, func() error {
			if !enrolled { // of a student nothing goes but what stands with her anyway
				gone = append(gone, id)
			}
			return nil
		}); err != nil {
			return err
		}
		for _, id := range gone {
			if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.TrialChildChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: id, Field: "trial_over"}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM letter_signatures g USING users u WHERE u.user_id = g.user_id AND (roles_at(u.user_id, u.roles, $1) & $2 = 0 OR u.status = 'LOCKED')`,
			now, int32(authz.RoleSchoolAdmin)); err != nil {
			return err
		}
		if rows, err = tx.Query(ctx, `WITH gone AS (DELETE FROM letters WHERE student_id = ANY($1::uuid[]) RETURNING student_id) SELECT DISTINCT student_id::text FROM gone`, old); err != nil {
			return err
		}
		left, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range left {
			if err := (about{student: id}).logs(ctx, tx, now, session.Principal{}, "letter_over", ""); err != nil {
				return err
			}
		}
		if len(gone)+len(left) == 0 {
			return nil
		}
		return changed(ctx, tx, now)
	})
}
