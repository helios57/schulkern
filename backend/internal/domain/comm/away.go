package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A teacher who is away (slice 8A.4; REQ-CUST-COMM-014): from her first to her last day a colleague of her choice reads and answers what
// arrives for her, a family gets an automatic answer, and she herself is left in peace. Who reads is asked of seats (readers.go) whenever it
// counts, so the right begins and ends without a job; the jobs only move open pages and tell the two.

// absence is a time a teacher is away, with her stand-in ("" once that account is deleted). first and last are days, both included.
type absence struct {
	id, teacher, teacherName, delegate, delegateName, reply, locale string
	first, last, starts                                             time.Time
	version                                                         int64
}

const selectAbsence = `
	SELECT o.absence_id::text, o.user_id::text, t.first_name || ' ' || t.last_name, coalesce(o.delegate_user_id::text, ''), coalesce(d.first_name || ' ' || d.last_name, ''),
	       o.reply, t.preferred_locale, lower(o.period), upper(o.period) - 1, o.starts_at, o.row_version
	FROM out_of_office o JOIN users t ON t.user_id = o.user_id LEFT JOIN users d ON d.user_id = o.delegate_user_id`

// runningAt is the condition on the absences that hold at the instant $1 of the day $2.
const runningAt = ` WHERE o.starts_at <= $1::timestamptz AND upper(o.period) > $2::date`

func scanAbsence(r pgx.CollectableRow) (a absence, err error) {
	return a, r.Scan(&a.id, &a.teacher, &a.teacherName, &a.delegate, &a.delegateName, &a.reply, &a.locale, &a.first, &a.last, &a.starts, &a.version)
}

func absences(ctx context.Context, db querier, where string, args ...any) ([]absence, error) {
	rows, err := db.Query(ctx, selectAbsence+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanAbsence)
}

// absencesAt are those of the teachers who are away at an instant, by teacher.
func absencesAt(ctx context.Context, db querier, at time.Time, teachers []string) (map[string]absence, error) {
	out := map[string]absence{}
	if len(teachers) == 0 {
		return out, nil
	}
	list, err := absences(ctx, db, runningAt+` AND o.user_id = ANY($3::uuid[])`, at, iso(dayOf(at)), teachers)
	for _, a := range list {
		out[a.teacher] = a
	}
	return out, err
}

// over is the instant at which she is back.
func (a absence) over() time.Time { return midnight(a.last.AddDate(0, 0, 1)) }

func (a absence) days() string { return iso(a.first) + "|" + iso(a.last) }

func swiss(day time.Time) string { return day.Format("02.01.2006") }

// autoReply answers a message of a family in the name of a teacher who is away: in her own words when both read the same language, else in the
// school's words in the language of the family. A conversation gets one for an absence, and another one when a change of it makes the answer say
// something new. The family has it at once, the school with the message it answers.
func (s *Service) autoReply(ctx context.Context, tx pgx.Tx, now time.Time, t thread, question string, x seat) error {
	var locale, text string
	if err := tx.QueryRow(ctx, `SELECT u.preferred_locale, r.body FROM users u JOIN auto_replies r ON r.locale = u.preferred_locale WHERE u.user_id = $1::uuid`, t.familyUser).
		Scan(&locale, &text); err != nil {
		return err
	}
	if x.away.reply != "" && locale == x.away.locale {
		text = x.away.reply
	}
	text = strings.NewReplacer("{Datum}", swiss(x.away.last), "{Vertretung}", x.readerName).Replace(text)
	// One at a time in a conversation: two messages at once get one answer.
	var last string
	if _, err := tx.Exec(ctx, `SELECT 1 FROM threads WHERE thread_id = $1::uuid FOR NO KEY UPDATE`, t.id); err != nil {
		return err
	}
	err := tx.QueryRow(ctx, `SELECT body FROM messages WHERE thread_id = $1::uuid AND automatic AND absence_id = $2::uuid ORDER BY sent_at DESC, message_id DESC LIMIT 1`, t.id, x.away.id).Scan(&last)
	if (err != nil && !errors.Is(err, pgx.ErrNoRows)) || last == text {
		return err
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO messages (thread_id, author_user_id, from_family, body, sent_at, absence_id, automatic) VALUES ($1::uuid, $2::uuid, false, $3, $4, $5::uuid, true) RETURNING message_id::text`,
		t.id, x.teacher, text, now, x.away.id).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO message_deliveries (message_id, seat_user_id, user_id, deliver_at, told_at)
		SELECT $1::uuid, seat_user_id, user_id, deliver_at, $4::timestamptz FROM message_deliveries WHERE message_id = $2::uuid AND seat_user_id <> $3::uuid
		UNION ALL SELECT $1::uuid, $3::uuid, $3::uuid, $4::timestamptz, NULL`, id, question, t.familyUser, now); err != nil {
		return err
	}
	return s.deliver(ctx, tx, now, id, false)
}

