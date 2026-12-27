package schedules

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ChildData is the week of a child in the directory of core (REQ-CUST-GOV-074). A change is a request of the guardian that the office approves at once, so it
// follows the same rules, tells the same people and stands among the requests of the child.
func (s *Service) ChildData(hooks *people.Hooks) childdata.Field {
	return childdata.Field{Key: "schedules.week", Block: "HALF_DAYS", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
		Dated: true, ReadBy: childdata.Teachers(hooks), ReadByEach: childdata.TeachersEach(hooks),
		Read: func(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
			t, err := loadTimetable(ctx, tx, student)
			if err != nil {
				return nil, err
			}
			parts, err := settings.ReadParts(ctx, tx)
			if err != nil {
				return nil, err
			}
			day, err := childdata.AsOf(ctx, tx, dayOf(now), student)
			if err != nil {
				return nil, err
			}
			return weekValue(t.latest(day), parts.HasMidday()), nil
		},
		Check: func(ctx context.Context, tx pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			parts, err := settings.ReadParts(ctx, tx)
			if err != nil {
				return nil, err
			}
			w, err := weekOf(v)
			if err != nil {
				return nil, err
			}
			return weekValue(w, parts.HasMidday()), nil
		},
		Take: s.takeWeek}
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
			before, _ := parseNoted(v.Params.Before)
			after, midday := parseNoted(v.Params.After)
			change := changeText(l, before, after, midday)
			if strings.HasSuffix(v.Params.After, middayGone) {
				change = i18n.T(l, i18n.HalfDaysNoMidday, nil)
			}
			date := v.Params.Subject
			if d, err := time.Parse(time.DateOnly, date); err == nil {
				date = d.Format("02.01.2006")
			}
			t.What = i18n.T(l, what, map[string]string{"student": name, "before": strconv.Itoa(before.mask.Len()), "after": strconv.Itoa(after.mask.Len()),
				"date": date, "change": change})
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

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *halfdays.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, hooks: hooks}
}
