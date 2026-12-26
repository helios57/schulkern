package papers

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
const Category = "documents"

// The kinds of notices (PROFILES §3, *Changes and who is informed*). None names the kind of a document or a file, in no channel: the page shows it.
const (
	// KindSent tells the office that a family sent a document.
	KindSent = Category + ".sent"
	// KindReturned tells the guardians that the office sent one back.
	KindReturned = Category + ".returned"
	// KindRemoved tells the guardian who sent a document that the office deleted it.
	KindRemoved = Category + ".removed"
	// KindLetter tells the guardians that the school needs a document.
	KindLetter = Category + ".letter"
	// KindReminder tells them that it is still missing.
	KindReminder = Category + ".reminder"
	// KindExpires tells them that one runs out.
	KindExpires = Category + ".expires"
	// KindDue tells the office that a letter is to go out today, KindOverdue that documents are missing after the deadline, KindEnding that some run out.
	KindDue     = Category + ".due"
	KindOverdue = Category + ".overdue"
	KindEnding  = Category + ".ending"
)

// The pages the notices lead to.
const (
	familyPage = "/papers"
	officePage = "/papers/list"
)

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicDocuments)
	for kind, x := range map[string]struct {
		key    i18n.Key
		office bool
	}{KindSent: {i18n.NoticeSchoolDocumentSent, true}, KindReturned: {i18n.NoticeSchoolDocumentReturned, false}, KindRemoved: {i18n.NoticeSchoolDocumentRemoved, false}, KindLetter: {i18n.NoticeSchoolDocumentLetter, false},
		KindReminder: {i18n.NoticeSchoolDocumentReminder, false}, KindExpires: {i18n.NoticeSchoolDocumentExpires, false}} {
		notify.RegisterTopic(kind, i18n.NoticeTopicDocuments)
		var view authz.Role
		if x.office {
			view = authz.Office
		}
		notices.Register(kind, notify.Renderer{AboutStudent: true, View: view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			link := familyPage
			if x.office {
				link = "/papers/of/" + v.SubjectID
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, x.key, map[string]string{"student": v.Student.Name()}), Link: link}
		}})
	}
	for kind, key := range map[string]i18n.Key{KindDue: i18n.NoticeSchoolDocumentDue, KindOverdue: i18n.NoticeSchoolDocumentOverdue, KindEnding: i18n.NoticeSchoolDocumentEnding} {
		notify.RegisterTopic(kind, i18n.NoticeTopicDocuments)
		notices.Register(kind, notify.Renderer{View: authz.Office, Render: func(l i18n.Locale, _ notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDocuments, nil), What: i18n.T(l, key, nil), Link: officePage}
		}})
	}
}

// tell sends a notice about a child, or with "" one about the school.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, student, kind string, who ...string) error {
	n := notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student}
	if student == "" {
		n.SubjectKind = notify.SubjectAccount
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, n, who...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// tellFamily tells the guardians with custody; with names only those of them.
func tellFamily(ctx context.Context, tx pgx.Tx, now time.Time, actor, student, kind string, only ...string) error {
	who, err := custodians(ctx, tx, now, student)
	if err != nil {
		return err
	}
	if len(only) > 0 {
		who = slices.DeleteFunc(who, func(id string) bool { return !slices.Contains(only, id) })
	}
	return tell(ctx, tx, now, actor, student, kind, who...)
}

// tellDesk tells whoever checks the documents of a kind; about a child never who reads about her only as a guardian.
func tellDesk(ctx context.Context, tx pgx.Tx, now time.Time, actor, student string, k kind, what string) error {
	who, err := desk(ctx, tx, now, student, k)
	if err != nil {
		return err
	}
	return tell(ctx, tx, now, actor, student, what, who...)
}

// desk are the secretaries where the kind is theirs to check, and the school admins where it is not or there is no secretary for it.
func desk(ctx context.Context, tx pgx.Tx, now time.Time, student string, k kind) ([]string, error) {
	kept := map[string]map[string]bool{}
	if student != "" {
		var err error
		if kept, err = people.KeptFrom(ctx, tx, command.Today(now), []string{student}); err != nil {
			return nil, err
		}
	}
	for _, role := range []authz.Role{authz.RoleSecretary, authz.RoleSchoolAdmin} {
		if role == authz.RoleSecretary && k.office != officeChecks {
			continue
		}
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(role), now)
		if err != nil {
			return nil, err
		}
		who, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		if who = slices.DeleteFunc(who, func(id string) bool { return kept[student][id] }); len(who) > 0 {
			return who, nil
		}
	}
	return nil, nil
}
