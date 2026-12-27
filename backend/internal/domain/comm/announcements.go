package comm

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The page of a list: how many announcements it holds when the caller names no number, and at most.
const (
	listed    = 50
	maxListed = 5000
)

// AnnouncementService implements the service of the same name.
type AnnouncementService struct {
	commv1.UnimplementedAnnouncementServiceServer
	*Service
}

// The states and kinds as the table stores them.
const (
	draft     = "DRAFT"
	published = "PUBLISHED"
	cancelled = "CANCELLED"

	letter = "LETTER"
	event  = "EVENT"
	// consent is a consent form.
	consent = "CONSENT"
	// request are the questions of a list of children (requests.go).
	request = "REQUEST"
)

var kindNames = map[commv1.AnnouncementKind]string{
	commv1.AnnouncementKind_ANNOUNCEMENT_KIND_LETTER:  letter,
	commv1.AnnouncementKind_ANNOUNCEMENT_KIND_EVENT:   event,
	commv1.AnnouncementKind_ANNOUNCEMENT_KIND_CONSENT: consent,
	commv1.AnnouncementKind_ANNOUNCEMENT_KIND_REQUEST: request,
}

func kindOf(name string) commv1.AnnouncementKind {
	for k, n := range kindNames {
		if n == name {
			return k
		}
	}
	return commv1.AnnouncementKind_ANNOUNCEMENT_KIND_UNSPECIFIED
}

func stateOf(name string) commv1.AnnouncementState {
	switch name {
	case published:
		return commv1.AnnouncementState_ANNOUNCEMENT_STATE_PUBLISHED
	case cancelled:
		return commv1.AnnouncementState_ANNOUNCEMENT_STATE_CANCELLED
	}
	return commv1.AnnouncementState_ANNOUNCEMENT_STATE_DRAFT
}

// record is a stored announcement.
type record struct {
	id, kind, state, title, body string
	author, authorName           string
	// manager answers for it: the author, and for the questions of a list whoever has the list, also when the office asked for her.
	manager                    string
	audience                   string
	group                      string
	day, until                 *time.Time
	from, to, place            string
	registration               bool
	questions                  []string
	updated                    time.Time
	publishedAt, cancelledAt   *time.Time
	cancelledBy, cancelMessage string
	version                    int64
	ids, names                 []string // of the audience
	question                   string   // of a consent form
	answerUntil                *time.Time
	edition                    int32  // the version of a consent form
	list                       string // of a request
	hintDays                   int32
}

// managerOf is the account of the manager of an announcement a.
const managerOf = `coalesce((SELECT o.owner_id FROM child_lists o WHERE o.list_id = a.list_id), a.author_user_id)`

const selectRecord = `
	SELECT a.announcement_id::text, a.kind, a.state, a.title, a.body, coalesce(a.author_user_id::text, ''),
	       coalesce(u.first_name || ' ' || u.last_name, ''), a.audience_kind, coalesce(a.group_name, ''), a.event_day, a.register_until,
	       coalesce(to_char(a.starts_at, 'HH24:MI'), ''), coalesce(to_char(a.ends_at, 'HH24:MI'), ''), coalesce(a.place, ''), a.registration, a.questions,
	       a.updated_at, a.published_at, a.cancelled_at, coalesce(cu.first_name || ' ' || cu.last_name, ''), coalesce(a.cancel_message, ''), a.row_version,
	       ARRAY(SELECT coalesce(x.level_id, x.class_id, x.student_id, x.offering_id)::text FROM announcement_audiences x WHERE x.announcement_id = a.announcement_id ORDER BY 1),
	       ARRAY(SELECT coalesce(l.name, c.name) FROM announcement_audiences x LEFT JOIN school_levels l ON l.level_id = x.level_id
	             LEFT JOIN classes c ON c.class_id = x.class_id
	             WHERE x.announcement_id = a.announcement_id AND x.student_id IS NULL AND x.offering_id IS NULL ORDER BY l.grade_from, c.name),
	       coalesce(a.consent_question, ''), a.answer_until, a.consent_version, coalesce(a.list_id::text, ''), a.hint_days,
	       coalesce(` + managerOf + `::text, '')
	FROM announcements a LEFT JOIN users u ON u.user_id = a.author_user_id LEFT JOIN users cu ON cu.user_id = a.cancelled_by`

