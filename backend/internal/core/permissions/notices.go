package permissions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Category is the topic of the notices, for which a person chooses how the email comes.
const Category = "permissions"

// The kinds of notices (PROFILES §3, *Changes and who is informed*): Params.Subject is the name of the topic, After the answer (as topic.word stores it), Before
// how the topic is about photos. None says who said no to somebody of the team.
const (
	// KindAsked tells the secretaries that an answer waits, KindWithdrawal that it is more careful than what holds.
	KindAsked      = Category + ".asked"
	KindWithdrawal = Category + ".withdrawal"
	// KindOther tells the other guardians who may answer what one of them answered (Message her name).
	KindOther = Category + ".other"
	// KindTeam tells the school admins and the coach what is allowed from now on.
	KindTeam = Category + ".team"
	// KindHolds tells the guardians who may answer that the office has taken an answer over.
	KindHolds = Category + ".holds"
	// KindOwn tells the child that her own answer has been taken over, and nothing about the others.
	KindOwn = Category + ".own"
	// KindAgain asks for an answer again, because the school asks something else.
	KindAgain = Category + ".again"
	// KindChild tells the guardians that the child answers too from now on, KindMissing the child that her own answer is missing.
	KindChild   = Category + ".child"
	KindMissing = Category + ".missing"
)

const (
	photo = "photo"
	open  = "open" // nobody has answered, or somebody still has to
)

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicPermissions)
	for _, x := range []struct {
		kind string
		key  i18n.Key
		view authz.Role
		link string
	}{
		{KindAsked, i18n.NoticePermissionAsked, authz.Office, "/lists/allowed"},
		{KindWithdrawal, i18n.NoticePermissionWithdrawal, authz.Office, "/lists/allowed"},
		{KindOther, i18n.NoticePermissionOther, authz.RoleGuardian, "/permissions"},
		{KindTeam, i18n.NoticePermissionTeam, authz.Office | authz.RoleTeacher, "/lists/allowed"},
		{KindHolds, i18n.NoticePermissionHolds, authz.RoleGuardian, "/permissions"},
		{KindOwn, i18n.NoticePermissionOwn, authz.RoleStudentOS, "/permissions"},
		{KindAgain, i18n.NoticePermissionAgain, authz.RoleGuardian, "/permissions"},
		{KindChild, i18n.NoticePermissionChild, authz.RoleGuardian, "/permissions"},
		{KindMissing, i18n.NoticePermissionMissing, authz.RoleStudentOS, "/permissions"},
	} {
		notify.RegisterTopic(x.kind, i18n.NoticeTopicPermissions)
		notices.Register(x.kind, notify.Renderer{AboutStudent: true, AfterLeaving: x.kind == KindTeam, MessageInText: true, View: x.view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			name := v.Params.Subject
			if v.Params.Before == photo {
				name = i18n.T(l, i18n.PermissionPhotos, map[string]string{"audience": name})
			}
			text := i18n.T(l, x.key, map[string]string{"student": v.Student.Name(), "topic": name, "answer": word(l, v.Params.After), "name": v.Params.Message})
			if x.kind == KindTeam && v.Params.Before == photo && v.Params.After != "given" {
				text += " " + i18n.T(l, i18n.NoticePermissionPhotosOut, nil)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPermissions, nil), What: text, Link: x.link}
		}})
	}
}

// word is a stored answer in the language of the reader: those of the photos in words of the program, those of the school as it calls them.
func word(l i18n.Locale, stored string) string {
	switch stored {
	case "given":
		return i18n.T(l, i18n.AllowedYes, nil)
	case "refused":
		return i18n.T(l, i18n.AllowedNo, nil)
	case open:
		return i18n.T(l, i18n.PermissionOpen, nil)
	}
	return stored
}

func (t topic) about(choice *int32) notify.Params {
	p := notify.Params{Subject: t.name, After: open}
	if t.reach != "" {
		p.Before = photo
	}
	if choice != nil {
		p.After = t.word(*choice)
	}
	return p
}

// tell sends a notice about a child.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, student, kind string, params notify.Params, who ...string) error {
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, Params: params}, who...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// staff are the active accounts with the role that may work on the child: not for one of their own, nor for one that is kept from them.
func staff(ctx context.Context, tx pgx.Tx, now time.Time, student string, role authz.Role) ([]string, error) {
	kept, err := people.KeptFrom(ctx, tx, command.Today(now), []string{student})
	if err != nil {
		return nil, err
	}
	all, err := column(ctx, tx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(role), now)
	var out []string
	for _, id := range all {
		if !kept[student][id] {
			out = append(out, id)
		}
	}
	return out, err
}

// guardians are the accounts of the guardians who may answer for the child, but one.
func guardians(ctx context.Context, tx pgx.Tx, now time.Time, student, but string) ([]string, error) {
	list, err := deciders(ctx, tx, command.ISO(command.Today(now)), student)
	var out []string
	for _, g := range list {
		if g.UserId != but {
			out = append(out, g.UserId)
		}
	}
	return out, err
}

