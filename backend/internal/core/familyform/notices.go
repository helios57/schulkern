package familyform

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Category is the topic of the notices, for which a person chooses how the email comes.
const Category = "familyform"

// The kinds of notices (PROFILES §3, *Changes and who is informed*). None names a field or a value; the form shows what changes. Params.Message is the reason of a
// change that was declined, and only when it is not about health data.
const (
	// KindAsked tells the office that a family asks for changes.
	KindAsked = Category + ".asked"
	// KindOther tells the other guardians with custody that one of them asked for changes.
	KindOther = Category + ".other"
	// KindTaken tells the guardians that the office has decided about everything.
	KindTaken = Category + ".taken"
	// KindDeclined tells them that the office declined a change.
	KindDeclined = Category + ".declined"
)

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicFamilyForm)
	for kind, key := range map[string]i18n.Key{KindAsked: i18n.NoticeFamilyFormAsked, KindOther: i18n.NoticeFamilyFormOther, KindTaken: i18n.NoticeFamilyFormTaken,
		KindDeclined: i18n.NoticeFamilyFormDeclined} {
		notify.RegisterTopic(kind, i18n.NoticeTopicFamilyForm)
		var view authz.Role
		if kind == KindAsked {
			view = authz.Office
		}
		notices.Register(kind, notify.Renderer{AboutStudent: true, MessageInText: true, View: view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := i18n.T(l, key, map[string]string{"student": v.Student.Name()})
			if v.Params.Message != "" {
				text += " " + i18n.T(l, i18n.NoticeFamilyFormReason, map[string]string{"reason": v.Params.Message})
			}
			link := "/family-form/" + v.SubjectID
			if kind == KindAsked {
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
	kept, err := people.KeptFrom(ctx, tx, command.Today(now), []string{student})
	if err != nil {
		return nil, err
	}
	for _, role := range []authz.Role{authz.RoleSecretary, authz.RoleSchoolAdmin} {
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(role), now)
		if err != nil {
			return nil, err
		}
		who, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		if who = slices.DeleteFunc(who, func(u string) bool { return kept[student][u] }); len(who) > 0 {
			return who, nil
		}
	}
	return nil, nil
}

// tellConfirmed tells the office that changes wait, and the other guardians with custody when something changes that they read too. It returns the names of
// those who read it now: an account that never signed in holds the notice for later.
func tellConfirmed(ctx context.Context, tx pgx.Tx, now time.Time, actor, student string, theirs, office bool) ([]string, error) {
	if office {
		who, err := deciders(ctx, tx, now, student)
		if err != nil {
			return nil, err
		}
		if _, err := tell(ctx, tx, now, actor, student, KindAsked, notify.Params{}, who...); err != nil {
			return nil, err
		}
	}
	if !theirs {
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
	told, err := tell(ctx, tx, now, actor, student, KindOther, notify.Params{}, ids...)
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
	if !accepted {
		if kind = KindDeclined; !x.field.Health() {
			params.Message = reason
		}
	}
	_, err = tell(ctx, tx, now, actor, x.student, kind, params, who...)
	return err
}
