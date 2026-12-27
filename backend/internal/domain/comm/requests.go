package comm

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The questions of a list of children to the parents (slice 9B.22; REQ-CUST-GOV-094). The request is an announcement: it is sent, reminded and taken back like the others,
// and its answers stand on the list, which core keeps (package childlists). A family that has not answered every question is one whose answer is missing.

// RequestService implements ListRequestService.
type RequestService struct {
	commv1.UnimplementedListRequestServiceServer
	*Service
}

const (
	// KindRequestDeadline: a family without an answer has another last day (Subject the title, From the day, Before the kind).
	KindRequestDeadline = "comm.request_deadline"
	// KindRequestFilled: the school entered an answer for a family (Subject the title, Before the kind).
	KindRequestFilled = "comm.request_filled"
	// KindRequestHint is told to the owner of the list, or to the office once she has left the team; the list is the related record: answers are missing (Subject the title, After how many families, empty when that asks for the second factor, From the last day).
	KindRequestHint = "comm.request_hint"

	// JobRequestHint looks whether the owner is to be reminded; its payload is the ID of the announcement as a protobuf StringValue.
	JobRequestHint = "comm.request_hint"
)

const (
	maxHintDays = 30
	maxAnswers  = 200
)

// aboutRequest marks the notices of a request in their parameters.
func aboutRequest(a record) string {
	if a.kind == request {
		return request
	}
	return ""
}

func requestText(l i18n.Locale, v notify.View, key i18n.Key) notify.Text {
	return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicAnnouncement, nil), Link: announcementPath(v.RelatedID), What: i18n.T(l, key, map[string]string{"title": v.Params.Subject, "until": readDay(v.Params.From)})}
}

func requestRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindRequestDeadline: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text { return requestText(l, v, i18n.NoticeRequestDeadline) }},
		KindRequestFilled:   {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text { return requestText(l, v, i18n.NoticeRequestFilled) }},
		KindRequestHint: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := i18n.NoticeRequestHint
			if v.Params.After == "" {
				text = i18n.NoticeRequestHintPlain
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequestHint, nil), Link: "/lists/own?list=" + v.RelatedID,
				What: i18n.T(l, text, map[string]string{"title": v.Params.Subject, "until": readDay(v.Params.From), "n": v.Params.After})}
		}},
	}
}

// askedStudents are the children a request is about.
func askedStudents(ctx context.Context, tx pgx.Tx, id string) ([]string, error) {
	return column(ctx, tx, `SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid AND left_on IS NULL ORDER BY 1`, id)
}