const (
	// KindStandIn is told to the stand-in: a colleague chose her, changed the days or took it back (Subject the teacher, Before and After the
	// days as "2026-11-09|2026-11-12", After empty once taken back).
	KindStandIn = "comm.stand_in"
	// KindStandInOver is told to the stand-in and KindBack to the teacher when the last day is over (Subject the other one, After the days).
	KindStandInOver = "comm.stand_in_over"
	KindBack        = "comm.back"
	// KindDelegateAway is told to a teacher whose stand-in will be away herself in these days (Subject the stand-in, After her days).
	KindDelegateAway = "comm.delegate_away"
	// KindDelegateGone is told to a teacher whose stand-in cannot stand in any more, After the days of the absence; KindDelegateGoneOffice to the
	// office (Subject the teacher).
	KindDelegateGone       = "comm.delegate_gone"
	KindDelegateGoneOffice = "comm.delegate_gone_office"
	// KindWaits is told to a teacher who is away, once in an absence: a message waits for her, because her stand-in cannot read it.
	KindWaits = "comm.message_waits"
)

// absenceRenderers are the texts of the notices about absences.
func absenceRenderers() map[string]notify.Renderer {
	render := func(key func(p notify.Params) i18n.Key, link string) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			from, to := notify.DeputyDays(v.Params.After)
			before, until := notify.DeputyDays(v.Params.Before)
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicAbsence, nil), Link: link, What: i18n.T(l, key(v.Params), map[string]string{
				"name": v.Params.Subject, "from": from, "to": to, "before": before, "until": until})}
		}}
	}
	always := func(k i18n.Key) func(notify.Params) i18n.Key { return func(notify.Params) i18n.Key { return k } }
	return map[string]notify.Renderer{
		KindStandIn: render(func(p notify.Params) i18n.Key {
			switch {
			case p.After == "":
				return i18n.NoticeStandInRemoved
			case p.Before == "":
				return i18n.NoticeStandIn
			}
			return i18n.NoticeStandInChanged
		}, "/post/messages"),
		KindStandInOver:        render(always(i18n.NoticeStandInOver), "/post/messages"),
		KindBack:               render(always(i18n.NoticeBack), "/post/messages"),
		KindDelegateAway:       render(always(i18n.NoticeDelegateAway), "/account"),
		KindDelegateGone:       render(always(i18n.NoticeDelegateGone), "/account"),
		KindDelegateGoneOffice: render(always(i18n.NoticeDelegateGoneOffice), "/"),
		KindWaits:              render(always(i18n.NoticeWaits), "/account"),
	}
}

// tellOne writes a notice about the person's own account.
func tellOne(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, user string, params notify.Params) error {
	if user == "" {
		return nil
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: user, Params: params}, user); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// JobAbsence looks at an absence when it begins, when it is over, and the morning after; its payload is the ID as a protobuf StringValue.
const JobAbsence = "comm.absence"

