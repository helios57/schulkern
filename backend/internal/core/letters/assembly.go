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
	"github.com/helios57/schulkern/backend/internal/core/jobs"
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

// KindPrepared tells the office that the confirmations for the communes wait to be checked; it belongs to the same topic and names nobody.
const KindPrepared = papers.Category + ".confirmations_ready"

// The jobs of the confirmations: the look of each morning at the day of the preparation (only while the school has set one), and the email of a sending.
const (
	JobCommuneDay  = "letters.commune_day"
	JobCommuneMail = "letters.commune_mail"
	morning        = 6
)

// NewService returns the service; data is the directory of what the school keeps about a child, wake starts the job runner after a commit.
func NewService(pool command.DB, c clock.Clock, log *slog.Logger, keys *crypto.Keys, data *childdata.Directory, wake func()) *Service {
	return &Service{clock: c, keys: keys, data: data, run: command.Runner{Feature: "letters", Pool: pool, Clock: c, Log: log, Wake: wake}}
}

// WithMail lets the emails to the communes go out through the mailer. Without it, which is what an installation starts with, no call and no job sends one (REQ-CUST-COMM-037).
func (s *Service) WithMail(m notify.Mailer) *Service {
	s.mail = m
	return s
}

// Communes returns the service of the communes, and puts the commune of a child into the directory of her data.
func (s *Service) Communes() *Communes {
	s.data.AddSource(communeField)
	return &Communes{Service: s}
}

// Start registers the jobs and plans the next morning.
func (s *Service) Start(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobCommuneMail, s.mailJob)
	r.Register(JobCommuneDay, func(ctx context.Context, _ jobs.Job) error {
		return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
			now := s.clock.Now()
			rules, err := readRules(ctx, tx, true)
			if err == nil {
				err = s.prepare(ctx, tx, now, rules)
			}
			if err != nil {
				return err
			}
			return nextMorning(ctx, tx, now, rules)
		}))
	})
	return pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		rules, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		return nextMorning(ctx, tx, s.clock.Now(), rules)
	})
}

// nextMorning plans the look of the next morning, while the school sends something to communes.
func nextMorning(ctx context.Context, tx pgx.Tx, now time.Time, r rules) error {
	if !r.on() {
		return nil
	}
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), morning, 0, 0, 0, clock.Zurich)
	if !at.After(z) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, morning, 0, 0, 0, clock.Zurich)
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobCommuneDay, RunAt: at, IdempotencyKey: JobCommuneDay + ":" + at.Format(time.DateOnly)})
}

// officeOf are the active accounts of the office.
func officeOf(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.Office), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Register registers the texts of the notices; papers.Register has named the topic.
func Register(notices *notify.Registry) {
	notify.RegisterTopic(KindSent, i18n.NoticeTopicDocuments)
	notify.RegisterTopic(KindPrepared, i18n.NoticeTopicDocuments)
	notices.Register(KindPrepared, notify.Renderer{View: authz.Office, Render: func(l i18n.Locale, _ notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, i18n.NoticeConfirmations, nil), Link: "/letters/confirmations"}
	}})
	notices.Register(KindSent, notify.Renderer{AboutStudent: true, View: authz.RoleGuardian, Render: func(l i18n.Locale, _ notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, i18n.NoticeLetter, nil), Link: "/letters/mine"}
	}})
}

// over says of the children who have left (attending.At, the rule of the documents of a child) which letters the school keeps no longer on the day, and which children left
// longer ago than the years. The years of a letter begin with the later of two days, when she had left and when it was written; and whatever the years say, a letter
// stays 30 days after it was written or sent, so that the family can open it. A letter for a commune, and its copies, stay until the commune has it.
func over(ctx context.Context, tx pgx.Tx, years int, day time.Time) (letters, children []string, err error) {
	_, left, err := attending.At(ctx, tx, day)
	if err != nil {
		return nil, nil, err
	}
	children = []string{}
	var ids, since []string
	for id, x := range left {
		ids, since = append(ids, id), append(since, command.ISO(x.Since))
		if !x.Since.AddDate(years, 0, 0).After(day) {
			children = append(children, id)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT l.letter_id::text FROM unnest($1::uuid[], $2::date[]) g (student_id, since) JOIN letters l USING (student_id)
		CROSS JOIN LATERAL (SELECT (l.written_at AT TIME ZONE 'Europe/Zurich')::date AS written, (max(r.sent_at) AT TIME ZONE 'Europe/Zurich')::date AS sent
		                    FROM letter_recipients r WHERE r.letter_id = l.letter_id) d
		WHERE NOT EXISTS (SELECT 1 FROM commune_confirmations c JOIN commune_sendings s USING (sending_id) WHERE c.confirmation_id = l.confirmation_id AND s.state NOT IN ('SENT', 'BY_HAND'))
		  AND greatest((greatest(g.since, d.written) + make_interval(years => $3))::date, d.written + 30, d.sent + 30) <= $4::date`, ids, since, years, command.ISO(day))
	if err != nil {
		return nil, nil, err
	}
	letters, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return letters, children, err
}

// Maintain deletes the trial children whose period is over, with their letters (DATA-MODEL §5, APPLICANT), the letters of the children who left long ago, and the
// signatures of whoever no longer belongs to the school leadership. The record of a trial child who is admitted holds the only address of her parents until a guardian
// has one: it stays while she waits for her year and as long as nobody has an address, but not longer than the last of her letters, and not for one whose entry was taken back.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		today := command.Today(now)
		// What the office decided about the confirmations goes after two years: none of them can be due again by then (dueNow).
		for _, sql := range []string{`DELETE FROM commune_sendings WHERE finished_at < $1 AND state NOT IN ('QUEUED', 'SENDING')`,
			`DELETE FROM commune_confirmations WHERE sending_id IS NULL AND decided_at < $1`} {
			if _, err := tx.Exec(ctx, sql, now.AddDate(-2, 0, 0)); err != nil {
				return err
			}
		}
		var years int
		if err := tx.QueryRow(ctx, `SELECT letter_years FROM letter_settings`).Scan(&years); err != nil {
			return err
		}
		old, children, err := over(ctx, tx, years, today)
		if err != nil {
			return err
		}
		// A letter that is being sent at this moment holds its row: the next statement waits for it, and the one that deletes then sees that it was sent.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM letters WHERE letter_id = ANY($1::uuid[]) ORDER BY letter_id FOR UPDATE`, old); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `WITH gone AS (DELETE FROM letters l WHERE l.letter_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM letter_recipients r
			WHERE r.letter_id = l.letter_id AND (r.sent_at AT TIME ZONE 'Europe/Zurich')::date + 30 > $2::date) RETURNING l.student_id) SELECT DISTINCT student_id::text FROM gone`, old, command.ISO(today))
		if err != nil {
			return err
		}
		left, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			DELETE FROM trial_children t USING letter_settings s WHERE (t.last_day + make_interval(months => s.trial_months))::date <= $1::date
			  AND (t.student_id IS NULL OR t.student_id = ANY($2::uuid[]) AND NOT EXISTS (SELECT 1 FROM letters l WHERE l.student_id = t.student_id)
			       OR NOT EXISTS (SELECT 1 FROM student_entries e WHERE e.student_id = t.student_id)
			       AND (`+people.AddressKnown("t.student_id", "$1")+` OR NOT EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = t.student_id)))
			RETURNING t.trial_child_id::text, t.student_id IS NOT NULL`, command.ISO(today), children)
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