// askedFamilies are the families a request is about; sees leaves out children of whom the reader may not know, nil for none.
func askedFamilies(ctx context.Context, tx pgx.Tx, now time.Time, id string, sees func(student string) bool) ([]*childlists.Unit, error) {
	students, err := askedStudents(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if sees != nil {
		students = slices.DeleteFunc(students, func(id string) bool { return !sees(id) })
	}
	return childlists.Families(ctx, tx, dayOf(now), students)
}

// sight is what p may know of the children whose parents were asked; nothing once the list is gone.
func (s *Service) sight(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, a record) (childlists.Sight, error) {
	if a.list == "" || s.ChildLists == nil {
		return childlists.Sight{}, nil
	}
	return s.ChildLists.Sight(ctx, tx, now, p, a.list)
}

// tells is sight for whoever is told how the request stands: it asks for the second factor and keeps in the log what a field that chose the children asks for.
func (s *Service) tells(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, a record, opening string) (childlists.Sight, error) {
	if a.list == "" || s.ChildLists == nil {
		return childlists.Sight{}, nil
	}
	students, err := askedStudents(ctx, tx, a.id)
	if err != nil {
		return childlists.Sight{}, err
	}
	return s.ChildLists.Tells(ctx, tx, now, p, a.list, opening, students)
}

// missingFamilies are those that have not answered every question; sees as for askedFamilies.
func missingFamilies(ctx context.Context, tx pgx.Tx, now time.Time, id string, sees func(student string) bool) ([]*childlists.Unit, error) {
	all, err := askedFamilies(ctx, tx, now, id, sees)
	if err != nil {
		return nil, err
	}
	list, err := column(ctx, tx, `SELECT list_id::text FROM announcements WHERE announcement_id = $1::uuid AND list_id IS NOT NULL`, id)
	if err != nil || len(list) == 0 {
		return nil, err // the list is gone, nobody asks any more
	}
	rows, err := tx.Query(ctx, `
		SELECT f.per_family, ARRAY(SELECT a.unit_id::text FROM child_list_answers a WHERE a.field_id = f.field_id) FROM child_list_fields f WHERE f.list_id = $1::uuid`, list[0])
	if err != nil {
		return nil, err
	}
	var perFamily bool
	var units []string
	open := map[*childlists.Unit]bool{}
	_, err = pgx.ForEachRow(rows, []any{&perFamily, &units}, func() error {
		have := map[string]bool{}
		for _, id := range units {
			have[id] = true
		}
		for _, u := range all {
			if perFamily {
				open[u] = open[u] || !have[u.ID]
			} else {
				open[u] = open[u] || slices.ContainsFunc(u.Students, func(id string) bool { return !have[id] })
			}
		}
		return nil
	})
	return slices.DeleteFunc(all, func(u *childlists.Unit) bool { return !open[u] }), err
}

// reachable are the members of the families who are told and have access.
func reachable(families []*childlists.Unit) (out []recipient) {
	for _, u := range families {
		for _, m := range u.Members {
			if m.Told && m.Access {
				out = append(out, recipient{user: m.User, student: m.Student})
			}
		}
	}
	return out
}

// unansweredRequests are the requests that run and for which the reader's family has not answered everything.
func unansweredRequests(ctx context.Context, tx pgx.Tx, r reader) ([]record, error) {
	rows, err := tx.Query(ctx, selectRecord+`
		WHERE a.kind = 'REQUEST' AND a.state = 'PUBLISHED' AND a.answer_until >= $2::date AND EXISTS (
			SELECT 1 FROM announcement_students x WHERE x.announcement_id = a.announcement_id AND x.left_on IS NULL AND x.student_id = ANY($1::uuid[]))`, r.inCustody(), iso(r.today))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		return nil, err
	}
	var out []record
	for _, a := range list {
		q, err := questionsOf(ctx, tx, r, a)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(q, func(x question) bool { return !x.answered }) {
			out = append(out, a)
		}
	}
	return out, nil
}

// question is one that a guardian answers: for her family or for one of her children.
type question struct {
	field    *corev1.ChildListOwnField
	unit     childlists.Unit
	child    string
	answered bool
}

