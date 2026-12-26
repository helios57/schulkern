package familyform

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Category is the topic of the notices, for which a person chooses how the email comes.
const Category = "familyform"

// The kinds of notices (PROFILES §3, *Changes and who is informed*). None names a field or a value; the form shows what changes. Params.Message is the reason of a
// change that was declined, and only for a plain field of the program: what a school asks, and what the office alone reads, may show in the reason.
const (
	// KindAsked tells the office that a family asks for changes.
	KindAsked = Category + ".asked"
	// KindPassedOn tells the school admins that a secretary gives them a change that leaves a rule of the school aside.
	KindPassedOn = Category + ".passed"
	// KindOther tells the other guardians with custody that one of them asked for changes.
	KindOther = Category + ".other"
	// KindEntered tells the guardians with custody that the office entered the form of one of them from paper.
	KindEntered = Category + ".entered"
	// KindDue asks the family to look through the form until Params.Until, KindEntry a family whose child is new; KindReminder reminds it.
	KindDue      = Category + ".due"
	KindEntry    = Category + ".entry"
	KindReminder = Category + ".reminder"
	// KindTaken tells the guardians that the office has decided about everything.
	KindTaken = Category + ".taken"
	// KindDeclined tells them that the office declined a change.
	KindDeclined = Category + ".declined"
	// KindClosed tells them that what still waited is not looked at any more, because the child has left.
	KindClosed = Category + ".closed"
)

// hasLeft stands in Params.After of a notice about a child who had left when it was written: her form does not open any more, so it leads to the start page.
const hasLeft = "left"

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicFamilyForm)
	for kind, key := range map[string]i18n.Key{KindAsked: i18n.NoticeFamilyFormAsked, KindPassedOn: i18n.NoticeFamilyFormPassedOn, KindOther: i18n.NoticeFamilyFormOther, KindTaken: i18n.NoticeFamilyFormTaken, KindClosed: i18n.NoticeFamilyFormClosed,
		KindDeclined: i18n.NoticeFamilyFormDeclined, KindEntered: i18n.NoticeFamilyFormEntered, KindDue: i18n.NoticeFamilyFormDue, KindEntry: i18n.NoticeFamilyFormEntry,
		KindReminder: i18n.NoticeFamilyFormReminder} {
		notify.RegisterTopic(kind, i18n.NoticeTopicFamilyForm)
		var view authz.Role
		desk := kind == KindAsked || kind == KindPassedOn
		if desk {
			view = authz.Office
		}
		notices.Register(kind, notify.Renderer{AboutStudent: true, MessageInText: true, View: view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := i18n.T(l, key, map[string]string{"student": v.Student.Name(), "date": v.Params.Until})
			if v.Params.Message != "" {
				text += " " + i18n.T(l, i18n.NoticeFamilyFormReason, map[string]string{"reason": v.Params.Message})
			}
			link := "/family-form/" + v.SubjectID
			switch {
			case v.Params.After == hasLeft:
				link = "/"
			case desk:
				link = "/family-form/changes/" + v.SubjectID
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicFamilyForm, nil), What: text, Link: link}
		}})
	}
}

// tell sends a notice about a child and returns who got it.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, student, kind string, params notify.Params, who ...string) ([]string, error) {
	batch := notify.NewBatch(actor, now)
	told, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, Params: params}, who...)
	if err != nil {
		return nil, err
	}
	return told, batch.Close(ctx, tx)
}

// deciders are the accounts of the office that hear of a change: the secretaries, or the school admins while no secretary may decide about the child, because
// there is none or it is her own.
func deciders(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]string, error) {
	for _, role := range []authz.Role{authz.RoleSecretary, authz.RoleSchoolAdmin} {
		if who, err := active(ctx, tx, now, student, role); err != nil || len(who) > 0 {
			return who, err
		}
	}
	return nil, nil
}

// active are the accounts with the role today that may decide about the child: not for one of their own, nor for one that is kept from them.
func active(ctx context.Context, tx pgx.Tx, now time.Time, student string, role authz.Role) ([]string, error) {
	kept, err := people.KeptFrom(ctx, tx, command.Today(now), []string{student})
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(role), now)
	if err != nil {
		return nil, err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return slices.DeleteFunc(who, func(u string) bool { return kept[student][u] }), err
}

// tellConfirmed tells the office that changes wait, and the other guardians with custody when something changes that they read too. It returns the names of
// those who read it now: an account that never signed in holds the notice for later. What the office entered from paper all of them hear, also whose paper it was.
func tellConfirmed(ctx context.Context, tx pgx.Tx, now time.Time, w filler, student string, theirs, office bool) ([]string, error) {
	if office {
		who, err := deciders(ctx, tx, now, student)
		if err != nil {
			return nil, err
		}
		if _, err := tell(ctx, tx, now, w.p.UserID, student, KindAsked, notify.Params{}, who...); err != nil {
			return nil, err
		}
	}
	kind := KindOther
	if w.by != "" {
		kind = KindEntered
	} else if !theirs {
		return nil, nil
	}
	others, err := custodians(ctx, tx, now, student)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, g := range others {
		ids = append(ids, g.UserID)
	}
	told, err := tell(ctx, tx, now, w.p.UserID, student, kind, notify.Params{}, ids...)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE'`, told)
	if err != nil {
		return nil, err
	}
	reads, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var names []string
	for _, g := range others {
		if slices.Contains(reads, g.UserID) {
			names = append(names, g.Name)
		}
	}
	return names, nil
}

// tellDecided tells the guardians with custody, of a personal field only who asked: every change that is declined, and once that everything is decided.
func tellDecided(ctx context.Context, tx pgx.Tx, now time.Time, actor string, x pending, accepted bool, reason string, last bool) error {
	if accepted && !last {
		return nil
	}
	all, err := custodians(ctx, tx, now, x.student)
	if err != nil {
		return err
	}
	var who []string
	for _, g := range all {
		if !x.field.Personal || g.UserID == x.asker {
			who = append(who, g.UserID)
		}
	}
	kind, params := KindTaken, notify.Params{}
	_, left, err := attending.At(ctx, tx, command.Today(now), x.student)
	if err != nil {
		return err
	}
	if _, gone := left[x.student]; gone {
		params.After = hasLeft
	}
	if !accepted {
		if kind = KindDeclined; x.field.Name == "" && x.field.Protection == corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN {
			params.Message = reason
		}
	}
	_, err = tell(ctx, tx, now, actor, x.student, kind, params, who...)
	return err
}

// tellClosed tells the guardians with custody, about a personal field only who asked, that what they sent is not looked at any more.
func tellClosed(ctx context.Context, tx pgx.Tx, now time.Time, student string, askers []string, shared bool) error {
	all, err := custodians(ctx, tx, now, student)
	if err != nil {
		return err
	}
	var who []string
	for _, g := range all {
		if shared || slices.Contains(askers, g.UserID) {
			who = append(who, g.UserID)
		}
	}
	_, err = tell(ctx, tx, now, "", student, KindClosed, notify.Params{After: hasLeft}, who...)
	return err
}