func (a absence) schedule(ctx context.Context, tx pgx.Tx, now time.Time) error {
	for _, at := range []time.Time{a.starts, a.over(), a.over().Add(followHour * time.Hour)} {
		if at.Before(now) {
			continue
		}
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobAbsence, Payload: stringPayload(a.id), RunAt: at,
			IdempotencyKey: JobAbsence + ":" + a.id + ":" + at.UTC().Format(time.RFC3339)}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) absenceJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		s.Log.Error("comm: a job cannot be read", "class", "payload")
		return nil
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		list, err := absences(ctx, tx, ` WHERE o.absence_id = $1::uuid FOR UPDATE OF o`, id.GetValue())
		if err != nil || len(list) == 0 {
			return err
		}
		a := list[0]
		if now.Before(a.starts) {
			return nil // it was moved; the jobs of its new days come
		}
		// In the night only open pages follow; the two are told in the morning.
		if !now.Before(a.over().Add(followHour * time.Hour)) {
			tag, err := tx.Exec(ctx, `UPDATE out_of_office SET ended_told_at = $2 WHERE absence_id = $1::uuid AND ended_told_at IS NULL`, a.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if err := errors.Join(tellOne(ctx, tx, now, "", KindStandInOver, a.delegate, notify.Params{Subject: a.teacherName, After: a.days()}),
				tellOne(ctx, tx, now, "", KindBack, a.teacher, notify.Params{Subject: a.delegateName, After: a.days()})); err != nil {
				return err
			}
		}
		if err := s.delegatesGone(ctx, tx, now); err != nil {
			return err
		}
		return messagesFollow(ctx, tx, now, []string{a.teacher}, a.delegate)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

// notOver is the condition on the absences that are not over on the day $1.
const notOver = ` WHERE upper(o.period) > $1::date`

// delegatesGone tells every teacher whose stand-in cannot read any more (a locked or deleted account, no teacher any more), and the office,
// once; a stand-in who can again is as before.
func (s *Service) delegatesGone(ctx context.Context, tx pgx.Tx, now time.Time) error {
	const can = `EXISTS (SELECT 1 FROM users x WHERE x.user_id = o.delegate_user_id AND x.status = 'ACTIVE' AND roles_at(x.user_id, x.roles, $3) & $2 <> 0)`
	today, teacher := iso(dayOf(now)), int32(authz.RoleTeacher)
	if _, err := tx.Exec(ctx, `UPDATE out_of_office o SET gone_told_at = NULL`+notOver+` AND o.gone_told_at IS NOT NULL AND `+can, today, teacher, now); err != nil {
		return err
	}
	gone, err := column(ctx, tx, `UPDATE out_of_office o SET gone_told_at = $3`+notOver+` AND o.gone_told_at IS NULL AND NOT `+can+` RETURNING o.absence_id::text`, today, teacher, now)
	if err != nil || len(gone) == 0 {
		return err
	}
	list, err := absences(ctx, tx, ` WHERE o.absence_id = ANY($1::uuid[]) ORDER BY o.absence_id`, gone)
	if err != nil {
		return err
	}
	office, err := holders(ctx, tx, now, authz.RoleSecretary)
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := tellOne(ctx, tx, now, "", KindDelegateGone, a.teacher, notify.Params{After: a.days()}); err != nil {
			return err
		}
		for _, user := range office {
			if err := tellOne(ctx, tx, now, "", KindDelegateGoneOffice, user, notify.Params{Subject: a.teacherName, After: a.days()}); err != nil {
				return err
			}
		}
	}
	return nil
}

// coming are the absences of a teacher that are not over on the day.
func coming(ctx context.Context, db querier, day time.Time, teacher string) ([]absence, error) {
	return absences(ctx, db, notOver+` AND o.user_id = $2::uuid ORDER BY o.period`, iso(day), teacher)
}

// awayBetween are the absences of a stand-in that touch the days of the absence.
func (a absence) delegateAway(ctx context.Context, db querier) ([]absence, error) {
	return absences(ctx, db, ` WHERE o.user_id = NULLIF($1, '')::uuid AND o.period && daterange($2::date, $3::date, '[]') ORDER BY o.period`, a.delegate, iso(a.first), iso(a.last))
}

func outOfOffice(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, out *commv1.GetOutOfOfficeResponse) error {
	list, err := coming(ctx, tx, dayOf(now), p.UserID)
	if err != nil {
		return err
	}
	for _, a := range list {
		x := &commv1.Absence{Id: a.id, Version: a.version, FirstDay: wireDay(&a.first), LastDay: wireDay(&a.last), DelegateId: a.delegate, DelegateName: a.delegateName, Reply: a.reply}
		can, err := activeTeachers(ctx, tx, now, []string{a.delegate}[:min(1, len(a.delegate))])
		if err != nil {
			return err
		}
		theirs, err := a.delegateAway(ctx, tx)
		if err != nil {
			return err
		}
		x.DelegateGone = len(can) == 0
		if !x.DelegateGone && len(theirs) > 0 {
			x.DelegateAwayFrom, x.DelegateAwayUntil = wireDay(&theirs[0].first), wireDay(&theirs[0].last)
		}
		out.Absences = append(out.Absences, x)
	}
	if out.Teachers, err = options(ctx, tx, `
		SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> $2::uuid ORDER BY last_name, first_name, user_id`,
		int32(authz.RoleTeacher), p.UserID); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `SELECT r.body FROM users u JOIN auto_replies r ON r.locale = u.preferred_locale WHERE u.user_id = $1::uuid`, p.UserID).Scan(&out.SchoolReply)
}