func scanRecord(r pgx.CollectableRow) (a record, err error) {
	err = r.Scan(&a.id, &a.kind, &a.state, &a.title, &a.body, &a.author, &a.authorName, &a.audience, &a.group, &a.day, &a.until, &a.from, &a.to, &a.place,
		&a.registration, &a.questions, &a.updated, &a.publishedAt, &a.cancelledAt, &a.cancelledBy, &a.cancelMessage, &a.version, &a.ids, &a.names, &a.question, &a.answerUntil, &a.edition, &a.list, &a.hintDays, &a.manager)
	return a, err
}

// load reads one announcement; lock is "", " FOR SHARE OF a" or " FOR UPDATE OF a". An unknown one is NOT_FOUND, and so are the questions of a list: whom they reached
// is told by the list alone, as each may know of it (childlists.Sight). A call that knows them asks loadAny, manageAny or readableAny, and TestListRequest_rights names it.
func load(ctx context.Context, tx pgx.Tx, id, lock string) (record, error) {
	return closed(loadAny(ctx, tx, id, lock))
}

func closed(a record, err error) (record, error) {
	if err == nil && a.kind == request {
		return record{}, missing("announcement")
	}
	return a, err
}

func loadAny(ctx context.Context, tx pgx.Tx, id, lock string) (record, error) {
	if !isUUID(id) {
		return record{}, invalid("announcement_id")
	}
	rows, err := tx.Query(ctx, selectRecord+` WHERE a.announcement_id = $1::uuid`+lock, id)
	if err != nil {
		return record{}, err
	}
	a, err := pgx.CollectOneRow(rows, scanRecord)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, missing("announcement")
	}
	return a, err
}

// managedBy: the author while she still sends announcements, of the questions of a list its owner, and the school admin, change it and read its counters; a request is
// also the secretary's.
func (a record) managedBy(p session.Principal) bool {
	return isAdmin(p) || a.kind == request && isOffice(p) || (a.manager == p.UserID && authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionAnnouncementsWrite))
}

// overOn: the day of the event has passed.
func (a record) overOn(today time.Time) bool { return a.day != nil && a.day.Before(today) }

// lateOn: the last day of the registration has passed.
func (a record) lateOn(today time.Time) bool { return a.until != nil && a.until.Before(today) }

func (a record) event() *commv1.EventDetails {
	if a.kind != event {
		return nil
	}
	return &commv1.EventDetails{Day: wireDay(a.day), StartsAt: a.from, EndsAt: a.to, Place: a.place, Registration: a.registration,
		RegisterUntil: wireDay(a.until), Questions: a.questions}
}

// consent is what a consent form asks; nil for another kind.
func (a record) consent() *commv1.ConsentDetails {
	if a.kind != consent {
		return nil
	}
	return &commv1.ConsentDetails{Question: a.question, AnswerUntil: wireDay(a.answerUntil), Version: a.edition}
}

// mayAnswer: a guardian with custody registers a child for an event before its day is over; one with consent authority answers a consent
// form as long as it stands.
func (a record) mayAnswer(k kid, today time.Time) bool {
	if a.kind == consent {
		return a.state == published && k.consents
	}
	return a.registration && a.state == published && !a.overOn(today) && k.custody
}

func (a record) audienceNames() []string {
	if a.group != "" {
		return []string{a.group}
	}
	return a.names
}

