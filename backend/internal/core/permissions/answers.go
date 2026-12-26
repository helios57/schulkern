package permissions

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const maxNote = 300

// reader is who reads or answers: which children are hers, for whom she may answer, and which one she is.
type reader struct {
	session.Principal
	today      string
	children   map[string]bool // true for one she answers for
	self       string
	office     bool
	mine, left map[string]bool
}

func readerOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time) (*reader, error) {
	today := command.Today(now)
	r := &reader{Principal: p, today: command.ISO(today), children: map[string]bool{}, office: p.Roles&authz.Office != 0, left: map[string]bool{}}
	rows, err := tx.Query(ctx, `
		SELECT sg.student_id::text, may_consent($1::uuid, sg.student_id, $2::date) FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.consent_authority)`, p.UserID, r.today)
	if err != nil {
		return nil, err
	}
	var id string
	var may bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &may}, func() error { r.children[id] = may; return nil }); err != nil {
		return nil, err
	}
	if p.Roles.Has(authz.RoleStudentOS) {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT student_id::text FROM students WHERE user_id = $1::uuid), '')`, p.UserID).Scan(&r.self); err != nil {
			return nil, err
		}
	}
	_, left, err := attending.At(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	for x := range left {
		r.left[x] = true
	}
	r.mine, err = people.OwnChildren(ctx, tx, today, p.UserID)
	return r, err
}

// desk reports whether she works on the child for the office: never on one of her own.
func (r *reader) desk(student string) bool { return r.office && !r.mine[student] }

// ListPermissions reads what is asked. See the contract in permissions.proto.
func (s *Service) ListPermissions(ctx context.Context, req *corev1.ListPermissionsRequest) (*corev1.ListPermissionsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListPermissionsResponse{}
	return out, s.run.Read(ctx, "reading the permissions", func(tx pgx.Tx, now time.Time) error {
		r, err := readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		ids := []string{}
		if req.GetStudentId() != "" {
			one := command.Canonical(req.GetStudentId())
			if one == "" {
				return command.Invalid("student_id")
			}
			if _, mine := r.children[one]; !mine && one != r.self && !r.desk(one) {
				return errDenied
			}
			ids = append(ids, one)
		} else {
			for id := range r.children {
				ids = append(ids, id)
			}
			if r.self != "" {
				ids = append(ids, r.self)
			}
		}
		if out.Children, err = r.read(ctx, tx, ids); req.GetStudentId() == "" {
			// A child who has left stands there only while there is something to take back.
			out.Children = slices.DeleteFunc(out.Children, func(c *corev1.ChildPermissions) bool { return c.Left && len(c.Topics) == 0 })
		}
		return err
	})
}

// read reads the topics that are asked for the children, for one who has left those that somebody has decided, and who answered what. Whoever may not answer for a child reads what holds, and a child her own answers.
func (r *reader) read(ctx context.Context, tx pgx.Tx, students []string) ([]*corev1.ChildPermissions, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name, first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY birth_date DESC NULLS LAST, first_name, student_id`, students)
	if err != nil {
		return nil, err
	}
	of, at := map[string]*corev1.ChildPermissions{}, map[string]*corev1.ChildPermission{}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*corev1.ChildPermissions, error) {
		c := &corev1.ChildPermissions{}
		err := row.Scan(&c.StudentId, &c.FirstName, &c.Name)
		c.Self = c.StudentId == r.self
		c.MayAnswer = r.children[c.StudentId] || c.Self
		c.Left = r.left[c.StudentId]
		of[c.StudentId] = c
		return c, err
	})
	if err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `
		SELECT s::text, t.topic_id::text, t.name, t.description, coalesce(t.options, '{}'), t.reach IS NOT NULL, t.text_version, permission_choice(t.topic_id, s, $2::date)::int,
		       coalesce(permission_child(t.topic_id, s, $2::date), false)
		FROM unnest($1::uuid[]) s CROSS JOIN permission_texts t WHERE permission_asked(t.topic_id, s, $2::date) AND (t.offered OR permission_choice(t.topic_id, s, $2::date) IS NOT NULL)
		ORDER BY t.position, t.topic_id`, students, r.today); err != nil {
		return nil, err
	}
	var student string
	for rows.Next() {
		t := &corev1.ChildPermission{}
		if err := rows.Scan(&student, &t.TopicId, &t.Name, &t.Description, &t.Options, &t.Photo, &t.TextVersion, &t.Choice, &t.ChildAnswers); err != nil {
			return nil, err
		}
		c := of[student]
		if c.Left && !c.Self && t.Choice == nil {
			continue
		}
		t.MayAnswer = c.MayAnswer && (!c.Self || t.ChildAnswers)
		if c.Self {
			// What her parents decided is theirs: with what holds she would read it.
			t.Choice = nil
			if !t.ChildAnswers {
				continue
			}
		}
		c.Topics = append(c.Topics, t)
		at[student+t.TopicId] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `
		SELECT h.student_id::text, h.topic_id::text, coalesce(h.user_id::text, ''), coalesce(u.first_name || ' ' || u.last_name, s.first_name || ' ' || s.last_name), h.choice::int, h.at, h.waiting,
		       NOT h.waiting AND (h.choice = 0 OR h.text_version = t.text_version), coalesce(e.first_name || ' ' || e.last_name, '')
		FROM (SELECT topic_id, student_id, user_id, choice, text_version, decided_at AS at, entered_by, false AS waiting FROM permission_held WHERE student_id = ANY($1::uuid[])
		      UNION ALL SELECT topic_id, student_id, user_id, choice, text_version, asked_at, entered_by, true FROM permission_waiting($2::date) WHERE student_id = ANY($1::uuid[])) h
		JOIN permission_texts t ON t.topic_id = h.topic_id JOIN students s ON s.student_id = h.student_id LEFT JOIN users u ON u.user_id = h.user_id LEFT JOIN users e ON e.user_id = h.entered_by
		WHERE permission_decides(h.user_id, h.topic_id, h.student_id, $2::date)
		ORDER BY h.user_id IS NULL, u.last_name, u.first_name, h.user_id, h.waiting`, students, r.today); err != nil {
		return nil, err
	}
	var topic string
	for rows.Next() {
		a, when := &corev1.PermissionAnswer{}, time.Time{}
		if err := rows.Scan(&student, &topic, &a.UserId, &a.Name, &a.Choice, &when, &a.Waiting, &a.Holds, &a.EnteredByName); err != nil {
			return nil, err
		}
		a.At = timestamppb.New(when)
		t, c := at[student+topic], of[student]
		if a.Own = c.Self && a.UserId == "" || a.UserId == r.UserID; t != nil && (a.Own || !c.Self && (c.MayAnswer || r.desk(student))) {
			t.Answers = append(t.Answers, a)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range list {
		if !r.desk(c.StudentId) {
			continue
		}
		if c.People, err = deciders(ctx, tx, r.today, c.StudentId); err != nil {
			return nil, err
		}
		c.People = append(c.People, &corev1.PermissionPerson{Name: c.Name})
	}
	return list, nil
}

// deciders are the guardians who may answer for the child.
func deciders(ctx context.Context, tx pgx.Tx, today, student string) ([]*corev1.PermissionPerson, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND may_consent(u.user_id, $1::uuid, $2::date) ORDER BY u.last_name, u.first_name, u.user_id`, student, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.PermissionPerson, error) {
		x := &corev1.PermissionPerson{}
		return x, r.Scan(&x.UserId, &x.Name)
	})
}

// Answer is what one person says about a topic for a child. User is the guardian, "" for the child herself; Note stands with a paper that the office enters.
type Answer struct {
	Student, Topic, User, Note string
	Choice, TextVersion        int32
}

// AnswerPermission answers for a child. See the contract in permissions.proto.
func (s *Service) AnswerPermission(ctx context.Context, req *corev1.AnswerPermissionRequest) (*corev1.AnswerPermissionResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	a := Answer{Student: command.Canonical(req.GetStudentId()), Topic: command.Canonical(req.GetTopicId()), Choice: req.GetChoice(), TextVersion: req.GetTextVersion()}
	if a.Note, err = command.Text("note", req.GetNote(), maxNote); err != nil {
		return nil, err
	}
	if a.Student == "" {
		return nil, command.Invalid("student_id")
	}
	if a.Topic == "" {
		return nil, command.Missing("topic")
	}
	out := &corev1.AnswerPermissionResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "AnswerPermission", out, func(tx pgx.Tx, now time.Time) error {
		r, err := readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		switch {
		case a.Note != "":
			if !r.desk(a.Student) {
				return errDenied
			}
			if a.User = command.Canonical(req.GetUserId()); a.User == "" && req.GetUserId() != "" {
				return command.Invalid("user_id")
			}
		case r.children[a.Student]:
			a.User = p.UserID
		case a.Student != r.self:
			return errDenied
		}
		if err := s.Say(ctx, tx, now, p, a); err != nil {
			return err
		}
		list, err := r.read(ctx, tx, []string{a.Student})
		if err == nil {
			out.Child = list[0]
		}
		return err
	})
}

// PhotoTopic is the topic of a photo audience, "" for none.
func PhotoTopic(ctx context.Context, tx pgx.Tx, reach string) (string, error) {
	ids, err := column(ctx, tx, `SELECT topic_id::text FROM permission_topics WHERE reach = $1`, reach)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// MayEnter refuses whoever may not say it, for every consent of a family, also those of a feature: with a note the office enters a paper, never about a child of its
// own, without one a person speaks for herself (user is the guardian, "" the child). PERMISSION_DENIED "student".
func MayEnter(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, user, note string) error {
	if note != "" {
		own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
		if err == nil && (p.Roles&authz.Office == 0 || own[student]) {
			err = errDenied
		}
		return err
	}
	if user != "" {
		if user != p.UserID {
			return errDenied
		}
		return nil
	}
	var self bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid AND user_id = $2::uuid)`, student, p.UserID).Scan(&self); err != nil {
		return err
	}
	if !self {
		return errDenied
	}
	return nil
}