// questionsOf are the questions of a request to the reader, those to the family first.
func questionsOf(ctx context.Context, tx pgx.Tx, r reader, a record) ([]question, error) {
	list, ok, err := childlists.AskedOf(ctx, tx, a.list)
	if err != nil || !ok {
		return nil, err
	}
	students, err := askedStudents(ctx, tx, a.id)
	if err != nil {
		return nil, err
	}
	families, err := childlists.Families(ctx, tx, r.today, students)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(families, func(u *childlists.Unit) bool {
		return slices.ContainsFunc(u.Members, func(m childlists.Member) bool { return m.User == r.p.UserID })
	})
	if i < 0 {
		return nil, nil
	}
	mine := families[i]
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY first_name, student_id`, mine.Students)
	if err != nil {
		return nil, err
	}
	type child struct{ id, name string }
	var children []child
	var c child
	if _, err := pgx.ForEachRow(rows, []any{&c.id, &c.name}, func() error {
		// In one household a child can be one parent's alone.
		if r.kids[c.id].custody {
			children = append(children, c)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var out []question
	for _, f := range list.Fields {
		if f.PerFamily {
			out = append(out, question{field: f, unit: *mine})
		}
	}
	for _, c := range children {
		for _, f := range list.Fields {
			if !f.PerFamily {
				out = append(out, question{field: f, unit: childlists.Child(c.id), child: c.name})
			}
		}
	}
	units := []string{mine.ID}
	for _, c := range children {
		units = append(units, c.id)
	}
	have, err := column(ctx, tx, `SELECT a.field_id::text || a.unit_id::text FROM child_list_answers a JOIN child_list_fields f USING (field_id) WHERE f.list_id = $1::uuid AND a.unit_id = ANY($2::uuid[])`,
		list.ID, units)
	for i, q := range out {
		out[i].answered = slices.Contains(have, q.field.Id+q.unit.ID)
	}
	return out, err
}

// openRequest is the request of a list that is not taken back, "" for none; lock is as for load.
func openRequest(ctx context.Context, tx pgx.Tx, list, lock string) (record, bool, error) {
	id, err := column(ctx, tx, `SELECT announcement_id::text FROM announcements WHERE list_id = $1::uuid AND state = 'PUBLISHED'`, list)
	if err != nil || len(id) == 0 {
		return record{}, false, err
	}
	a, err := loadAny(ctx, tx, id[0], lock)
	return a, err == nil && a.state == published, err
}

// reached is a list as p has it with its request, and the children who are or would be asked.
type reached struct {
	childlists.Reach
	a       record
	open    bool
	fresh   []string // on the list and not asked
	foreign bool     // some of those she may not write to
}

// asking is what the calls about the request of a list name: the list, whom of it, and the opening of the page.
type asking interface {
	GetListId() string
	GetSiteId() string
	GetLevelId() string
	GetOpeningId() string
}

func (s *Service) reached(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req asking, lock string) (r reached, err error) {
	if s.ChildLists == nil {
		return r, missing("list")
	}
	if r.Reach, err = s.ChildLists.Reached(ctx, tx, now, p, req.GetListId(), req.GetSiteId(), req.GetLevelId(), req.GetOpeningId()); err != nil {
		return r, err
	}
	r.May = r.May && authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionAnnouncementsWrite)
	if r.a, r.open, err = openRequest(ctx, tx, r.List.ID, lock); err != nil {
		return r, err
	}
	r.fresh = r.Students
	if r.open {
		if r.Sight, err = s.tells(ctx, tx, p, now, r.a, canonical(req.GetOpeningId())); err != nil {
			return r, err
		}
		had, err := askedStudents(ctx, tx, r.a.id)
		if err != nil {
			return r, err
		}
		r.fresh = slices.DeleteFunc(slices.Clone(r.Students), func(id string) bool { return slices.Contains(had, id) })
	}
	if !r.May || len(r.fresh) == 0 {
		return r, nil
	}
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return r, err
	}
	if !isOffice(p) {
		own, err := s.ownStudents(ctx, tx, day, p.UserID)
		if err != nil {
			return r, err
		}
		r.foreign = slices.ContainsFunc(r.fresh, func(id string) bool { return !slices.Contains(own, id) })
	}
	return r, nil
}

// GetListRequest reads how the request of a list stands.
func (s RequestService) GetListRequest(ctx context.Context, req *commv1.GetListRequestRequest) (*commv1.GetListRequestResponse, error) {
	out := &commv1.GetListRequestResponse{}
	return out, s.opened(ctx, "reading the request of a list", func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Request, err = s.state(ctx, tx, p, now, req)
		return err
	})
}

// looked opens a list before a command about its request, in a transaction of its own: the log keeps what was read to find out whom it reaches, also when the command is refused.
func (s *Service) looked(ctx context.Context, req asking) error {
	return s.opened(ctx, "reading the children of a request", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		_, err := s.reached(ctx, tx, p, now, req, "")
		return err
	})
}

// state is how the request stands for whoever has the list. Every number and every name goes by her sight, once it was sent also without her own children and her own
// household, because it tells who has answered.
func (s *Service) state(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req asking) (*commv1.ListRequest, error) {
	r, err := s.reached(ctx, tx, p, now, req, "")
	if err != nil {
		return nil, err
	}
	out := &commv1.ListRequest{MaySend: r.May, Foreign: r.foreign, HintDays: 3}
	students := r.Students
	if r.open {
		a := r.a
		out.AnnouncementId, out.Version, out.AnswerUntil, out.HintDays = a.id, a.version, wireDay(a.answerUntil), a.hintDays
		out.Over, out.SentAt = a.answerUntil.Before(dayOf(now)), timestamppb.New(*a.publishedAt)
		if students, err = askedStudents(ctx, tx, a.id); err != nil {
			return nil, err
		}
		students = slices.DeleteFunc(students, func(id string) bool { return !r.Sight.ReadsAnswers(id) })
		out.NewChildren = r.Sight.Names(r.fresh)
		left, err := missingFamilies(ctx, tx, now, a.id, r.Sight.ReadsAnswers)
		if err != nil {
			return nil, err
		}
		out.Missing = int32(len(slices.DeleteFunc(left, r.Sight.Hers)))
		var last *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM comm_sendings WHERE related_id = $1::uuid AND kind = $2`, a.id, KindReminder).Scan(&last); err != nil {
			return nil, err
		}
		if last != nil {
			out.RemindedAt = timestamppb.New(*last)
		}
	}
	families, err := childlists.Families(ctx, tx, dayOf(now), students)
	if err != nil {
		return nil, err
	}
	alone := slices.Clone(students)
	for _, u := range families {
		alone = slices.DeleteFunc(alone, func(id string) bool { return slices.Contains(u.Students, id) })
	}
	if r.open {
		families = slices.DeleteFunc(families, r.Sight.Hers)
	}
	out.Families = int32(len(families))
	for _, u := range families {
		if len(reachable([]*childlists.Unit{u})) == 0 && p.Roles&(authz.Office|authz.RoleTeacher) != 0 {
			out.WithoutAccess = append(out.WithoutAccess, u.Name())
		}
	}
	out.WithoutFamily = r.Sight.Names(alone)
	return out, nil
}