// reader is what decides which announcements a person reads: the children she belongs to the family of, and for staff the children
// she looks after or the whole office.
type reader struct {
	p     session.Principal
	today time.Time
	kids  map[string]kid
	// charges are the students a teacher is responsible for.
	charges map[string]bool
	// teaches are the offerings she teaches; she reads what a colleague writes to their participants.
	teaches []string
}

func (s *Service) readerOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time) (r reader, err error) {
	r = reader{p: p, today: dayOf(now), charges: map[string]bool{}, teaches: []string{}}
	if r.kids, err = family(ctx, tx, r.today, p.UserID); err != nil {
		return r, err
	}
	if p.Roles.Has(authz.RoleTeacher) {
		day, err := schoolDay(ctx, tx, r.today)
		if err != nil {
			return r, err
		}
		if r.charges, err = looksAfter(ctx, tx, day, p.UserID); err != nil {
			return r, err
		}
		groups, err := s.People.Taught(ctx, tx, day, p.UserID)
		if err != nil {
			return r, err
		}
		for _, g := range groups {
			r.teaches = append(r.teaches, g.ID)
		}
	}
	return r, nil
}

// sees is the SQL condition on an announcement a that the reader may read it: a published one that reached a child of hers or a
// student a teacher looks after, one to an offering she teaches, one to the whole school for every teacher, any for the office. The questions of a list are read by
// whoever answers them, the guardians with custody. Its arguments are args.
func (r reader) sees(first int) (string, []any) {
	n := func(i int) string { return "$" + strconv.Itoa(first+i) }
	return `a.state <> 'DRAFT' AND (` + n(0) + `::boolean OR (` + n(1) + `::boolean AND a.audience_kind = 'SCHOOL') OR EXISTS (
			SELECT 1 FROM announcement_students x WHERE x.announcement_id = a.announcement_id AND x.student_id = ANY(` + n(2) + `::uuid[])
			AND (a.kind <> 'EVENT' OR x.student_id <> ALL(` + n(3) + `::uuid[])) AND (a.kind <> 'REQUEST' OR x.left_on IS NULL AND x.student_id = ANY(` + n(5) + `::uuid[]))) OR EXISTS (
			SELECT 1 FROM announcement_audiences o WHERE o.announcement_id = a.announcement_id AND o.offering_id = ANY(` + n(4) + `::uuid[])))`,
		[]any{isOffice(r.p), r.p.Roles.Has(authz.RoleTeacher), append(keys(r.kids), keys(r.charges)...), r.withheld(), r.teaches, r.inCustody()}
}

// inCustody are the children the reader answers for.
func (r reader) inCustody() []string {
	out := []string{}
	for id, k := range r.kids {
		if k.custody {
			out = append(out, id)
		}
	}
	return out
}

// withheld are the children whose events the reader does not see: a pickup restriction names her (REQ-CUST-SAFE-012), and an event says when
// and where the child will be. The letters and consent forms about them stay readable.
func (r reader) withheld() []string {
	out := []string{}
	for id, k := range r.kids {
		if k.withheld {
			out = append(out, id)
		}
	}
	return out
}

// readable loads an announcement the reader may read or manages; any other answers like an unknown one, and the questions of a list as for load.
func (r reader) readable(ctx context.Context, tx pgx.Tx, id, lock string) (record, error) {
	return closed(r.readableAny(ctx, tx, id, lock))
}