// tellAsked tells the secretaries that an answer waits (the school admins while there is none who may), and the other guardians what one of them answered. What
// the child answered is told to nobody but the office.
func tellAsked(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r request, withdrawal bool) error {
	who, err := staff(ctx, tx, now, r.Student, authz.RoleSecretary)
	if err == nil && len(who) == 0 {
		who, err = staff(ctx, tx, now, r.Student, authz.RoleSchoolAdmin)
	}
	if err != nil {
		return err
	}
	kind, params := KindAsked, r.topic.about(&r.Choice)
	if withdrawal {
		kind = KindWithdrawal
	}
	params.After = ""
	if err := tell(ctx, tx, now, p.UserID, r.Student, kind, params, who...); err != nil || r.User == "" {
		return err
	}
	return tellOthers(ctx, tx, now, p, r)
}

func tellOthers(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r request) error {
	who, err := guardians(ctx, tx, now, r.Student, r.User)
	if err != nil {
		return err
	}
	params := r.topic.about(&r.Choice)
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, r.User).Scan(&params.Message); err != nil {
		return err
	}
	return tell(ctx, tx, now, p.UserID, r.Student, KindOther, params, who...)
}

// tellTaken tells who is concerned once an answer holds: the school admins and the coach with her deputy when it changes what is allowed, and whoever answered.
func tellTaken(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r request, before, after *int32, unsaid bool) error {
	if !equal(before, after) {
		who, err := staff(ctx, tx, now, r.Student, authz.RoleSchoolAdmin)
		if err != nil {
			return err
		}
		today := command.Today(now)
		days, _, err := attending.At(ctx, tx, today, r.Student)
		if err != nil {
			return err
		}
		if day, ok := days[r.Student]; ok {
			of, err := people.ResponsibleFor(ctx, tx, day, today, r.Student)
			if err != nil {
				return err
			}
			for _, id := range []string{of.Coach, of.Deputy} {
				if id != "" {
					who = append(who, id)
				}
			}
		}
		if err := tell(ctx, tx, now, p.UserID, r.Student, KindTeam, r.topic.about(after), who...); err != nil {
			return err
		}
	}
	if r.User == "" {
		own, err := column(ctx, tx, `SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL`, r.Student)
		if err != nil {
			return err
		}
		return tell(ctx, tx, now, p.UserID, r.Student, KindOwn, r.topic.about(&r.Choice), own...)
	}
	if unsaid {
		if err := tellOthers(ctx, tx, now, p, r); err != nil {
			return err
		}
	}
	// What holds may come from the child's answer, so the guardians read what was taken over, and the page says what is allowed.
	return tell(ctx, tx, now, p.UserID, r.Student, KindHolds, r.topic.about(&r.Choice), r.User)
}

func equal(a, b *int32) bool { return a == b || a != nil && b != nil && *a == *b }

// tellAgain asks the guardians who may answer for these children for an answer (KindAgain), or tells them that the child answers too (KindChild), where the
// topic is asked on her level.
func tellAgain(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, topicID string, students []string) error {
	students, err := column(ctx, tx, `SELECT s::text FROM unnest($2::uuid[]) s WHERE permission_asked($1::uuid, s, $3::date) ORDER BY s`, topicID, students, command.ISO(command.Today(now)))
	if err != nil || len(students) == 0 {
		return err
	}
	params, err := missing(ctx, tx, topicID)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(actor, now)
	for _, student := range students {
		who, err := guardians(ctx, tx, now, student, "")
		if err != nil {
			return err
		}
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, Params: params}, who...); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// missing is what a notice says about a topic that has no answer.
func missing(ctx context.Context, tx pgx.Tx, topicID string) (notify.Params, error) {
	var t topic
	err := tx.QueryRow(ctx, `SELECT name, coalesce(reach, '') FROM permission_texts WHERE topic_id = $1::uuid`, topicID).Scan(&t.name, &t.reach)
	params := t.about(nil)
	params.After = ""
	return params, err
}

// AskChildren tells those of the children who answer the topic themselves, and have not answered the text that holds now, that their answer is missing.
func AskChildren(ctx context.Context, tx pgx.Tx, now time.Time, actor, topicID string, students []string) error {
	if len(students) == 0 {
		return nil
	}
	params, err := missing(ctx, tx, topicID)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.user_id::text FROM students s JOIN permission_texts t ON t.topic_id = $1::uuid
		WHERE s.student_id = ANY($2::uuid[]) AND s.user_id IS NOT NULL AND permission_asked(t.topic_id, s.student_id, $3::date) AND permission_child(t.topic_id, s.student_id, $3::date)
		  AND NOT EXISTS (SELECT 1 FROM permission_held h WHERE h.topic_id = t.topic_id AND h.student_id = s.student_id AND h.user_id IS NULL AND (h.choice = 0 OR h.text_version = t.text_version))
		  AND NOT EXISTS (SELECT 1 FROM permission_waiting($3::date) q WHERE q.topic_id = t.topic_id AND q.student_id = s.student_id AND q.user_id IS NULL)
		ORDER BY s.student_id`, topicID, students, command.ISO(command.Today(now)))
	if err != nil {
		return err
	}
	type child struct{ Student, User string }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return err
	}
	batch := notify.NewBatch(actor, now)
	for _, c := range list {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindMissing, SubjectKind: notify.SubjectStudent, SubjectID: c.Student, Params: params}, c.User); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}
