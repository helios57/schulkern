package schedules

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the feature (PROFILES §3, *Changes and who is informed*): subject the student; Params.Before and After the weeks,
// Params.Subject the first day ("2026-10-19"), Params.Message the reason of a rejection (only for the family).
const (
	KindRequested = "schedules.requested"
	KindApproved  = "schedules.approved"
	KindRejected  = "schedules.rejected"
)

// The paths the notices open.
const (
	pathRequests = "/half-days/requests"
	pathSchedule = "/half-days"
)

// EventChanged and EventSettings are the types of the live events.
var (
	EventChanged  = string((&schedulesv1.ScheduleChanged{}).ProtoReflect().Descriptor().FullName())
	EventSettings = string((&schedulesv1.ScheduleSettingsChanged{}).ProtoReflect().Descriptor().FullName())
)

func notice(kind string, r request, before, after halfdays.Mask, message string) notify.Notice {
	return notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: r.student,
		Params: notify.Params{Before: before.String(), After: after.String(), Subject: iso(r.from), Message: message}}
}

// tellRequested tells every school admin about a new request.
func tellRequested(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r request) error {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin), now)
	if err != nil {
		return err
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notice(KindRequested, r, r.base, r.wished, ""), admins...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// tellDecided tells the guardians with custody, the class teacher and the coach about a decision; the reason of a rejection is for
// the family.
func tellDecided(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r request) error {
	told, err := concerned(ctx, tx, dayOf(now), r, r.state == rejected)
	if err != nil {
		return err
	}
	kind, before, after := KindApproved, r.decidedFrom, r.decidedTo
	if r.state == rejected {
		kind, before, after = KindRejected, r.base, r.wished
	}
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notice(kind, r, before, after, r.rejectReason), told.ids(true)...); err != nil {
		return err
	}
	if _, err := batch.Add(ctx, tx, notice(kind, r, before, after, ""), told.ids(false)...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// changed writes the live event of a request: to the student's guardians and herself, the one who sent it and the office; every
// teacher too when the timetable itself changed (each reads it). A guardian whom a pickup restriction names hears of her own request, and of a
// changed timetable only when its first day has come (known.go).
func changed(ctx context.Context, tx pgx.Tx, now time.Time, r request, timetable bool) error {
	rows, err := tx.Query(ctx, `
		SELECT user_id::text FROM (
		SELECT user_id FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL
		UNION SELECT g.user_id FROM student_guardians sg JOIN guardians g USING (guardian_id)
		      WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view OR sg.info_only)
		UNION SELECT $3::uuid) w
		WHERE NOT pickup_restricted($1::uuid, w.user_id, daterange($2::date, NULL)) OR CASE WHEN $4 THEN $5::date <= $2::date ELSE w.user_id = $3::uuid END`,
		r.student, iso(dayOf(now)), r.requester, timetable, iso(r.from))
	if err != nil {
		return err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	if timetable {
		scopes = append(scopes, events.ScopeTeachers)
	}
	for _, id := range who {
		scopes = append(scopes, events.UserScope(id))
	}
	payload, err := proto.Marshal(&schedulesv1.ScheduleChanged{StudentId: r.student, RequestId: r.id})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: r.id, RowVersion: r.version, Payload: payload})
}

// changeText is what a change adds and takes away: "dazu Fr Vormittag", "weg Do Nachmittag, dazu Mi Nachmittag".
func changeText(l i18n.Locale, before, after halfdays.Mask) string {
	names := func(m halfdays.Mask) string {
		var out []string
		for _, d := range m.Days() {
			out = append(out, d.Name(l))
		}
		return strings.Join(out, ", ")
	}
	var parts []string
	if gone := before &^ after; gone != 0 {
		parts = append(parts, i18n.T(l, i18n.HalfDaysRemoved, map[string]string{"days": names(gone)}))
	}
	if more := after &^ before; more != 0 {
		parts = append(parts, i18n.T(l, i18n.HalfDaysAdded, map[string]string{"days": names(more)}))
	}
	return strings.Join(parts, "; ")
}

// Renderers are the texts of the notices in the notification list, listed only while the reader may see the student. A family
// reads the child's first name.
func Renderers() map[string]notify.Renderer {
	text := func(topic, what i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, topic, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			family := v.Student.Sight.Own || v.Student.Sight.Guardian
			name := v.Student.Name()
			switch {
			case family:
				name = v.Student.FirstName
				t.Link = pathSchedule + "?student=" + v.Student.ID
			case v.Reader.Roles.Has(authz.RoleSchoolAdmin):
				t.Link = pathRequests
			case v.Reader.Roles.Has(authz.RoleTeacher):
				t.Link = "/student/" + v.Student.ID
			}
			before, _ := halfdays.Parse(v.Params.Before)
			after, _ := halfdays.Parse(v.Params.After)
			date := v.Params.Subject
			if d, err := time.Parse(time.DateOnly, date); err == nil {
				date = d.Format("02.01.2006")
			}
			t.What = i18n.T(l, what, map[string]string{"student": name, "before": strconv.Itoa(before.Len()), "after": strconv.Itoa(after.Len()),
				"date": date, "change": changeText(l, before, after)})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindRequested: text(i18n.NoticeTopicScheduleRequest, i18n.NoticeScheduleRequested),
		KindApproved:  text(i18n.NoticeTopicSchedule, i18n.NoticeScheduleApproved),
		KindRejected:  text(i18n.NoticeTopicSchedule, i18n.NoticeScheduleRejected),
	}
}

// RegisterTopics names the topics of the neutral emails: a topic, never which child.
func RegisterTopics() {
	notify.RegisterTopic(KindRequested, i18n.NoticeTopicScheduleRequest)
	notify.RegisterTopic(KindApproved, i18n.NoticeTopicSchedule)
	notify.RegisterTopic(KindRejected, i18n.NoticeTopicSchedule)
}