func (r reader) readableAny(ctx context.Context, tx pgx.Tx, id, lock string) (record, error) {
	a, err := loadAny(ctx, tx, id, lock)
	if err != nil || a.managedBy(r.p) {
		return a, err
	}
	cond, args := r.sees(2)
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcements a WHERE a.announcement_id = $1::uuid AND `+cond+`)`, append([]any{id}, args...)...).
		Scan(&ok); err != nil {
		return a, err
	}
	if !ok {
		return a, missing("announcement")
	}
	return a, nil
}

// answers reads the registrations of the reader's children in the announcements, by announcement: one entry per child it reached, with
// what holds and the open requests of its guardians. Who answered a consent form stands in its decisions, for whoever may consent.
func (r reader) answers(ctx context.Context, tx pgx.Tx, list []record) (map[string][]*commv1.ChildRegistration, error) {
	byID := map[string]record{}
	for _, a := range list {
		byID[a.id] = a
	}
	late, err := lateRequests(ctx, tx, keys(byID), keys(r.kids), r.p.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT s.announcement_id::text, s.student_id::text, st.first_name, r.coming, coalesce(r.answers, '{}'), CASE WHEN a.kind = 'CONSENT' THEN '' ELSE coalesce(u.first_name || ' ' || u.last_name, '') END,
		       CASE WHEN a.kind = 'CONSENT' THEN NULL ELSE r.answered_at END, s.left_on IS NOT NULL
		FROM announcement_students s JOIN announcements a USING (announcement_id) JOIN students st USING (student_id)
		LEFT JOIN announcement_responses r ON r.announcement_id = s.announcement_id AND r.student_id = s.student_id
		LEFT JOIN users u ON u.user_id = r.answered_by
		WHERE s.announcement_id = ANY($1::uuid[]) AND s.student_id = ANY($2::uuid[])
		ORDER BY st.first_name, st.student_id`, keys(byID), keys(r.kids))
	if err != nil {
		return nil, err
	}
	out := map[string][]*commv1.ChildRegistration{}
	var id, student, name, by string
	var coming *bool
	var given []bool
	var at *time.Time
	var left bool
	_, err = pgx.ForEachRow(rows, []any{&id, &student, &name, &coming, &given, &by, &at, &left}, func() error {
		a := byID[id]
		if a.kind == event && r.kids[student].withheld {
			return nil
		}
		if a.kind == consent && r.kids[student].self {
			// A student reads the form and never what her parents decided about her (PROFILES §3).
			return nil
		}
		if a.kind == request {
			return nil // its answers stand on the list (GetListQuestions)
		}
		row := &commv1.ChildRegistration{StudentId: student, FirstName: name, State: recorded(coming), Answers: slices.Clone(given), ByName: by,
			Left: left, MayAnswer: !left && a.mayAnswer(r.kids[student], r.today)}
		if at != nil {
			row.At = timestamppb.New(*at)
		}
		row.Holds, row.HoldingAnswers = row.State, row.Answers
		for _, q := range late[[2]string{id, student}] {
			if q.own {
				row.State, row.Answers, row.ByName, row.At = commv1.RegistrationState_REGISTRATION_STATE_REQUESTED, q.request.Answers, q.request.ByName, q.request.At
				row.AsksToCome, row.OwnRequest = q.request.AsksToCome, true
			} else {
				row.OtherRequests = append(row.OtherRequests, q.request)
			}
		}
		out[id] = append(out[id], row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Whoever may consent reads who answered what.
	answered, err := answersTo(ctx, tx, r.p, iso(r.today), `c.announcement_id = ANY($1::uuid[])`, keys(byID))
	for _, x := range answered {
		if !r.kids[x.student].consents {
			continue
		}
		if i := slices.IndexFunc(out[x.form], func(c *commv1.ChildRegistration) bool { return c.StudentId == x.student }); i >= 0 {
			out[x.form][i].Decisions = append(out[x.form][i].Decisions, x.decision)
		}
	}
	return out, err
}

// recorded is the registration that holds: none, coming or not.
func recorded(coming *bool) commv1.RegistrationState {
	switch {
	case coming == nil:
		return commv1.RegistrationState_REGISTRATION_STATE_OPEN
	case *coming:
		return commv1.RegistrationState_REGISTRATION_STATE_REGISTERED
	}
	return commv1.RegistrationState_REGISTRATION_STATE_NOT_COMING
}

// lateRequest is an open request after the deadline; own: the person asked for it, alone or with others.
type lateRequest struct {
	request *commv1.LateRequest
	own     bool
}

// lateRequests reads the open requests for the students, by announcement and student, the oldest first.
func lateRequests(ctx context.Context, tx pgx.Tx, announcements, students []string, person string) (map[[2]string][]lateRequest, error) {
	rows, err := tx.Query(ctx, `
		SELECT q.target_id::text, q.student_id::text, q.payload, q.requested_at, $3::uuid = q.requested_by OR $3::uuid = ANY(q.also_requested_by),
		       (SELECT string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY p.n) FROM unnest(ARRAY[q.requested_by] || q.also_requested_by) WITH ORDINALITY p(id, n) JOIN users u ON u.user_id = p.id)
		FROM override_requests q WHERE q.kind = $4 AND q.status = 'PENDING' AND q.target_id = ANY($1::uuid[]) AND q.student_id = ANY($2::uuid[])
		ORDER BY q.requested_at, q.request_id`, announcements, students, person, KindLate)
	if err != nil {
		return nil, err
	}
	out := map[[2]string][]lateRequest{}
	var id, student, names string
	var payload []byte
	var at time.Time
	var own bool
	_, err = pgx.ForEachRow(rows, []any{&id, &student, &payload, &at, &own, &names}, func() error {
		var asked commv1.RegisterChildRequest
		if err := proto.Unmarshal(payload, &asked); err != nil {
			return err
		}
		k := [2]string{id, student}
		out[k] = append(out[k], lateRequest{own: own, request: &commv1.LateRequest{ByName: names, At: timestamppb.New(at), AsksToCome: asked.GetComing(), Answers: asked.GetAnswers()}})
		return nil
	})
	return out, err
}

// openForFamily is the condition on an announcement a that its registration is open and nobody has answered for one of the children $1 of
// whom the person has custody, or of a consent form for one of $3, for whom she has consent authority; $2 is today.
const openForFamily = ` WHERE a.state = 'PUBLISHED' AND CASE WHEN a.kind = 'CONSENT' THEN a.answer_until >= $2::date
	ELSE a.registration AND a.register_until >= $2::date AND a.event_day >= $2::date END AND EXISTS (
	SELECT 1 FROM announcement_students x WHERE x.announcement_id = a.announcement_id AND x.left_on IS NULL
	  AND x.student_id = ANY(CASE WHEN a.kind = 'CONSENT' THEN $3::uuid[] ELSE $1::uuid[] END)
	  AND NOT EXISTS (SELECT 1 FROM announcement_responses r WHERE r.announcement_id = x.announcement_id AND r.student_id = x.student_id))
	ORDER BY coalesce(a.answer_until, a.register_until), a.announcement_id`

// ListAnnouncements lists what the caller reads and what she wrote, the newest first; what is to do is complete, however long the list.
func (s AnnouncementService) ListAnnouncements(ctx context.Context, req *commv1.ListAnnouncementsRequest) (*commv1.ListAnnouncementsResponse, error) {
	out := &commv1.ListAnnouncementsResponse{}
	return out, s.read(ctx, "listing the announcements", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		p = p.InView(req.GetView())
		r, err := s.readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		limit := min(int(req.GetLimit()), maxListed)
		if limit <= 0 {
			limit = listed
		}
		out.MayWrite = authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionAnnouncementsWrite)
		if out.MayWrite {
			// The view of the staff: what reached her own children stands in the view of the family.
			r.kids = map[string]kid{}
		}
		// One more than asked for tells whether there are more.
		collect := func(sql string, args ...any) (list []record, more bool, err error) {
			rows, err := tx.Query(ctx, selectRecord+sql, args...)
			if err != nil {
				return nil, false, err
			}
			list, err = pgx.CollectRows(rows, scanRecord)
			return list[:min(limit, len(list))], len(list) > limit, err
		}
		// The own ones and, for the school admin, all: they are managed, not received.
		if out.MayWrite {
			mine, more, err := collect(` WHERE `+managerOf+` = $1::uuid OR $2 ORDER BY a.state <> 'DRAFT', coalesce(a.published_at, a.updated_at) DESC, a.announcement_id DESC LIMIT $3`,
				p.UserID, isAdmin(p), limit+1)
			if err != nil {
				return err
			}
			out.MoreWritten = more
			if out.Written, err = managed(ctx, tx, r.today, mine); err != nil {
				return err
			}
		}
		cond, args := r.sees(3)
		got, more, err := collect(` WHERE NOT ($2 AND (`+managerOf+` IS NOT DISTINCT FROM $1::uuid OR $9)) AND `+cond+` ORDER BY a.published_at DESC, a.announcement_id DESC LIMIT $10`,
			append(append([]any{p.UserID, out.MayWrite}, args...), isAdmin(p), limit+1)...)
		if err != nil {
			return err
		}
		out.MoreReceived = more
		// The author sees who opened it by household: an information-only guardian and a student are not in the counter.
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM unnest($2::uuid[]) s WHERE may_confer($1::uuid, s, $3::date))`, p.UserID, keys(r.kids), iso(r.today)).
			Scan(&out.Counted); err != nil {
			return err
		}
		// Whoever writes reads what is to do for her own children in the view of the family.
		var todo []record
		if !out.MayWrite {
			custody, consents := []string{}, []string{}
			for id, k := range r.kids {
				if k.custody {
					custody = append(custody, id)
				}
				if k.consents {
					consents = append(consents, id)
				}
			}
			rows, err := tx.Query(ctx, selectRecord+openForFamily, custody, iso(r.today), consents)
			if err != nil {
				return err
			}
			if todo, err = pgx.CollectRows(rows, scanRecord); err != nil {
				return err
			}
			asked, err := unansweredRequests(ctx, tx, r)
			if err != nil {
				return err
			}
			todo = append(todo, asked...)
			slices.SortStableFunc(todo, func(a, b record) int { return cmp.Or(a.answerUntil, a.until).Compare(*cmp.Or(b.answerUntil, b.until)) })
		}
		toAnswer := map[string]bool{}
		for _, a := range todo {
			toAnswer[a.id] = a.kind == request
		}
		answers, err := r.answers(ctx, tx, append(slices.Clone(got), todo...))
		if err != nil {
			return err
		}
		opened, err := column(ctx, tx, `SELECT announcement_id::text FROM read_receipts WHERE user_id = $1::uuid`, p.UserID)
		if err != nil {
			return err
		}
		received := func(a record) *commv1.AnnouncementRow {
			row := a.row()
			row.Children, row.Unread, row.ToDo = answers[a.id], !slices.Contains(opened, a.id), toAnswer[a.id]
			for _, c := range row.Children {
				row.ToDo = row.ToDo || (c.MayAnswer && c.Holds == commv1.RegistrationState_REGISTRATION_STATE_OPEN && !a.lateOn(r.today) && (a.answerUntil == nil || !a.answerUntil.Before(r.today)))
			}
			return row
		}
		for _, a := range got {
			out.Received = append(out.Received, received(a))
		}
		for _, a := range todo {
			out.ToDo = append(out.ToDo, received(a))
		}
		return nil
	})
}

func (a record) row() *commv1.AnnouncementRow {
	at := a.updated
	if a.publishedAt != nil {
		at = *a.publishedAt
	}
	return &commv1.AnnouncementRow{Id: a.id, Kind: kindOf(a.kind), State: stateOf(a.state), Title: a.title, Audience: &commv1.Audience{Kind: audienceOf(a.audience), GroupName: a.group},
		AudienceNames: a.audienceNames(), AuthorName: a.authorName, At: timestamppb.New(at), Day: wireDay(a.day), RegisterUntil: wireDay(cmp.Or(a.until, a.answerUntil))}
}

// managed are the rows of whoever manages the announcements, with their counters.
func managed(ctx context.Context, tx pgx.Tx, today time.Time, list []record) ([]*commv1.AnnouncementRow, error) {
	ids := make([]string, len(list))
	for i, a := range list {
		ids[i] = a.id
	}
	type count struct{ students, registered, requests int32 }
	counts := map[string]count{}
	rows, err := tx.Query(ctx, `
		SELECT s.announcement_id::text, count(*), count(*) FILTER (WHERE r.coming),
		       (SELECT count(*) FROM override_requests q WHERE q.kind = $2 AND q.status = 'PENDING' AND q.target_id = s.announcement_id)
		FROM announcement_students s LEFT JOIN announcement_responses r USING (announcement_id, student_id)
		WHERE s.announcement_id = ANY($1::uuid[]) AND s.left_on IS NULL GROUP BY s.announcement_id`, ids, KindLate)
	if err != nil {
		return nil, err
	}
	var id string
	var c count
	if _, err := pgx.ForEachRow(rows, []any{&id, &c.students, &c.registered, &c.requests}, func() error { counts[id] = c; return nil }); err != nil {
		return nil, err
	}
	// The list shows the households that have read it where it has no registrations to count.
	var letters []string
	for _, a := range list {
		if a.state != draft && !a.registration && a.kind != consent && a.kind != request {
			letters = append(letters, a.id)
		}
	}
	reached, err := households(ctx, tx, today, letters)
	if err != nil {
		return nil, err
	}
	out := make([]*commv1.AnnouncementRow, len(list))
	for i, a := range list {
		if out[i] = a.row(); a.kind == request {
			continue // how it stands is told on its list, as each may know of it (childlists.Sight)
		}
		out[i].Students, out[i].Registered, out[i].Requests = counts[a.id].students, counts[a.id].registered, counts[a.id].requests
		out[i].HouseholdsRead, out[i].Households = counted(reached[a.id])
	}
	return out, nil
}

// GetAnnouncement reads one announcement.
func (s AnnouncementService) GetAnnouncement(ctx context.Context, req *commv1.GetAnnouncementRequest) (*commv1.GetAnnouncementResponse, error) {
	out := &commv1.GetAnnouncementResponse{}
	return out, s.read(ctx, "reading an announcement", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, err := s.readerOf(ctx, tx, p, now)
		if err != nil {
			return err
		}
		a, err := r.readableAny(ctx, tx, req.GetAnnouncementId(), "")
		if err != nil {
			return err
		}
		// A notice about her own child opens in every view; what she manages only in that of the staff.
		r.p = p.InView(req.GetView())
		out.Announcement, err = r.wire(ctx, tx, a)
		return err
	})
}

// wire is an announcement as its page shows it to the reader.
func (r reader) wire(ctx context.Context, tx pgx.Tx, a record) (*commv1.Announcement, error) {
	manages := a.managedBy(r.p)
	out := &commv1.Announcement{
		Id: a.id, Version: a.version, State: stateOf(a.state), AudienceNames: a.audienceNames(), AuthorName: a.authorName, Manages: manages,
		Content: &commv1.AnnouncementContent{Kind: kindOf(a.kind), Title: a.title, Text: a.body, Event: a.event(), Consent: a.consent(),
			Audience: &commv1.Audience{Kind: audienceOf(a.audience), GroupName: a.group}},
		CancelMessage: a.cancelMessage, CancelledBy: a.cancelledBy, AfterDeadline: a.lateOn(r.today), Over: a.overOn(r.today),
	}
	if a.kind == request {
		out.AnswerUntil = wireDay(a.answerUntil)
	}
	if a.publishedAt != nil {
		out.PublishedAt = timestamppb.New(*a.publishedAt)
	}
	if a.cancelledAt != nil {
		out.CancelledAt = timestamppb.New(*a.cancelledAt)
	}
	files, err := attachments(ctx, tx, r.today, a.id)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		out.Attachments = append(out.Attachments, f.wire())
		out.Content.AttachmentIds = append(out.Content.AttachmentIds, f.id)
	}
	if out.Content.Photos, err = photosOf(ctx, tx, r.today, a.id, manages); err != nil {
		return nil, err
	}
	if manages {
		out.Content.Audience.Ids, out.ListId = a.ids, a.list
		if a.state == draft && a.audience == audienceNames[toGroup] {
			if out.Group, err = groupOf(ctx, tx, r.today, a.ids); err != nil {
				return nil, err
			}
		}
		if out.Answered, err = answered(ctx, tx, a.id); err != nil {
			return nil, err
		}
	}
	if out.Changes, err = changesOf(ctx, tx, a.id); err != nil {
		return nil, err
	}
	if manages && a.state != draft && len(r.kids) > 0 {
		// Her own child is answered for in the view of the family; this one is the author's.
		return out, nil
	}
	answers, err := r.answers(ctx, tx, []record{a})
	out.Children = answers[a.id]
	return out, err
}

// answered: a family has answered or asked, so the questions and the registration are fixed.
func answered(ctx context.Context, tx pgx.Tx, id string) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcement_responses WHERE announcement_id = $1::uuid)
		OR EXISTS (SELECT 1 FROM override_requests WHERE kind = $2 AND status = 'PENDING' AND target_id = $1::uuid)`, id, KindLate).Scan(&yes)
	return yes, err
}

