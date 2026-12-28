package ical

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Office is the calendar of another person from the office (OfficeCalendarService, slice 5A.4; REQ-CUST-COMM-009, UJ-17.S44):
// the same calendars and the same subscriptions as the person's own. The subscription of a student without a login belongs
// to the student; it goes to her account when she gets one (trigger ical_feeds_follow_account).
type Office struct {
	corev1.UnimplementedOfficeCalendarServiceServer
	calendars *Service
	wake      func()
}

// NewOffice returns the service; wake starts the job runner after a commit (the neutral emails of a renewed link).
func NewOffice(calendars *Service, wake func()) *Office {
	return &Office{calendars: calendars, wake: wake}
}

// person is whose calendar it is. user is "" for a student without a login.
type person struct {
	group         corev1.CalendarGroup
	id, user      string
	name, class   string
	grade         int32
	since         *time.Time
	kind          accountv1.CalendarKind
	studentRecord string // the student's ID; "" for a teacher
	locked        bool   // the account is locked: a link would answer 404
	enrolled      bool   // a teacher, or a student who has not left (Service.hasLeft)
}

func (p person) proto() *corev1.PersonCalendar {
	out := &corev1.PersonCalendar{PersonId: p.id, Name: p.name, ClassName: p.class, Grade: p.grade, Active: p.since != nil,
		Locked: p.locked, Enrolled: p.enrolled}
	if p.since != nil {
		out.Since = timestamppb.New(*p.since)
	}
	return out
}

func (p person) scope() scope { return scope{ok: true, student: p.studentRecord} }

const teachersSQL = `
	SELECT u.user_id::text, u.user_id::text, u.first_name || ' ' || u.last_name, '', 0, coalesce(f.renewed_at, f.created_at),
	       u.status = 'LOCKED', true
	FROM users u LEFT JOIN ical_feeds f ON f.user_id = u.user_id AND f.kind = 'TEACHER'
	WHERE u.roles & $1 <> 0 AND ($2 = '' OR u.user_id = NULLIF($2, '')::uuid)
	ORDER BY u.last_name, u.first_name, u.user_id`

// The students who have not left ($3 is today, $4 and $5 are who is at the school and the day whose class is hers, attending.At) with that class, else the coming
// one; and whoever else still has a link: the office can always replace it, so the old one stays dead when she
// comes back.
const studentsSQL = `
	SELECT s.student_id::text, coalesce(s.user_id::text, ''), s.first_name || ' ' || s.last_name, coalesce(e.name, ''),
	       coalesce(e.grade, 0), coalesce(f.renewed_at, f.created_at), coalesce(u.status = 'LOCKED', false), e.name IS NOT NULL
	FROM students s
	LEFT JOIN users u ON u.user_id = s.user_id
	LEFT JOIN LATERAL (
		SELECT c.name, x.grade FROM student_enrollments x JOIN classes c USING (class_id) LEFT JOIN unnest($4::uuid[], $5::date[]) h (id, day) ON h.id = x.student_id
		WHERE x.student_id = s.student_id AND (x.active_period @> h.day OR lower(x.active_period) > $3::date)
		ORDER BY lower(x.active_period) LIMIT 1) e ON true
	LEFT JOIN ical_feeds f ON f.kind = 'STUDENT' AND (f.student_id = s.student_id OR f.user_id = s.user_id)
	WHERE $1::int IS NOT NULL AND ($2 = '' OR s.student_id = NULLIF($2, '')::uuid) AND (e.name IS NOT NULL OR f.feed_id IS NOT NULL)
	ORDER BY s.last_name, s.first_name, s.student_id`

// read lists the people of a group; with an ID only that one.
func (o *Office) read(ctx context.Context, db people.Querier, group corev1.CalendarGroup, id string) ([]person, error) {
	sql := teachersSQL
	if group == corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS {
		sql = studentsSQL
	}
	today := day(o.calendars.clock.Now())
	args := []any{int32(authz.RoleTeacher), id}
	if group == corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS {
		var only []string
		if id != "" {
			only = []string{id}
		}
		here, _, err := attending.At(ctx, db, today, only...)
		if err != nil {
			return nil, err
		}
		ids, days := attending.Days(here)
		args = append(args, today.Format(time.DateOnly), ids, days)
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (person, error) {
		p := person{group: group, kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER}
		err := r.Scan(&p.id, &p.user, &p.name, &p.class, &p.grade, &p.since, &p.locked, &p.enrolled)
		if group == corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS {
			p.kind, p.studentRecord = accountv1.CalendarKind_CALENDAR_KIND_STUDENT, p.id
		}
		return p, err
	})
}