// GetOutOfOffice reads the caller's absences that run or come, and who can stand in for her.
func (s MessageService) GetOutOfOffice(ctx context.Context, _ *commv1.GetOutOfOfficeRequest) (*commv1.GetOutOfOfficeResponse, error) {
	out := &commv1.GetOutOfOfficeResponse{}
	return out, s.read(ctx, "reading an absence", func(tx pgx.Tx, p session.Principal, now time.Time) error { return outOfOffice(ctx, tx, p, now, out) })
}

// longest is how many days an absence has at most.
const longest = 400

// parse checks an absence the caller enters; old is the one it changes.
func (a *absence) parse(ctx context.Context, tx pgx.Tx, now time.Time, in *commv1.Absence, old *absence) error {
	var ok1, ok2 bool
	today := dayOf(now)
	a.first, ok1 = parseDay(in.GetFirstDay())
	a.last, ok2 = parseDay(in.GetLastDay())
	switch {
	case !ok1 || (a.first.Before(today) && (old == nil || !a.first.Equal(old.first))):
		return invalid("first_day")
	case !ok2 || a.last.Before(a.first) || a.last.Before(today) || a.last.Sub(a.first) > longest*24*time.Hour:
		return invalid("last_day")
	}
	if a.reply = paragraphs(in.GetReply()); tooLong(a.reply, MaxMessage) {
		return invalid("reply")
	}
	if !isUUID(in.GetDelegateId()) || in.GetDelegateId() == a.teacher {
		return invalid("delegate_id")
	}
	a.delegate = in.GetDelegateId()
	can, err := activeTeachers(ctx, tx, now, []string{a.delegate})
	if err != nil {
		return err
	}
	if a.delegateName = can[a.delegate]; a.delegateName == "" {
		return invalid("delegate_id")
	}
	var taken bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM out_of_office WHERE user_id = $1::uuid AND period && daterange($2::date, $3::date, '[]') AND absence_id <> $4::uuid)`,
		a.teacher, iso(a.first), iso(a.last), a.id).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return invalid("overlap")
	}
	// One that runs with the same stand-in goes on; every other one begins anew, and she reads nothing from before.
	a.starts = midnight(a.first)
	if a.starts.Before(now) {
		a.starts = now
	}
	if old != nil && !old.starts.After(now) && !a.first.After(today) && old.delegate == a.delegate {
		a.starts = old.starts
	}
	return nil
}

// SetOutOfOffice enters, changes or ends an absence of the caller and tells her stand-in.
func (s MessageService) SetOutOfOffice(ctx context.Context, req *commv1.SetOutOfOfficeRequest) (*commv1.SetOutOfOfficeResponse, error) {
	out := &commv1.SetOutOfOfficeResponse{}
	again := func(tx pgx.Tx, p session.Principal, now time.Time) error {
		out.OutOfOffice = &commv1.GetOutOfOfficeResponse{}
		return outOfOffice(ctx, tx, p, now, out.OutOfOffice)
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SetOutOfOffice", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		// One change of any absence at a time, and none while a message is planned by another one.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('comm.out_of_office'))`); err != nil {
			return err
		}
		in := req.GetAbsence()
		mine, err := coming(ctx, tx, dayOf(now), p.UserID)
		if err != nil {
			return err
		}
		var old, next *absence
		if in.GetId() != "" {
			i := slices.IndexFunc(mine, func(a absence) bool { return a.id == in.GetId() && a.version == in.GetVersion() })
			if i < 0 {
				return errStale()
			}
			old = &mine[i]
		}
		if !req.GetRemove() {
			next = &absence{teacher: p.UserID, id: noID}
			if old != nil {
				next.id = old.id
			}
			if err := next.parse(ctx, tx, now, in, old); err != nil {
				return err
			}
			if next.teacherName, err = nameOf(ctx, tx, p.UserID); err != nil {
				return err
			}
			theirs, err := next.delegateAway(ctx, tx)
			if err != nil {
				return err
			}
			if len(theirs) > 0 && !req.GetAnyway() {
				// Nothing is stored until she reads that messages would wait in these days.
				out.DelegateAway = &commv1.Absence{FirstDay: wireDay(&theirs[0].first), LastDay: wireDay(&theirs[0].last), DelegateId: next.delegate, DelegateName: next.delegateName}
				return errors.Join(again(tx, p, now), errAsk)
			}
		}
		if err := storeAbsence(ctx, tx, now, old, next); err != nil {
			return err
		}
		if err := s.absenceTold(ctx, tx, now, p, old, next); err != nil {
			return err
		}
		if err := s.replan(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		return again(tx, p, now)
	}, again)
}