func changesOf(ctx context.Context, tx pgx.Tx, id string) ([]*commv1.AnnouncementChange, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.changed_at, coalesce(u.first_name || ' ' || u.last_name, ''), c.payload FROM announcement_changes c LEFT JOIN users u ON u.user_id = c.changed_by
		WHERE c.announcement_id = $1::uuid ORDER BY c.changed_at DESC, c.change_id DESC`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.AnnouncementChange, error) {
		var at time.Time
		var by string
		var payload []byte
		if err := r.Scan(&at, &by, &payload); err != nil {
			return nil, err
		}
		x := &commv1.AnnouncementChange{}
		if err := proto.Unmarshal(payload, x); err != nil {
			return nil, err
		}
		x.At, x.ByName = timestamppb.New(at), by
		return x, nil
	})
}

// changed tells the open pages that an announcement changed: the families it reached, whoever manages it, the office and the teachers; a draft
// only its author and the office. The payload names the announcement alone.
func (s *Service) changed(ctx context.Context, tx pgx.Tx, now time.Time, a record) error {
	accounts := []string{a.manager}
	if a.state != draft {
		students, err := column(ctx, tx, `SELECT student_id::text FROM announcement_students WHERE announcement_id = $1::uuid`, a.id)
		if err != nil {
			return err
		}
		families, err := readers(ctx, tx, dayOf(now), students)
		if err != nil {
			return err
		}
		accounts = append(accounts, families...)
		return announce(ctx, tx, now, a.id, &commv1.AnnouncementChanged{AnnouncementId: a.id}, accounts, scopeOffice, scopeTeachers)
	}
	return announce(ctx, tx, now, a.id, &commv1.AnnouncementChanged{AnnouncementId: a.id}, accounts, scopeOffice)
}

// overrides is the registry of the requests; nil only where a test serves none.
func (s *Service) overrides() *override.Registry { return s.Overrides }

// groupOf names the children chosen for a draft, also those who can no longer be chosen: the form lists and removes them.
func groupOf(ctx context.Context, tx pgx.Tx, today time.Time, ids []string) ([]*commv1.AudienceStudent, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(c.name, '') FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date LEFT JOIN classes c ON c.class_id = e.class_id
		WHERE s.student_id = ANY($1::uuid[]) ORDER BY s.last_name, s.first_name, s.student_id`, ids, iso(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.AudienceStudent, error) {
		x := &commv1.AudienceStudent{}
		return x, r.Scan(&x.Id, &x.Name, &x.ClassName)
	})
}