func parseAnswerUntil(ok bool, day, today time.Time, hint int32) error {
	if !ok || day.Before(today) {
		return invalid("answer_until")
	}
	if hint < 0 || hint > maxHintDays {
		return invalid("hint_days")
	}
	return nil
}

// SendListRequest asks the families of the children on a list.
func (s RequestService) SendListRequest(ctx context.Context, req *commv1.SendListRequestRequest) (*commv1.SendListRequestResponse, error) {
	out := &commv1.SendListRequestResponse{}
	again := func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Request, err = s.state(ctx, tx, p, now, req)
		return err
	}
	if err := s.looked(ctx, req); err != nil {
		return nil, err
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SendListRequest", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		until, ok := parseDay(req.GetAnswerUntil())
		if err := parseAnswerUntil(ok, until, dayOf(now), req.GetHintDays()); err != nil {
			return err
		}
		// Two clicks at once follow each other, and nobody changes the questions meanwhile.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM child_lists WHERE list_id = NULLIF($1, '')::uuid FOR UPDATE`, uuidOr(req.GetListId())); err != nil {
			return err
		}
		r, err := s.reached(ctx, tx, p, now, req, "")
		switch {
		case err != nil:
			return err
		case !r.May:
			return denied("list")
		case r.open:
			return refused("asked")
		case len(r.List.Fields) == 0:
			return refused("fields")
		case r.foreign:
			return denied("audience")
		}
		families, err := childlists.Families(ctx, tx, dayOf(now), r.Students)
		if err != nil {
			return err
		}
		if len(families) == 0 {
			return refused("empty")
		}
		if err := childlists.Ask(ctx, tx, r.List.ID); err != nil {
			return err
		}
		name := []rune(r.List.Title)
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO announcements (kind, state, title, body, author_user_id, audience_kind, group_name, answer_until, list_id, hint_days, created_at, updated_at, published_at)
			VALUES ('REQUEST', 'PUBLISHED', $1, $2, $3::uuid, 'GROUP', $4, $5, $6::uuid, $7, $8, $8, $8) RETURNING announcement_id::text`,
			r.List.Title, r.List.Note, p.UserID, strings.TrimSpace(string(name[:min(len(name), 60)])), until, r.List.ID, req.GetHintDays(), now).Scan(&id); err != nil {
			return err
		}
		if err := s.ask(ctx, tx, p, now, id, r.Students); err != nil {
			return err
		}
		return again(tx, p, now)
	}, again)
}

// uuidOr is an ID as the database reads it, "" for what is none.
func uuidOr(id string) string {
	if !isUUID(id) {
		return ""
	}
	return id
}

// ask adds children to a request and tells their families.
func (s *Service) ask(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string, students []string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO announcement_students (announcement_id, student_id) SELECT $1::uuid, unnest($2::uuid[])
		ON CONFLICT (announcement_id, student_id) DO UPDATE SET left_on = NULL`, id, students); err != nil {
		return err
	}
	a, err := loadAny(ctx, tx, id, "")
	if err != nil {
		return err
	}
	families, err := childlists.Families(ctx, tx, dayOf(now), students)
	if err != nil {
		return err
	}
	if err := send(ctx, tx, now, p.UserID, KindPublished, id, notify.Params{Subject: a.title, Before: request, From: dayText(a.answerUntil)}, oncePerPerson(reachable(families))); err != nil {
		return err
	}
	if err := hintLater(ctx, tx, now, a); err != nil {
		return err
	}
	return s.requestChanged(ctx, tx, now, a)
}