// noID is the ID of a record that is not stored yet.
const noID = "00000000-0000-0000-0000-000000000000"

func nameOf(ctx context.Context, db querier, user string) (name string, err error) {
	err = db.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, user).Scan(&name)
	return name, err
}

// storeAbsence replaces the old absence by the next one. One that is taken back ends with yesterday, or if it began today never was.
func storeAbsence(ctx context.Context, tx pgx.Tx, now time.Time, old, next *absence) error {
	today := dayOf(now)
	switch {
	case next == nil && old == nil:
		return nil
	case next == nil && old.first.Before(today):
		_, err := tx.Exec(ctx, `UPDATE out_of_office SET period = daterange(lower(period), $2::date), row_version = nextval('out_of_office_version'), ended_told_at = $3 WHERE absence_id = $1::uuid`, old.id, iso(today), now)
		return err
	case next == nil:
		_, err := tx.Exec(ctx, `DELETE FROM out_of_office WHERE absence_id = $1::uuid`, old.id)
		return err
	case old == nil:
		if err := tx.QueryRow(ctx, `
			INSERT INTO out_of_office (user_id, period, starts_at, delegate_user_id, reply) VALUES ($1::uuid, daterange($2::date, $3::date, '[]'), $4, $5::uuid, $6) RETURNING absence_id::text`,
			next.teacher, iso(next.first), iso(next.last), next.starts, next.delegate, next.reply).Scan(&next.id); err != nil {
			return err
		}
	default:
		if _, err := tx.Exec(ctx, `
			UPDATE out_of_office SET period = daterange($2::date, $3::date, '[]'), starts_at = $4, delegate_user_id = $5::uuid, reply = $6,
			       waits_told_at = NULL, gone_told_at = NULL, row_version = nextval('out_of_office_version') WHERE absence_id = $1::uuid`,
			next.id, iso(next.first), iso(next.last), next.starts, next.delegate, next.reply); err != nil {
			return err
		}
	}
	return next.schedule(ctx, tx, now)
}

// absenceTold tells the stand-ins, the audit trail and the open pages what changed, and whoever counts on the caller in these days.
func (s *Service) absenceTold(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, old, next *absence) error {
	text := func(a *absence) string {
		if a == nil {
			return ""
		}
		return a.days() + " " + a.delegateName
	}
	if text(old) == text(next) {
		return nil
	}
	var follow []string
	if old != nil {
		follow = append(follow, old.delegate)
		if next == nil || next.delegate != old.delegate {
			if err := tellOne(ctx, tx, now, p.UserID, KindStandIn, old.delegate, notify.Params{Subject: old.teacherName, Before: old.days()}); err != nil {
				return err
			}
		}
	}
	if next != nil {
		follow = append(follow, next.delegate)
		params := notify.Params{Subject: next.teacherName, After: next.days()}
		if old != nil && old.delegate == next.delegate {
			params.Before = old.days()
		}
		if err := tellOne(ctx, tx, now, p.UserID, KindStandIn, next.delegate, params); err != nil {
			return err
		}
		counting, err := column(ctx, tx, `SELECT DISTINCT user_id::text FROM out_of_office WHERE delegate_user_id = $1::uuid AND period && daterange($2::date, $3::date, '[]') ORDER BY 1`,
			p.UserID, iso(next.first), iso(next.last))
		if err != nil {
			return err
		}
		for _, teacher := range counting {
			if err := tellOne(ctx, tx, now, p.UserID, KindDelegateAway, teacher, notify.Params{Subject: next.teacherName, After: next.days()}); err != nil {
				return err
			}
		}
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindStaff, SubjectID: p.UserID, Field: "out_of_office", Before: text(old), After: text(next)}); err != nil {
		return err
	}
	return messagesFollow(ctx, tx, now, []string{p.UserID}, slices.DeleteFunc(follow, func(id string) bool { return id == "" })...)
}