func validGroup(g corev1.CalendarGroup) bool {
	return g == corev1.CalendarGroup_CALENDAR_GROUP_TEACHERS || g == corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS
}

var errNoPerson = status.Error(codes.NotFound, "person")

// one is the person of a request; NOT_FOUND "person" for someone who is not in the group.
func (o *Office) one(ctx context.Context, db people.Querier, group corev1.CalendarGroup, id string) (person, error) {
	if !validGroup(group) {
		return person{}, status.Error(codes.InvalidArgument, "group")
	}
	if _, err := uuid.Parse(id); err != nil {
		return person{}, errNoPerson
	}
	got, err := o.read(ctx, db, group, id)
	if err != nil {
		return person{}, err
	}
	if len(got) == 0 {
		return person{}, errNoPerson
	}
	return got[0], nil
}

// demo reports whether the call comes from a demo visitor: the visitors share the persona's account and see each other's
// people, so one would hold a link another one renews (as for the own links).
func (o *Office) demo(ctx context.Context, p session.Principal) (demo bool, err error) {
	err = o.calendars.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE session_id = NULLIF($1, '')::uuid AND method = 'DEMO')`, p.SessionID).Scan(&demo)
	return demo, err
}

// answer passes a status on and hides everything else.
func (o *Office) answer(what string, err error) error {
	if _, ok := status.FromError(err); ok {
		return err
	}
	return o.calendars.internal(what, err)
}

// ListPersonCalendars lists the people of a group.
func (o *Office) ListPersonCalendars(ctx context.Context, req *corev1.ListPersonCalendarsRequest) (*corev1.ListPersonCalendarsResponse, error) {
	p, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if !validGroup(req.GetGroup()) {
		return nil, status.Error(codes.InvalidArgument, "group")
	}
	out := &corev1.ListPersonCalendarsResponse{}
	if out.Demo, err = o.demo(ctx, p); err != nil {
		return nil, o.calendars.internal("reading the session", err)
	}
	list, err := o.read(ctx, o.calendars.pool, req.GetGroup(), "")
	if err != nil {
		return nil, o.calendars.internal("listing the people", err)
	}
	for _, x := range list {
		out.People = append(out.People, x.proto())
	}
	return out, nil
}

// ExportPersonCalendar returns the calendar of a person as a file, audited.
func (o *Office) ExportPersonCalendar(ctx context.Context, req *corev1.ExportPersonCalendarRequest) (*corev1.ExportPersonCalendarResponse, error) {
	p, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	who, err := o.one(ctx, o.calendars.pool, req.GetGroup(), req.GetPersonId())
	if err != nil {
		return nil, o.answer("reading a person", err)
	}
	now := o.calendars.clock.Now()
	in := ctx
	if who.studentRecord != "" {
		// The file is what the student's own calendar is, so it holds what her family sees.
		if in, err = o.calendars.readAs(ctx, session.Principal{}); err != nil {
			return nil, o.calendars.internal("asking who reads", err)
		}
	}
	data, _, err := o.calendars.render(in, now, who.user, who.kind, who.scope())
	if err != nil {
		return nil, o.calendars.internal("writing the calendar", err)
	}
	if err := pgx.BeginFunc(ctx, o.calendars.pool, func(tx pgx.Tx) error {
		return record(ctx, tx, now, p, who, audit.CalendarExported)
	}); err != nil {
		return nil, o.calendars.internal("recording the export", err)
	}
	return &corev1.ExportPersonCalendarResponse{FileName: FileName, ContentType: ContentType, Data: data}, nil
}

// record writes what the office did with a person's calendar into the audit trail, never with the link.
func record(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, who person, action audit.Action) error {
	kind := audit.KindStaff
	if who.studentRecord != "" {
		kind = audit.KindStudent
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action, SubjectKind: kind, SubjectID: who.id})
}

// CreatePersonCalendarFeed creates the subscription of a person.
func (o *Office) CreatePersonCalendarFeed(ctx context.Context, req *corev1.CreatePersonCalendarFeedRequest) (*corev1.CreatePersonCalendarFeedResponse, error) {
	who, path, err := o.link(ctx, req.GetGroup(), req.GetPersonId(), false)
	if err != nil {
		return nil, err
	}
	return &corev1.CreatePersonCalendarFeedResponse{Person: who.proto(), Path: path}, nil
}

// RenewPersonCalendarFeed replaces the secret of a person's subscription and tells her, or her family.
func (o *Office) RenewPersonCalendarFeed(ctx context.Context, req *corev1.RenewPersonCalendarFeedRequest) (*corev1.RenewPersonCalendarFeedResponse, error) {
	who, path, err := o.link(ctx, req.GetGroup(), req.GetPersonId(), true)
	if err != nil {
		return nil, err
	}
	o.wake()
	return &corev1.RenewPersonCalendarFeedResponse{Person: who.proto(), Path: path}, nil
}

// link stores the hash of a fresh secret: of a new subscription, or in the place of the old one, whose link is unknown from
// the commit on.
func (o *Office) link(ctx context.Context, group corev1.CalendarGroup, id string, renew bool) (person, string, error) {
	p, err := caller(ctx)
	if err != nil {
		return person{}, "", err
	}
	if demo, err := o.demo(ctx, p); err != nil {
		return person{}, "", o.calendars.internal("reading the session", err)
	} else if demo {
		return person{}, "", status.Error(codes.FailedPrecondition, "demo")
	}
	token, hash, err := newToken()
	if err != nil {
		return person{}, "", o.calendars.internal("making a secret", err)
	}
	now := o.calendars.clock.Now()
	var who person
	err = pgx.BeginFunc(ctx, o.calendars.pool, func(tx pgx.Tx) error {
		if group == corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS {
			// An account the student gets meanwhile takes over her subscription: the invitation waits, or was first.
			if _, err := uuid.Parse(id); err != nil {
				return errNoPerson
			}
			if _, err := tx.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR SHARE`, id); err != nil {
				return err
			}
		}
		if who, err = o.one(ctx, tx, group, id); err != nil {
			return err
		}
		if who.locked {
			return status.Error(codes.FailedPrecondition, "locked")
		}
		save := o.create
		if renew {
			save = o.renew
		}
		if err := save(ctx, tx, now, p, who, hash); err != nil {
			return err
		}
		return people.AskAgain(ctx, tx)
	})
	if err != nil {
		return person{}, "", o.answer("saving a link", err)
	}
	who.since = &now
	return who, Path + token + ".ics", nil
}