// requestChanged tells the pages of the families and of whoever has the list.
func (s *Service) requestChanged(ctx context.Context, tx pgx.Tx, now time.Time, a record) error {
	if a.list != "" {
		if err := childlists.Changed(ctx, tx, now, a.list); err != nil {
			return err
		}
	}
	return s.changed(ctx, tx, now, a)
}

// ExtendListRequest asks also the families of the children who came to the list since.
func (s RequestService) ExtendListRequest(ctx context.Context, req *commv1.ExtendListRequestRequest) (*commv1.ExtendListRequestResponse, error) {
	out := &commv1.ExtendListRequestResponse{}
	again := func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Request, err = s.state(ctx, tx, p, now, req)
		return err
	}
	if err := s.looked(ctx, req); err != nil {
		return nil, err
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "ExtendListRequest", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, err := s.reached(ctx, tx, p, now, req, " FOR UPDATE OF a")
		switch {
		case err != nil:
			return err
		case !r.May:
			return denied("list")
		case !r.open:
			return refused("not_asked")
		case r.a.answerUntil.Before(dayOf(now)):
			return refused("over")
		case len(r.fresh) == 0:
			return refused("empty")
		case r.foreign:
			return denied("audience")
		}
		if err := s.ask(ctx, tx, p, now, r.a.id, r.fresh); err != nil {
			return err
		}
		return again(tx, p, now)
	}, again)
}

// ChangeListRequest changes the last day and the hint.
func (s RequestService) ChangeListRequest(ctx context.Context, req *commv1.ChangeListRequestRequest) (*commv1.ChangeListRequestResponse, error) {
	out := &commv1.ChangeListRequestResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "ChangeListRequest", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := manageAny(ctx, tx, p, req.GetAnnouncementId(), req.GetVersion())
		if err != nil {
			return err
		}
		if a.kind != request {
			return missing("announcement")
		}
		if a.state != published {
			return refused("cancelled")
		}
		until, ok := parseDay(req.GetAnswerUntil())
		moved := !until.Equal(*a.answerUntil)
		from := dayOf(now)
		if !moved {
			from = until // the day it has stays, also when it has passed
		}
		if err := parseAnswerUntil(ok, until, from, req.GetHintDays()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE announcements SET answer_until = $2, hint_days = $3, updated_at = $4, row_version = row_version + 1 WHERE announcement_id = $1::uuid`,
			a.id, until, req.GetHintDays(), now); err != nil {
			return err
		}
		if moved {
			if err := s.follow(ctx, tx, now, a, false); err != nil {
				return err
			}
			payload, err := proto.Marshal(&commv1.AnnouncementChange{Fields: []*commv1.FieldChange{{Field: "answer_until", Before: iso(*a.answerUntil), After: iso(until)}}})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO announcement_changes (announcement_id, changed_at, changed_by, payload) VALUES ($1::uuid, $2, $3::uuid, $4)`, a.id, now, p.UserID, payload); err != nil {
				return err
			}
			left, err := missingFamilies(ctx, tx, now, a.id, nil)
			if err != nil {
				return err
			}
			if err := send(ctx, tx, now, p.UserID, KindRequestDeadline, a.id, notify.Params{Subject: a.title, Before: request, From: iso(until)}, oncePerPerson(reachable(left))); err != nil {
				return err
			}
		}
		a.answerUntil, a.hintDays = &until, req.GetHintDays()
		if err := hintLater(ctx, tx, now, a); err != nil {
			return err
		}
		return s.requestChanged(ctx, tx, now, a)
	})
}

// GetListQuestions reads the questions to the caller's family.
func (s RequestService) GetListQuestions(ctx context.Context, req *commv1.GetListQuestionsRequest) (*commv1.GetListQuestionsResponse, error) {
	out := &commv1.GetListQuestionsResponse{}
	return out, s.read(ctx, "reading the questions of a list", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, a, err := s.askedOf(ctx, tx, p, now, req.GetAnnouncementId(), "")
		if err != nil {
			return err
		}
		out.AnswerUntil, out.Over = wireDay(a.answerUntil), a.answerUntil.Before(r.today)
		out.MayAnswer = a.state == published && !out.Over
		list, err := questionsOf(ctx, tx, r, a)
		if err != nil || len(list) == 0 {
			return err
		}
		fields := make([]string, len(list))
		for i, q := range list {
			fields[i] = q.field.Id
		}
		got, err := s.ChildLists.Answers(ctx, tx, slices.Compact(slices.Sorted(slices.Values(fields))))
		if err != nil {
			return err
		}
		for _, q := range list {
			at := got[q.field.Id][q.unit.ID]
			out.Questions = append(out.Questions, &commv1.ListQuestion{FieldId: q.field.Id, Name: q.field.Name, Kind: q.field.Kind, Options: childlists.OptionsOf(q.field),
				UnitId: q.unit.ID, ChildName: q.child, Value: at.Value, Unreadable: at.Unreadable, Answered: q.answered})
		}
		return nil
	})
}

