package dates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Category is the topic of the notices, for which a person chooses how the email comes (REQ-CUST-COMM-011).
const Category = "dates"

// The kinds of notices about a date (PROFILES §3, *Changes and who is informed*): KindNew for one that comes after the release of the others
// (Params.After as encode writes it), KindMoved when it has another day, time or place (Before and After), KindCancelled when it is removed or no longer holds for the reader (Before). Params.Subject is the title. Both are about the
// reader's own account and name no child.
const (
	KindNew       = Category + ".new"
	KindMoved     = Category + ".moved"
	KindCancelled = Category + ".cancelled"
	// KindEntered and KindTakenOff go to a member of the team whom somebody else entered on a date (After) or took off it (Before); KindSelfIn and
	// KindSelfOut to the school admins when somebody of the team did it herself (REQ-CUST-COMM-030).
	KindEntered  = Category + ".entered"
	KindTakenOff = Category + ".taken_off"
	KindSelfIn   = Category + ".self_in"
	KindSelfOut  = Category + ".self_out"
)

// teller collects the notices of a change of the dates: one for each person and date.
type teller struct {
	batch *notify.Batch
	today time.Time
	now   time.Time
	told  int32
}

func newTeller(actor string, now time.Time) *teller {
	return &teller{batch: notify.NewBatch(actor, now), today: command.Today(now), now: now}
}

// tell is a teller for one date; it returns how many people got a notice.
func tell(ctx context.Context, tx pgx.Tx, actor string, now time.Time, before, after *Date, news bool) (int32, error) {
	t := newTeller(actor, now)
	if err := t.about(ctx, tx, before, after, news); err != nil {
		return 0, err
	}
	return t.told, t.batch.Close(ctx, tx)
}

// about tells whom a date concerns that it is new, moved or is cancelled; before is nil for a new date, after for a removed one. news: a date tells those
// it is newly for, all of them for a new date or a released draft (telling). What is over tells nobody.
func (t *teller) about(ctx context.Context, tx pgx.Tx, before, after *Date, news bool) error {
	if before != nil && before.Draft {
		before = nil
	}
	if after != nil && after.Draft {
		after = nil
	}
	if before == nil && (after == nil || !news) {
		return nil
	}
	// Of a school year in preparation nobody hears (REQ-CUST-GOV-062).
	var released bool
	if err := tx.QueryRow(ctx, `SELECT year_released($1::uuid)`, cmp.Or(before, after).YearID).Scan(&released); err != nil || !released {
		return err
	}
	if before == nil {
		if after.Last.Before(t.today) {
			return nil
		}
		who, err := t.concerned(ctx, tx, *after)
		if err != nil {
			return err
		}
		return t.add(ctx, tx, KindNew, notify.Params{Subject: after.Title, After: encode(*after)}, slices.Collect(maps.Keys(who)))
	}
	moved := after != nil && encode(*before) != encode(*after)
	if !moved && after != nil && before.TeamOnly == after.TeamOnly && slices.Equal(before.Places, after.Places) {
		return nil
	}
	past := before.Last.Before(t.today)
	if past && (after == nil || after.Last.Before(t.today)) {
		return nil
	}
	was, err := t.concerned(ctx, tx, *before)
	if err != nil {
		return err
	}
	is := map[string]bool{}
	if after != nil {
		if is, err = t.concerned(ctx, tx, *after); err != nil {
			return err
		}
	}
	var still, no, yes []string
	for id := range was {
		if is[id] {
			still = append(still, id)
		} else {
			no = append(no, id)
		}
	}
	for id := range is {
		if news && !was[id] {
			yes = append(yes, id)
		}
	}
	if moved {
		if err := t.add(ctx, tx, KindMoved, notify.Params{Subject: after.Title, Before: encode(*before), After: encode(*after)}, still); err != nil {
			return err
		}
	}
	if after != nil && !after.Last.Before(t.today) {
		if err := t.add(ctx, tx, KindNew, notify.Params{Subject: after.Title, After: encode(*after)}, yes); err != nil {
			return err
		}
	}
	if past {
		return nil
	}
	return t.add(ctx, tx, KindCancelled, notify.Params{Subject: before.Title, Before: encode(*before)}, no)
}

func (t *teller) add(ctx context.Context, tx pgx.Tx, kind string, params notify.Params, who []string) error {
	if len(who) == 0 {
		return nil
	}
	got, err := t.batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, Params: params}, who...)
	t.told += int32(len(got))
	return err
}