// Say keeps an answer in the transaction of the caller; whether the person of the session may give or enter it is checked here, for every caller. What the office
// enters holds at once, and so does a withdrawal where the school wants it; anything else waits for the office. About a child who has left only a no or a more careful
// answer than her own is taken, and it holds at once, because nobody takes it over any more. PERMISSION_DENIED "student" for whoever may not say it, INVALID_ARGUMENT "user_id" for a person who does not decide.
func (s *Service) Say(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a Answer) error {
	if a.User != "" {
		// The right of the guardian does not end between here and the commit (as with every consent).
		if _, err := tx.Exec(ctx, `SELECT 1 FROM guardians WHERE user_id = $1::uuid FOR NO KEY UPDATE`, a.User); err != nil {
			return err
		}
	}
	if err := lock(ctx, tx, a.Student); err != nil {
		return err
	}
	if err := MayEnter(ctx, tx, now, p, a.Student, a.User, a.Note); err != nil {
		return err
	}
	_, left, err := attending.At(ctx, tx, command.Today(now), a.Student)
	if err != nil {
		return err
	}
	_, gone := left[a.Student]
	today := command.ISO(command.Today(now))
	var t topic
	var may, offered, atOnce bool
	var holds, own, waits *int32
	// A text that changes at this moment ends this answer too.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM permission_topics WHERE topic_id = $1::uuid FOR SHARE`, a.Topic); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM photo_audiences WHERE reach = (SELECT reach FROM permission_topics WHERE topic_id = $1::uuid) FOR SHARE`, a.Topic); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `
		SELECT t.topic_id::text, coalesce(t.reach, ''), t.name, coalesce(t.options, '{}'), t.text_version, t.offered, permission_choice(t.topic_id, $2::uuid, $4::date)::int,
		       permission_asked(t.topic_id, $2::uuid, $4::date) AND CASE WHEN $3 = '' THEN coalesce(permission_child(t.topic_id, $2::uuid, $4::date), false) ELSE may_consent(NULLIF($3, '')::uuid, $2::uuid, $4::date) END,
		       (SELECT h.choice::int FROM permission_held h WHERE h.topic_id = t.topic_id AND h.student_id = $2::uuid AND h.user_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		          AND (h.choice = 0 OR h.text_version = t.text_version)),
		       (SELECT q.choice::int FROM permission_waiting($4::date) q WHERE q.topic_id = t.topic_id AND q.student_id = $2::uuid AND q.user_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid),
		       (SELECT withdraw_at_once FROM permission_settings)
		FROM permission_texts t WHERE t.topic_id = $1::uuid`, a.Topic, a.Student, a.User, today).Scan(&t.id, &t.reach, &t.name, &t.options, &t.version, &offered, &holds, &may, &own, &waits, &atOnce)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return command.Missing("topic")
	case err != nil:
		return err
	case !may:
		return command.Invalid("user_id")
	case a.TextVersion != t.version:
		return command.Stale()
	case a.Choice < 0 || int(a.Choice) >= t.answers() || a.Choice > 0 && !offered:
		return command.Invalid("choice")
	case gone && a.Choice > 0 && (own == nil || a.Choice > *own || waits != nil && a.Choice > *waits):
		return errDenied
	}
	office, same, again := a.Note != "", own != nil && *own == a.Choice, waits != nil && *waits == a.Choice
	if waits == nil && same || again && !office && !gone {
		return nil // she says what she said; what holds at once does so also when the same answer waits
	}
	r := request{Answer: a, topic: t, at: now}
	if office {
		r.by = p.UserID
	}
	if _, err := tx.Exec(ctx, `DELETE FROM permission_requests WHERE topic_id = $1::uuid AND student_id = $2::uuid AND user_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid`, a.Topic, a.Student, a.User); err != nil {
		return err
	}
	if err := r.audit(ctx, tx, now, p, own); err != nil {
		return err
	}
	switch {
	case same: // she takes back what waited
		return announce(ctx, tx, now, a.Student)
	case office || gone || atOnce && holds != nil && a.Choice < *holds:
		if err := s.apply(ctx, tx, now, p, a.Student, []request{r}, !again); err != nil {
			return err
		}
	default:
		if _, err := tx.Exec(ctx, `
			INSERT INTO permission_requests (topic_id, student_id, user_id, choice, text_version, asked_at) VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5, $6)`,
			a.Topic, a.Student, a.User, a.Choice, a.TextVersion, now); err != nil {
			return err
		}
		if err := tellAsked(ctx, tx, now, p, r, holds != nil && a.Choice < *holds); err != nil {
			return err
		}
	}
	return announce(ctx, tx, now, a.Student)
}

// topic is what is asked, as it holds now.
type topic struct {
	id, reach, name string
	options         []string
	version         int32
}

// answers is how many answers there are; photos have a no and a yes.
func (t topic) answers() int { return max(2, len(t.options)) }

// request is an answer that becomes one that holds; by is who of the office entered it from paper.
type request struct {
	Answer
	topic topic
	id    string
	by    string
	at    time.Time
}

// audit keeps who answered what, before what she had answered.
func (r request) audit(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, own *int32) error {
	before := ""
	if own != nil {
		before = r.topic.word(*own)
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ConsentChanged, SubjectKind: audit.KindStudent, SubjectID: r.Student,
		RelatedID: r.User, Field: r.topic.name, Before: before, After: r.topic.word(r.Choice), Reason: r.Note})
}

// word is an answer as the trail and the notices store it: with photos the words of the trail, else what the school calls it.
func (t topic) word(choice int32) string {
	switch {
	case len(t.options) > int(choice):
		return t.options[choice]
	case choice == 0:
		return "refused"
	}
	return "given"
}

// store writes an answer that holds from now on.
func (r request) store(ctx context.Context, tx pgx.Tx) error {
	if r.topic.reach != "" && r.User != "" {
		_, err := tx.Exec(ctx, `
			INSERT INTO photo_consents (student_id, reach, user_id, granted, text_version, decided_at, entered_by, note)
			VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, NULLIF($7, '')::uuid, NULLIF($8, ''))
			ON CONFLICT (student_id, reach, user_id) DO UPDATE SET granted = EXCLUDED.granted, text_version = EXCLUDED.text_version, decided_at = EXCLUDED.decided_at,
			       entered_by = EXCLUDED.entered_by, note = EXCLUDED.note`, r.Student, r.topic.reach, r.User, r.Choice > 0, r.TextVersion, r.at, r.by, r.Note)
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO permission_answers (student_id, topic_id, user_id, choice, text_version, decided_at, entered_by, note)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5, $6, NULLIF($7, '')::uuid, NULLIF($8, ''))
		ON CONFLICT (student_id, topic_id, user_id) DO UPDATE SET choice = EXCLUDED.choice, text_version = EXCLUDED.text_version, decided_at = EXCLUDED.decided_at,
		       entered_by = EXCLUDED.entered_by, note = EXCLUDED.note`, r.Student, r.topic.id, r.User, r.Choice, r.TextVersion, r.at, r.by, r.Note)
	return err
}