func (o *Office) create(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, who person, hash []byte) error {
	student := ""
	if who.user == "" {
		student = who.id
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO ical_feeds (user_id, student_id, kind, token_hash, created_at)
		VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, $3, $4, $5) ON CONFLICT DO NOTHING`, who.user, student, kindName(who.kind), hash, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return status.Error(codes.AlreadyExists, "feed")
	}
	return record(ctx, tx, now, p, who, audit.CalendarLinkCreated)
}

func (o *Office) renew(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, who person, hash []byte) error {
	tag, err := tx.Exec(ctx, `
		UPDATE ical_feeds SET token_hash = $4, renewed_at = $5
		WHERE kind = $3 AND (user_id = NULLIF($1, '')::uuid OR student_id = NULLIF($2, '')::uuid)`,
		who.user, who.studentRecord, kindName(who.kind), hash, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return status.Error(codes.NotFound, "feed")
	}
	if err := record(ctx, tx, now, p, who, audit.CalendarLinkRenewed); err != nil {
		return err
	}
	notice := notify.Notice{Kind: notify.KindCalendarRenewed, SubjectKind: notify.SubjectAccount, SubjectID: who.user}
	told := []string{who.user}
	if who.studentRecord != "" {
		family, err := people.FamilyOf(ctx, tx, day(now), who.id)
		if err != nil {
			return err
		}
		notice = notify.Notice{Kind: notify.KindStudentCalendarRenewed, SubjectKind: notify.SubjectStudent, SubjectID: who.id}
		told = append(told, family...) // the student herself while she has a login
	}
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notice, told...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}