// concerned are the accounts a released date is for: the staff who work there or are entered on it, the office always, and unless it is for the team alone the families of the
// children it holds for: the guardians with custody or the academic view, never one whom a pickup restriction names, and the child with an account.
func (t *teller) concerned(ctx context.Context, tx pgx.Tx, d Date) (map[string]bool, error) {
	out := map[string]bool{}
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, r.bits & $2 <> 0, `+placesOf("staff_places", "NULL", "p.user_id = u.user_id")+`
		FROM users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $3) AS bits) r WHERE r.bits & $1 <> 0`, int32(authz.StaffRoles), int32(authz.Office), t.now)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the staff: %w", err)
	}
	var id string
	var office bool
	var works []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &office, &works}, func() error {
		if office || meet(d.Places, parsePlaces(works)) || slices.Contains(d.Team, id) {
			out[id] = true
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("dates: reading the staff: %w", err)
	}
	if d.TeamOnly {
		return out, nil
	}
	of, err := pupils(ctx, tx, d.YearID, []Date{d}, nil)
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		UNION SELECT user_id::text FROM students WHERE student_id = ANY($1::uuid[]) AND user_id IS NOT NULL`, append([]string{}, of[0]...), command.ISO(t.today))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	return out, nil
}

// encode is when and where a date is, as a notice stores it.
func encode(d Date) string {
	return strings.Join([]string{command.ISO(d.First), command.ISO(d.Last), d.Start, d.End, d.Place}, "|")
}

func decode(text string) (d Date) {
	f := append(strings.SplitN(text, "|", 5), "", "", "", "", "")
	d.First, _ = time.Parse(time.DateOnly, f[0])
	d.Last, _ = time.Parse(time.DateOnly, f[1])
	d.Start, d.End, d.Place = f[2], f[3], f[4]
	return d
}

// when is "04.03.2027, 19:00–21:00, Aula" or "04.03.–06.03.2027".
func when(d Date) string {
	const full = "02.01.2006"
	text := d.First.Format(full)
	switch {
	case d.Last.Equal(d.First):
	case d.Last.Year() == d.First.Year():
		text = d.First.Format("02.01.") + "–" + d.Last.Format(full)
	default:
		text += "–" + d.Last.Format(full)
	}
	if d.Start != "" {
		text += ", " + d.Start
	}
	if d.End != "" {
		text += "–" + d.End
	}
	if d.Place != "" {
		text += ", " + d.Place
	}
	return text
}

// Register names the topic of the notices for the choice of the email and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicDates)
	for kind, key := range map[string]i18n.Key{KindNew: i18n.NoticeDateNew, KindMoved: i18n.NoticeDateMoved, KindCancelled: i18n.NoticeDateCancelled,
		KindEntered: i18n.NoticeDateEntered, KindTakenOff: i18n.NoticeDateTakenOff, KindSelfIn: i18n.NoticeDateSelfIn, KindSelfOut: i18n.NoticeDateSelfOut} {
		notify.RegisterTopic(kind, i18n.NoticeTopicDates)
		r := notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"title": v.Params.Subject, "by": v.By}
			if v.Params.Before != "" {
				args["before"] = when(decode(v.Params.Before))
			}
			if v.Params.After != "" {
				args["after"] = when(decode(v.Params.After))
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDates, nil), What: i18n.T(l, key, args), Link: "/dates"}
		}}
		switch kind {
		case KindEntered, KindTakenOff:
			r.View = authz.StaffRoles
		case KindSelfIn, KindSelfOut:
			r.View = authz.RoleSchoolAdmin
		}
		notices.Register(kind, r)
	}
	registerParts(notices)
}

// registerParts registers the texts about the dates as a part of the next school year. The reader is of the team, so the page opens in that view.
func registerParts(notices *notify.Registry) {
	for kind, key := range map[string]i18n.Key{yearparts.KindOpen: i18n.NoticeDatesPartOpen, yearparts.KindWithdrawn: i18n.NoticeDatesPartWithdrawn,
		yearparts.KindDeadline: i18n.NoticeDatesPartDeadline, yearparts.KindNews: i18n.NoticeDatesPartNews, yearparts.KindTold: i18n.NoticeDatesPartTold,
		yearparts.KindReminder: i18n.NoticeDatesPartReminder, yearparts.KindFeedback: i18n.NoticeDatesPartFeedback} {
		notify.RegisterTopic(Category+kind, i18n.NoticeTopicDates)
		r := notify.Renderer{View: authz.StaffRoles, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"year": v.Params.Subject, "by": v.By, "after": v.Params.After, "about": v.Params.Before}
			k, link := key, "/dates?year="+v.RelatedID
			switch {
			case kind == yearparts.KindOpen && v.Params.After != "":
				k = i18n.NoticeDatesPartOpenUntil
			case kind == yearparts.KindWithdrawn:
				link = "/dates"
			case kind == yearparts.KindFeedback:
				link = "/dates/preview?year=" + v.RelatedID
				if v.Params.Before != "" {
					k = i18n.NoticeDatesPartFeedbackOn
				}
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDates, nil), What: i18n.T(l, k, args), Link: link}
		}}
		if kind == yearparts.KindFeedback {
			r.View = authz.RoleSchoolAdmin
		}
		notices.Register(Category+kind, r)
	}
}