// askedOf loads a request for somebody who was asked.
func (s *Service) askedOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id, lock string) (reader, record, error) {
	r, err := s.readerOf(ctx, tx, p, now)
	if err != nil {
		return r, record{}, err
	}
	a, err := r.readableAny(ctx, tx, id, lock)
	if err == nil && a.kind != request {
		err = missing("announcement")
	}
	return r, a, err
}

// AnswerListQuestions keeps the answers of a guardian.
func (s RequestService) AnswerListQuestions(ctx context.Context, req *commv1.AnswerListQuestionsRequest) (*commv1.AnswerListQuestionsResponse, error) {
	out := &commv1.AnswerListQuestionsResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "AnswerListQuestions", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		// Whoever moves the last day or takes the request back comes before or after.
		r, a, err := s.askedOf(ctx, tx, p, now, req.GetAnnouncementId(), " FOR SHARE OF a")
		switch {
		case err != nil:
			return err
		case a.state != published:
			return refused("cancelled")
		case a.answerUntil.Before(r.today):
			return refused("late")
		case len(req.GetAnswers()) == 0 || len(req.GetAnswers()) > maxAnswers:
			return invalid("value")
		}
		list, err := questionsOf(ctx, tx, r, a)
		if err != nil {
			return err
		}
		// In one order, so that both parents at once never wait for each other.
		for _, x := range req.GetAnswers() {
			if !slices.ContainsFunc(list, func(q question) bool {
				return q.field.Id == canonical(x.GetFieldId()) && q.unit.ID == canonical(x.GetUnitId())
			}) {
				return denied("question")
			}
		}
		slices.SortStableFunc(list, func(a, b question) int { return strings.Compare(a.field.Id+a.unit.ID, b.field.Id+b.unit.ID) })
		for _, q := range list {
			for _, x := range req.GetAnswers() {
				if q.field.Id != canonical(x.GetFieldId()) || q.unit.ID != canonical(x.GetUnitId()) {
					continue
				}
				if err := s.ChildLists.Store(ctx, tx, now, p.UserID, q.field, q.unit, x.GetValue()); err != nil {
					return err
				}
			}
		}
		return s.requestChanged(ctx, tx, now, a)
	})
}

// requestFilled follows an answer that the school entered on a list whose parents are asked: after the last day only the office and the owner of the list enter one, and the
// family is told, once a day however much is entered.
func (s *Service) requestFilled(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list string, unit childlists.Unit) error {
	a, open, err := openRequest(ctx, tx, list, " FOR SHARE OF a")
	if err != nil || !open {
		return err
	}
	if a.answerUntil.Before(dayOf(now)) && !isOffice(p) && a.manager != p.UserID {
		return denied("late")
	}
	students, err := askedStudents(ctx, tx, a.id)
	if err != nil {
		return err
	}
	students = slices.DeleteFunc(students, func(id string) bool { return !slices.Contains(unit.Students, id) })
	families, err := childlists.Families(ctx, tx, dayOf(now), students)
	if err != nil {
		return err
	}
	if len(unit.Members) > 0 { // the answer of one family, not of the child
		families = slices.DeleteFunc(families, func(u *childlists.Unit) bool { return u.ID != unit.ID })
	}
	z := now.In(clock.Zurich)
	told, err := column(ctx, tx, `
		SELECT r.user_id::text FROM comm_sending_recipients r JOIN comm_sendings s USING (sending_id) WHERE s.related_id = $1::uuid AND s.kind = $2 AND s.created_at >= $3`,
		a.id, KindRequestFilled, time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, clock.Zurich))
	if err != nil {
		return err
	}
	to := slices.DeleteFunc(oncePerPerson(reachable(families)), func(r recipient) bool { return slices.Contains(told, r.user) })
	if err := send(ctx, tx, now, p.UserID, KindRequestFilled, a.id, notify.Params{Subject: a.title, Before: request}, to); err != nil {
		return err
	}
	return s.changed(ctx, tx, now, a)
}