// apply lets answers about a child hold; unsaid says that the other guardians have not heard of them yet, because they never waited. When that changes what is allowed, everybody concerned hears of it, and the features follow (the photos in comm).
func (s *Service) apply(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, list []request, unsaid bool) error {
	before, err := allowed(ctx, tx, now, student, list)
	if err != nil {
		return err
	}
	for _, r := range list {
		if err := r.store(ctx, tx); err != nil {
			return err
		}
		if r.id == "" {
			continue // it never waited: the trail has it as an answer
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.PermissionAnswerTaken, SubjectKind: audit.KindStudent, SubjectID: student,
			RelatedID: r.User, Field: r.topic.name}); err != nil {
			return err
		}
	}
	after, err := allowed(ctx, tx, now, student, list)
	if err != nil {
		return err
	}
	for _, r := range list {
		if err := tellTaken(ctx, tx, now, p, r, before[r.Topic], after[r.Topic], unsaid); err != nil {
			return err
		}
		before[r.Topic] = after[r.Topic] // two answers to one topic change it once
	}
	return s.hooks.PeopleChanged(ctx, tx, now, student)
}

// allowed is what holds for the child in the topics of the answers.
func allowed(ctx context.Context, tx pgx.Tx, now time.Time, student string, list []request) (map[string]*int32, error) {
	out := map[string]*int32{}
	for _, r := range list {
		var c *int32
		if err := tx.QueryRow(ctx, `SELECT permission_choice($1::uuid, $2::uuid, $3::date)::int`, r.Topic, student, command.ISO(command.Today(now))).Scan(&c); err != nil {
			return nil, err
		}
		out[r.Topic] = c
	}
	return out, nil
}
