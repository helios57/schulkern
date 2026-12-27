package papers

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RegisterJobs registers the job and queues it for the next morning.
func (s *Service) RegisterJobs(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobDaily, s.daily)
	return s.tomorrow(ctx, s.pool)
}

// tomorrow queues the job for seven o'clock, today's if that is still to come.
func (s *Service) tomorrow(ctx context.Context, db jobs.DB) error {
	now := s.clock.Now()
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), 7, 0, 0, 0, clock.Zurich)
	if !at.After(now) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, 7, 0, 0, 0, clock.Zurich)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobDaily, RunAt: at, IdempotencyKey: JobDaily + ":" + at.Format(time.DateOnly)})
}

// Maintain deletes for good what was in the bin for BinDays, in the night after the day that stood there, and what the school keeps no longer of whoever has left (DATA-MODEL §5).
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, sd := range sides {
			if err := sd.maintain(ctx, tx, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (sd *side) maintain(ctx context.Context, tx pgx.Tx, now time.Time) error {
	today := command.Today(now)
	if err := sd.store.Empty(ctx, tx, now, today.AddDate(0, 0, -BinDays-1)); err != nil {
		return err
	}
	kinds, err := readKinds(ctx, tx, sd.about, "")
	if err != nil {
		return err
	}
	left, err := sd.gone(ctx, tx, now)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		if k.kept == nil {
			continue
		}
		// Only whom there is something of is locked and written about.
		rows, err := tx.Query(ctx, `
			SELECT `+sd.id()+`::text FROM `+sd.store.Sealed.Table+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[])
			UNION SELECT `+sd.id()+`::text FROM `+sd.marks+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[]) ORDER BY 1`, k.id, over(left, *k.kept, today))
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			continue
		}
		if err := sd.lock(ctx, tx, ids...); err != nil {
			return err
		}
		if err := sd.store.ClearKind(ctx, tx, now, k.id, ids); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+sd.marks+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[])`, k.id, ids); err != nil {
			return err
		}
		for _, id := range ids {
			if err := logs(ctx, tx, now, session.Principal{}, sight{role: "SYSTEM"}, who{sd, id}, accesslog.Delete, purposeRetention, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func day(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// readKinds reads the kinds by name: of whom, "" for both, and one of them, "" for all.
func readKinds(ctx context.Context, tx pgx.Tx, about, id string) ([]kind, error) {
	rows, err := tx.Query(ctx, `
		SELECT k.about, k.kind_id::text, k.name, k.required, k.paper_ok, k.archive, k.bin, k.internal, k.coach_reads, k.team_reads, k.only_people, k.stopped, k.frequency, k.office,
		       coalesce(k.every_years, 0), k.warn_days, k.kept_years, k.notice_text, k.notice_name, k.notice_type, coalesce(k.notice_sha256, ''), k.send_on, k.due_on, coalesce(k.remind_days, 0),
		       k.hinted_on, k.sent_at, k.reminded_on, k.overdue_on, k.row_version, 
		       (SELECT count(*) FROM student_documents d WHERE d.kind_id = k.kind_id) + (SELECT count(*) FROM staff_documents d WHERE d.kind_id = k.kind_id),
		       ARRAY(SELECT s.site_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.site_id IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.level_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.level_id IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.grade::integer FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.grade IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.class_name FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.class_name IS NOT NULL ORDER BY 1),
		       ARRAY(SELECT s.student_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.student_id IS NOT NULL ORDER BY 1),
		       coalesce((SELECT bit_or(s.role) FROM document_kind_scopes s WHERE s.kind_id = k.kind_id), 0),
		       ARRAY(SELECT s.user_id::text FROM document_kind_scopes s WHERE s.kind_id = k.kind_id AND s.user_id IS NOT NULL ORDER BY 1)
		FROM document_kinds k WHERE ($1 = '' OR k.about = $1) AND ($2 = '' OR k.kind_id::text = $2) ORDER BY lower(k.name), k.kind_id`, about, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (k kind, err error) {
		var send, due, hinted, sent, reminded, overdue *time.Time
		var roles int32
		l := &k.letter
		err = r.Scan(&about, &k.id, &k.name, &k.required, &k.paper, &k.archive, &k.bin, &k.internal, &k.coachReads, &k.teamReads, &k.onlyPeople, &k.stopped, &k.frequency, &k.office,
			&k.years, &k.warnDays, &k.kept, &l.text, &l.name, &l.kind, &l.file, &send, &due, &l.remindDays, &hinted, &sent, &reminded, &overdue, &k.version, &k.documents,
			&k.sites, &k.levels, &k.grades, &k.classes, &k.students, &roles, &k.users)
		l.sendOn, l.dueOn, l.hintedOn, l.sentAt, l.remindedOn, l.overdueOn = day(send), day(due), day(hinted), day(sent), day(reminded), day(overdue)
		if k.roles, k.side = authz.Role(roles), children; about == team.about {
			k.side = team
		}
		return k, err
	})
}

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicDocuments)
	add := func(kind string, r notify.Renderer, key i18n.Key, link func(v notify.View) string) {
		notify.RegisterTopic(kind, i18n.NoticeTopicDocuments)
		r.Render = func(l i18n.Locale, v notify.View) notify.Text {
			with := map[string]string{}
			if r.AboutStudent {
				with["student"] = v.Student.Name()
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, key, with), Link: link(v)}
		}
		notices.Register(kind, r)
	}
	to := func(page string) func(notify.View) string { return func(notify.View) string { return page } }
	add(KindSent, notify.Renderer{AboutStudent: true, View: authz.Office}, i18n.NoticeSchoolDocumentSent, func(v notify.View) string { return "/papers/of/" + v.SubjectID })
	add(ofTeam(KindSent), notify.Renderer{View: authz.Office}, i18n.NoticeTeamDocumentSent, to(teamPage+"?waiting=1"))
	for kind, keys := range map[string][2]i18n.Key{
		KindReturned: {i18n.NoticeSchoolDocumentReturned, i18n.NoticeTeamDocumentReturned},
		KindRemoved:  {i18n.NoticeSchoolDocumentRemoved, i18n.NoticeTeamDocumentRemoved},
		KindLetter:   {i18n.NoticeSchoolDocumentLetter, i18n.NoticeTeamDocumentLetter},
		KindReminder: {i18n.NoticeSchoolDocumentReminder, i18n.NoticeTeamDocumentReminder},
		KindExpires:  {i18n.NoticeSchoolDocumentExpires, i18n.NoticeTeamDocumentExpires},
	} {
		add(kind, notify.Renderer{AboutStudent: true}, keys[0], to(ownPage))
		add(ofTeam(kind), notify.Renderer{View: authz.StaffRoles}, keys[1], to(ownPage))
	}
	for kind, keys := range map[string][2]i18n.Key{
		KindDue:     {i18n.NoticeSchoolDocumentDue, i18n.NoticeTeamDocumentDue},
		KindOverdue: {i18n.NoticeSchoolDocumentOverdue, i18n.NoticeTeamDocumentOverdue},
		KindEnding:  {i18n.NoticeSchoolDocumentEnding, i18n.NoticeTeamDocumentEnding},
	} {
		add(kind, notify.Renderer{View: authz.Office}, keys[0], to(listPage))
		add(ofTeam(kind), notify.Renderer{View: authz.Office}, keys[1], to(teamPage))
	}
}

// NewService returns the service; data knows the documents that a feature keeps itself, wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, blobs *blob.Store, data *childdata.Directory, wake func()) *Service {
	return &Service{pool: pool, clock: c, log: log, keys: keys, blobs: blobs, data: data, run: command.Runner{Feature: "papers", Pool: pool, Clock: c, Log: log, Wake: wake}}
}

// WithPerson says who sends an upload.
func (s *Service) WithPerson(person func(r *http.Request) (session.Principal, bool)) *Service {
	s.person = person
	return s
}

// id is the column that names the person.
func (sd *side) id() string { return sd.store.Sealed.ID }

// gone are the people who have left, with the first day on which they were not there any more (attending.At, people.TeamAt).
func (sd *side) gone(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	if sd == children {
		_, left, err := attending.At(ctx, tx, command.Today(now))
		for id, x := range left {
			out[id] = x.Since
		}
		return out, err
	}
	all, err := people.TeamAt(ctx, tx, now)
	for id, m := range all {
		if !m.Since.IsZero() {
			out[id] = m.Since
		}
	}
	return out, err
}

// over are the people who left so long ago that the school keeps what is kept for that many years no longer on the day.
func over(left map[string]time.Time, years int, day time.Time) []string {
	out := []string{}
	for id, since := range left {
		if !since.AddDate(years, 0, 0).After(day) {
			out = append(out, id)
		}
	}
	return out
}

// Routes mounts the uploads.
func (s *Service) Routes(handle func(pattern string, h http.Handler)) {
	own := http.NewCrossOriginProtection()
	handle("POST "+Path, own.Handler(s.upload(func(r *http.Request, p session.Principal, name string, body io.Reader) (who, error) {
		q := r.URL.Query()
		id, err := named(q.Get("student"), q.Get("user"))
		if err != nil {
			return who{}, err
		}
		f := sent{who: id, name: name}
		if f.kind, err = canonical(q.Get("kind"), "kind"); err != nil {
			return id, err
		}
		for key, to := range map[string]*time.Time{"until": &f.until, "day": &f.day} {
			if q.Get(key) == "" {
				continue
			}
			if *to, err = time.Parse(time.DateOnly, q.Get(key)); err != nil {
				return id, errDay
			}
		}
		return id, s.take(r.Context(), p, f, body)
	})))
	handle("POST "+LetterPath, own.Handler(s.upload(func(r *http.Request, p session.Principal, name string, body io.Reader) (who, error) {
		id, err := canonical(r.URL.Query().Get("kind"), "kind")
		if err != nil {
			return who{}, err
		}
		return who{}, s.takeLetter(r.Context(), p, id, name, body)
	})))
}