// requestRemoved takes the request of a list back that is deleted.
func (s *Service) requestRemoved(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list string) error {
	a, open, err := openRequest(ctx, tx, list, " FOR UPDATE OF a")
	if err != nil || !open {
		return err
	}
	return s.cancel(ctx, tx, p, now, a, "")
}

// hintLater queues the look whether answers are missing, some days before the last one; when those have passed already, the next morning.
func hintLater(ctx context.Context, tx pgx.Tx, now time.Time, a record) error {
	if a.hintDays == 0 {
		return nil
	}
	day := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), followHour, 0, 0, 0, clock.Zurich)
	}
	at := day(a.answerUntil.AddDate(0, 0, -int(a.hintDays)))
	if !at.After(now) {
		at = day(dayOf(now).AddDate(0, 0, 1))
	}
	if at.After(day(*a.answerUntil)) {
		return nil
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobRequestHint, Payload: stringPayload(a.id), RunAt: at,
		IdempotencyKey: JobRequestHint + ":" + a.id + ":" + iso(*a.answerUntil) + ":" + strconv.Itoa(int(a.hintDays)) + ":" + iso(dayOf(at))})
}

// hinted are those who hear that answers are missing: the owner of the list while she may still ask, else the office.
func hinted(ctx context.Context, tx pgx.Tx, now time.Time, a record) ([]session.Principal, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text, roles_at(user_id, roles, $1) FROM users WHERE status <> 'LOCKED' AND (user_id = NULLIF($2, '')::uuid OR roles_at(user_id, roles, $1) & $3 <> 0) ORDER BY user_id`,
		now, a.manager, int32(authz.Office))
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p session.Principal, err error) { return p, r.Scan(&p.UserID, &p.Roles) })
	if i := slices.IndexFunc(all, func(p session.Principal) bool {
		return p.UserID == a.manager && authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionAnnouncementsWrite)
	}); i >= 0 {
		return all[i : i+1], err
	}
	return slices.DeleteFunc(all, func(p session.Principal) bool { return !isOffice(p) }), err
}

// requestHintJob reminds the owner of a list, or the office once she has left the team, that families have not answered: once for each last day, and not before the time
// she set. Each reads the number that the card of the list shows her, and none where the card asks for the second factor, which a job cannot do.
func (s *Service) requestHintJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		s.Log.Error("comm: a job cannot be read", "class", "payload")
		return nil
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		today := dayOf(now)
		rows, err := tx.Query(ctx, selectRecord+`
			WHERE a.announcement_id = $1::uuid AND a.state = 'PUBLISHED' AND a.list_id IS NOT NULL AND a.hint_days > 0
			  AND a.hinted_for IS DISTINCT FROM a.answer_until AND $2::date BETWEEN a.answer_until - a.hint_days AND a.answer_until FOR UPDATE OF a`, id.GetValue(), iso(today))
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanRecord)
		if err != nil || len(list) == 0 {
			return err
		}
		a := list[0]
		if err := s.follow(ctx, tx, now, a, false); err != nil {
			return err
		}
		to, err := hinted(ctx, tx, now, a)
		if err != nil {
			return err
		}
		batch, told := notify.NewBatch("", now), false
		for _, p := range to {
			sight, err := s.sight(ctx, tx, p, now, a)
			if err != nil {
				return err
			}
			left, err := missingFamilies(ctx, tx, now, a.id, sight.ReadsAnswers)
			if err != nil {
				return err
			}
			if left = slices.DeleteFunc(left, sight.Hers); len(left) == 0 {
				continue
			}
			told = true
			missing := strconv.Itoa(len(left))
			if sight.Confirms() {
				missing = ""
			}
			if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindRequestHint, SubjectKind: notify.SubjectAccount, SubjectID: p.UserID, RelatedID: a.list,
				Params: notify.Params{Subject: a.title, After: missing, From: dayText(a.answerUntil)}}, p.UserID); err != nil {
				return err
			}
		}
		if !told {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE announcements SET hinted_for = answer_until WHERE announcement_id = $1::uuid`, a.id); err != nil {
			return err
		}
		return batch.Close(ctx, tx)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}
