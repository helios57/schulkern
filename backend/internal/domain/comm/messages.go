package comm

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// MessageService implements the service of the same name (slice 8A.3): conversations between a family and the school about one child. Who
// reads one is asked at every call (inbox): whose link, teaching or duty ended reads nothing of it any more.
type MessageService struct {
	commv1.UnimplementedMessageServiceServer
	*Service
}

// The other side of a conversation, as threads.kind stores it.
const (
	withTeacher = "TEACHER"
	withOffice  = "OFFICE"
	withFinance = "FINANCE"
	withDuty    = "DUTY"
)

var recipientKinds = map[string]commv1.RecipientKind{
	withTeacher: commv1.RecipientKind_RECIPIENT_KIND_TEACHER, withOffice: commv1.RecipientKind_RECIPIENT_KIND_OFFICE,
	withFinance: commv1.RecipientKind_RECIPIENT_KIND_FINANCE, withDuty: commv1.RecipientKind_RECIPIENT_KIND_DUTY,
}

// How many conversations or messages an answer holds.
const (
	pageOf  = 50
	mostOf  = 500
	excerpt = 120
)

func limitOf(asked int32) int { return max(1, min(mostOf, int(asked)+pageOf*isZero(asked))) }

func isZero(n int32) int {
	if n == 0 {
		return 1
	}
	return 0
}

// relation says that a teacher teaches a student, and as what.
type relation struct {
	teacher, student         string
	class, coach, onlyLesson bool
}

// countingDays are the days whose classes, coaches and lessons say who teaches whom: today within a school year. In the holidays between two
// years those of both years count, so nothing ends in the summer.
func countingDays(ctx context.Context, db querier, today time.Time) ([]time.Time, error) {
	day, err := schoolDay(ctx, db, today)
	if err != nil {
		return nil, err
	}
	free, err := holidays(ctx, db, today)
	if err != nil || !free {
		return []time.Time{day}, err
	}
	rows, err := db.Query(ctx, `SELECT max(upper(period)) - 1 FROM released_years WHERE upper(period) <= $1::date HAVING count(*) > 0`, iso(today))
	if err != nil {
		return nil, err
	}
	last, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	return append(last, day), err
}

// teaching reads who teaches whom, for one teacher or one student ("" for all): the coach, the class teacher, and whoever teaches her in this
// school year (people.Hooks).
func (s *Service) teaching(ctx context.Context, db querier, today time.Time, teacher, student string) ([]relation, error) {
	days, err := countingDays(ctx, db, today)
	if err != nil {
		return nil, err
	}
	on := make([]string, len(days))
	for i, d := range days {
		on[i] = iso(d)
	}
	rows, err := db.Query(ctx, `
		SELECT x.t::text, e.student_id::text, bool_or(x.t = c.class_teacher_user_id), bool_or(x.t = coalesce(e.coach_user_id, c.class_teacher_user_id))
		FROM student_enrollments e JOIN classes c USING (class_id) CROSS JOIN LATERAL unnest(ARRAY[e.coach_user_id, c.class_teacher_user_id]) x(t)
		WHERE e.active_period @> ANY($1::date[]) AND x.t IS NOT NULL
		  AND ($2 = '' OR x.t = NULLIF($2, '')::uuid) AND ($3 = '' OR e.student_id = NULLIF($3, '')::uuid)
		GROUP BY 1, 2 ORDER BY 1, 2`, on, teacher, student)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x relation, err error) {
		return x, r.Scan(&x.teacher, &x.student, &x.class, &x.coach)
	})
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		lessons, err := s.People.Teaching(ctx, db, d, teacher, student)
		if err != nil {
			return nil, err
		}
		for _, l := range lessons {
			if !slices.ContainsFunc(out, func(x relation) bool { return x.teacher == l.Teacher && x.student == l.Student }) {
				out = append(out, relation{teacher: l.Teacher, student: l.Student, onlyLesson: true})
			}
		}
	}
	return out, nil
}

// inbox is what decides which conversations the caller reads now.
type inbox struct {
	p     session.Principal
	now   time.Time
	today time.Time
	// kids are the students she writes about as their family, pays those she may only ask finance about, mine those she teaches.
	kids, pays, mine []string
	duties           []people.Duty
	// colleagues are the absences in which she reads for a teacher now, covers the students about whom she does (coversOf).
	colleagues []absence
	covers     []cover
}

// mayWriteAbout and mayPayFor are the students of a family: with custody or academic view, never an information-only link, or the student
// herself; and those a guardian pays for.
const (
	mayWriteAbout = `SELECT sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND may_confer($1::uuid, sg.student_id, $2::date)`
	mayPayFor = `SELECT sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND sg.billing AND NOT sg.info_only`
)

func (s *Service) inboxOf(ctx context.Context, db querier, p session.Principal, now time.Time) (inbox, error) {
	b := inbox{p: p, now: now, today: dayOf(now), kids: []string{}, pays: []string{}, mine: []string{}}
	add := func(to *[]string, sql string, args ...any) error {
		got, err := column(ctx, db, sql, args...)
		*to = append(*to, got...)
		return err
	}
	if p.Roles.Has(authz.RoleGuardian) {
		if err := errors.Join(add(&b.kids, mayWriteAbout, p.UserID, iso(b.today)), add(&b.pays, mayPayFor, p.UserID, iso(b.today))); err != nil {
			return b, err
		}
	}
	if p.Roles.Has(authz.RoleStudentOS) {
		if err := add(&b.kids, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID); err != nil {
			return b, err
		}
	}
	if p.Roles.Has(authz.RoleTeacher) {
		list, err := s.seats(ctx, db, now, p.UserID, "")
		if err != nil {
			return b, err
		}
		for _, x := range list {
			b.mine = append(b.mine, x.student)
		}
		if b.covers, b.colleagues, err = s.coversOf(ctx, db, now, p.UserID); err != nil {
			return b, err
		}
	}
	if p.Roles.Staff() {
		all, err := s.People.Duties(ctx, db, now, "")
		if err != nil {
			return b, err
		}
		for _, d := range all {
			if slices.Contains(d.People, p.UserID) {
				b.duties = append(b.duties, d)
			}
		}
	}
	return b, nil
}

// ownRight is the condition on threads t in which the caller takes part herself, now; readable the one on those she reads now. For a colleague
// who is away she reads what arrives on that colleague's place since the absence began, and what she wrote there, and nothing from before
// (forHer, on a message m of t). The arguments are args, $1 to $12 ($9 the instant).
const (
	ownRight = `(
	t.family_user_id = $1::uuid AND (t.student_id = ANY($2::uuid[]) OR (t.kind = 'FINANCE' AND t.student_id = ANY($3::uuid[])))
	OR (t.student_id = ANY($4::uuid[]) AND EXISTS (SELECT 1 FROM thread_participants x WHERE x.thread_id = t.thread_id AND x.user_id = $1::uuid))
	OR ($5 AND t.with_admin) OR ($6 AND t.kind = 'OFFICE') OR ($7 AND t.kind = 'FINANCE') OR t.duty = ANY($8::text[]))`
	forHer = `EXISTS (SELECT 1 FROM unnest($10::uuid[], $11::uuid[], $12::timestamptz[]) v(teacher, student, since)
	WHERE v.student = t.student_id AND ((m.author_user_id = $1::uuid AND m.for_user_id = v.teacher AND m.sent_at >= v.since)
	   OR EXISTS (SELECT 1 FROM message_deliveries d WHERE d.message_id = m.message_id AND d.user_id = $1::uuid AND d.seat_user_id = v.teacher
	              AND d.deliver_at BETWEEN v.since AND $9::timestamptz)))`
	readable = `(` + ownRight + ` OR EXISTS (SELECT 1 FROM messages m WHERE m.thread_id = t.thread_id AND ` + forHer + `))`
)

func (b inbox) args() []any {
	teachers, students, since := []string{}, []string{}, []time.Time{}
	for _, c := range b.covers {
		teachers, students, since = append(teachers, c.teacher), append(students, c.student), append(since, c.starts)
	}
	duties := []string{}
	for _, d := range b.duties {
		duties = append(duties, d.Key)
	}
	return []any{b.p.UserID, b.kids, b.pays, b.mine, isAdmin(b.p), isOffice(b.p), b.p.Roles.Has(authz.RoleFinanceAdmin) || isAdmin(b.p), duties, b.now,
		teachers, students, since}
}

// arrived joins the messages m of t that have reached the caller, with the moment as at: on her own place, or on that of a colleague.
const arrived = `(SELECT m.*, coalesce(d.at, m.sent_at) AS at FROM messages m
	LEFT JOIN LATERAL (SELECT min(deliver_at) AS at FROM message_deliveries WHERE message_id = m.message_id AND (user_id = $1::uuid OR seat_user_id = $1::uuid)) d ON true
	WHERE m.thread_id = t.thread_id AND coalesce(d.at, m.sent_at) <= $9::timestamptz AND (` + ownRight + ` OR ` + forHer + `))`

// thread is a conversation as the caller reads it.
type thread struct {
	id, student, first, last, topic, kind, duty, dutyName, familyUser, familyName, lead, leadName string
	withAdmin                                                                                     bool
	newest                                                                                        struct {
		text, author string
		own, urgent  bool
		at           time.Time
	}
	unread bool
	// main is whom the family reads in its list: the teacher it was written to, or the colleague who still reads it when she does not.
	main string
	// cover is the teacher the caller stands in for here.
	cover string
}

const selectThread = `
	SELECT t.thread_id::text, s.student_id::text, s.first_name, s.last_name, t.topic, t.kind, coalesce(t.duty, ''), coalesce(t.duty_name, ''),
	       t.family_user_id::text, f.first_name || ' ' || f.last_name, coalesce(l.user_id::text, ''), coalesce(lu.first_name || ' ' || lu.last_name, ''), t.with_admin,
	       n.body, coalesce(a.first_name || ' ' || a.last_name, ''), coalesce(n.author_user_id = $1::uuid, false), n.urgent, n.at,
	       EXISTS (SELECT 1 FROM ` + arrived + ` u LEFT JOIN thread_reads r ON r.thread_id = t.thread_id AND r.user_id = $1::uuid
	               WHERE u.author_user_id IS DISTINCT FROM $1::uuid AND (NOT u.automatic OR t.family_user_id = $1::uuid) AND (t.kind = 'TEACHER' OR u.from_family <> (t.family_user_id = $1::uuid))
	                 AND (r.user_id IS NULL OR (u.at, u.message_id) > (r.read_to, r.message))
	                 -- The office and finance answer together: what a colleague has answered waits for nobody.
	                 AND NOT (t.kind IN ('OFFICE', 'FINANCE') AND u.from_family AND EXISTS (
	                     SELECT 1 FROM messages later WHERE later.thread_id = t.thread_id AND NOT later.from_family AND (later.sent_at, later.message_id) > (u.at, u.message_id)))),
	       CASE WHEN ` + ownRight + ` THEN '' ELSE coalesce((SELECT c.user_id::text FROM thread_participants c
	                 WHERE c.thread_id = t.thread_id AND (c.user_id, t.student_id) IN (SELECT * FROM unnest($10::uuid[], $11::uuid[])) ORDER BY c.leads DESC LIMIT 1), '') END
	FROM threads t JOIN students s USING (student_id) JOIN users f ON f.user_id = t.family_user_id
	LEFT JOIN thread_participants l ON l.thread_id = t.thread_id AND l.leads LEFT JOIN users lu ON lu.user_id = l.user_id
	JOIN LATERAL (SELECT * FROM ` + arrived + ` x ORDER BY at DESC, message_id DESC LIMIT 1) n ON true LEFT JOIN users a ON a.user_id = n.author_user_id
	WHERE ` + readable

func scanThread(r pgx.CollectableRow) (t thread, err error) {
	n := &t.newest
	return t, r.Scan(&t.id, &t.student, &t.first, &t.last, &t.topic, &t.kind, &t.duty, &t.dutyName, &t.familyUser, &t.familyName, &t.lead, &t.leadName, &t.withAdmin,
		&n.text, &n.author, &n.own, &n.urgent, &n.at, &t.unread, &t.cover)
}

// asFamily reports whether the caller is the family's side of the conversation.
func (b inbox) asFamily(t thread) bool {
	return t.familyUser == b.p.UserID && (slices.Contains(b.kids, t.student) || slices.Contains(b.pays, t.student))
}

func (b inbox) row(t thread) *commv1.ThreadRow {
	text := []rune(strings.Join(strings.Fields(t.newest.text), " "))
	if len(text) > excerpt {
		text = append(text[:excerpt], '…')
	}
	out := &commv1.ThreadRow{Id: t.id, Topic: t.topic, Child: t.first + " " + t.last, With: t.familyName, WithKind: commv1.RecipientKind_RECIPIENT_KIND_FAMILY,
		Last: string(text), LastAuthor: t.newest.author, LastOwn: t.newest.own, At: timestamppb.New(t.newest.at), Unread: t.unread, Urgent: t.newest.urgent}
	if i := slices.IndexFunc(b.colleagues, func(a absence) bool { return a.teacher == t.cover }); i >= 0 {
		out.StandsInFor = b.colleagues[i].teacherName
	}
	if b.asFamily(t) {
		out.Child, out.With, out.WithKind = t.first, cmp.Or(t.main, t.leadName)+t.dutyName, recipientKinds[t.kind]
	}
	return out
}

func wireDuty(d people.Duty, names []string) *commv1.Recipient {
	return &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_DUTY, Duty: d.Key, Name: d.Name, DutyUntil: timestamppb.New(d.Until), OnDuty: names}
}

// ListThreads lists the caller's conversations.
func (s MessageService) ListThreads(ctx context.Context, req *commv1.ListThreadsRequest) (*commv1.ListThreadsResponse, error) {
	out := &commv1.ListThreadsResponse{}
	return out, s.read(ctx, "listing the conversations", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, err := s.inboxOf(ctx, tx, p.InView(req.GetView()), now)
		if err != nil {
			return err
		}
		limit := limitOf(req.GetLimit())
		rows, err := tx.Query(ctx, selectThread+` ORDER BY n.at DESC, n.message_id DESC LIMIT $13`, append(b.args(), limit+1)...)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanThread)
		if err != nil {
			return err
		}
		if out.More = len(list) > limit; out.More {
			list = list[:limit]
		}
		reading, err := s.takingPart(ctx, tx, now, slices.DeleteFunc(slices.Clone(list), func(t thread) bool { return !b.asFamily(t) }))
		if err != nil {
			return err
		}
		for _, t := range list {
			if here := reading[t.id]; len(here) > 0 {
				t.main = here[0].teacherName
			}
			out.Threads = append(out.Threads, b.row(t))
		}
		for _, d := range b.duties {
			out.Duties = append(out.Duties, wireDuty(d, nil))
		}
		for _, a := range b.colleagues {
			out.StandsInFor = append(out.StandsInFor, &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_TEACHER, UserId: a.teacher, Name: a.teacherName, AwayUntil: wireDay(&a.last)})
		}
		return nil
	})
}

// open loads a conversation the caller reads, or says why not.
func (s *Service) open(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string) (inbox, thread, error) {
	if !isUUID(id) {
		return inbox{}, thread{}, missing("thread")
	}
	b, err := s.inboxOf(ctx, tx, p, now)
	if err != nil {
		return b, thread{}, err
	}
	rows, err := tx.Query(ctx, selectThread+` AND t.thread_id = $13::uuid`, append(b.args(), id)...)
	if err != nil {
		return b, thread{}, err
	}
	t, err := pgx.CollectOneRow(rows, scanThread)
	if !errors.Is(err, pgx.ErrNoRows) {
		return b, t, err
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM threads WHERE thread_id = $1::uuid)`, id).Scan(&there); err != nil {
		return b, t, err
	}
	if there {
		return b, t, denied("thread")
	}
	return b, t, missing("thread")
}

// GetThread reads a conversation with its newest messages.
func (s MessageService) GetThread(ctx context.Context, req *commv1.GetThreadRequest) (*commv1.GetThreadResponse, error) {
	out := &commv1.GetThreadResponse{}
	return out, s.read(ctx, "reading a conversation", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, t, err := s.open(ctx, tx, p.InView(req.GetView()), now, req.GetThreadId())
		if err != nil {
			return err
		}
		out.WithAdmin = t.withAdmin
		limit := limitOf(req.GetLimit())
		o, err := s.otherSide(ctx, tx, b, t)
		if err != nil {
			return err
		}
		if out.Messages, err = b.messages(ctx, tx, t, limit+1, o.seats()); err != nil {
			return err
		}
		if out.Earlier = len(out.Messages) > limit; out.Earlier {
			out.Messages = out.Messages[1:]
		}
		out.Closed, out.Recipient, out.ReadsAlong, out.FormerTeacher = o.closed, o.recipient, o.along, o.former
		if t.cover != "" {
			if out.EarlierOnly, err = b.hiddenFrom(ctx, tx, t); err != nil {
				return err
			}
		}
		if t.kind == withTeacher {
			t.main = o.recipient.GetName()
		}
		out.Thread = b.row(t)
		r, err := readRules(ctx, tx, "")
		out.AttachmentTypes, out.AttachmentMaxMb = r.types, int32(r.maxMB)
		return err
	})
}

// messages reads the newest messages that reached the caller, the oldest first. A message of hers waits for those of the readers it has not
// reached yet; whoever stopped reading the conversation meanwhile does not get it any more.
func (b inbox) messages(ctx context.Context, tx pgx.Tx, t thread, limit int, seats []string) ([]*commv1.Message, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.message_id::text, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(x.author_user_id = $1::uuid, false), x.from_family, x.body, x.urgent, x.at,
		       w.names, w.until, w.away, x.automatic, coalesce((SELECT f.first_name || ' ' || f.last_name FROM users f WHERE f.user_id = x.for_user_id), '')
		FROM threads t CROSS JOIN LATERAL `+arrived+` x LEFT JOIN users u ON u.user_id = x.author_user_id
		CROSS JOIN LATERAL (
			SELECT coalesce(array_agg(z.name ORDER BY z.at, z.name), '{}') AS names, coalesce(array_agg(z.at ORDER BY z.at, z.name), '{}') AS until, coalesce(array_agg(z.away ORDER BY z.at, z.name), '{}') AS away
			FROM (SELECT p.first_name || ' ' || p.last_name AS name, min(d.deliver_at) AS at,
			             bool_or(d.waits) AS away
			      FROM message_deliveries d JOIN users p ON p.user_id = d.user_id
			      WHERE d.message_id = x.message_id AND x.author_user_id = $1::uuid AND d.deliver_at > $9::timestamptz AND d.seat_user_id = ANY($15::uuid[]) AND NOT x.automatic
			      GROUP BY p.user_id, p.first_name, p.last_name) z) w
		WHERE t.thread_id = $13::uuid AND `+readable+` ORDER BY x.at DESC, x.message_id DESC LIMIT $14`, append(b.args(), t.id, limit, append([]string{}, seats...))...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.Message, error) {
		m := &commv1.Message{}
		var at time.Time
		var names []string
		var until []time.Time
		var away []bool
		err := r.Scan(&m.Id, &m.AuthorName, &m.Own, &m.FromFamily, &m.Text, &m.Urgent, &at, &names, &until, &away, &m.Automatic, &m.StandsInFor)
		m.At = timestamppb.New(at)
		for i, name := range names {
			m.Waiting = append(m.Waiting, &commv1.Waiting{Name: name, Until: timestamppb.New(until[i]), Away: away[i]})
		}
		return m, err
	})
	if err != nil {
		return nil, err
	}
	slices.Reverse(list)
	ids := make([]string, len(list))
	for i, m := range list {
		ids[i] = m.Id
	}
	files, err := messageFiles.of(ctx, tx, ids)
	for _, m := range list {
		for _, f := range files[m.Id] {
			m.Attachments = append(m.Attachments, f.wire())
		}
	}
	return list, err
}

// hiddenFrom names the teacher who alone reads what stands in the conversation from before the absence, for her stand-in; "" when nothing does.
func (b inbox) hiddenFrom(ctx context.Context, tx pgx.Tx, t thread) (name string, err error) {
	err = tx.QueryRow(ctx, `SELECT CASE WHEN EXISTS (SELECT 1 FROM messages m WHERE m.thread_id = t.thread_id AND NOT m.automatic AND NOT `+forHer+`
			AND m.sent_at < (SELECT min(m.sent_at) FROM messages m WHERE m.thread_id = t.thread_id AND `+forHer+`))
		THEN (SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = $14::uuid) ELSE '' END
		FROM threads t WHERE t.thread_id = $13::uuid AND `+readable, append(b.args(), t.id, t.cover)...).Scan(&name)
	return name, err
}

// other is the other side of a conversation as the next message would find it.
type other struct {
	closed    commv1.ThreadClosed
	recipient *commv1.Recipient
	// along are the other teachers who take part now; former is the one it was written to when she does not any more.
	along  []*commv1.Recipient
	former string
	// places are the teachers a message goes to, others everybody else.
	places []place
	others []string
}

// seats are the places a message of the conversation is for.
func (o other) seats() []string {
	out := slices.Clone(o.others)
	for _, p := range o.places {
		out = append(out, p.teacher)
	}
	return out
}

// holders are the active accounts with one of the roles, or without one the school admins: somebody always answers.
func holders(ctx context.Context, db querier, now time.Time, role authz.Role) ([]string, error) {
	return column(ctx, db, `
		SELECT user_id::text FROM users u WHERE u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $3) & CASE
			WHEN EXISTS (SELECT 1 FROM users x WHERE x.status = 'ACTIVE' AND roles_at(x.user_id, x.roles, $3) & $1 <> 0) THEN $1 ELSE $2 END <> 0 ORDER BY 1`, int32(role), int32(authz.RoleSchoolAdmin), now)
}

// otherSide finds whom the caller's next message in a conversation reaches, and when.
func (s *Service) otherSide(ctx context.Context, tx pgx.Tx, b inbox, t thread) (other, error) {
	var o other
	var err error
	if o.places, err = s.placesOf(ctx, tx, b.now, t); err != nil {
		return o, err
	}
	if len(o.places) > 0 && !o.places[0].leads {
		o.former = t.leadName
	}
	at := func(accounts []string) {
		for _, id := range accounts {
			if id != b.p.UserID && !slices.Contains(o.others, id) && !slices.ContainsFunc(o.places, func(p place) bool { return p.teacher == id || p.reader == id }) {
				o.others = append(o.others, id)
			}
		}
	}
	along := func(but string) {
		for _, p := range o.places {
			if p.teacher != but && p.reader != but {
				o.along = append(o.along, p.wire(b.now))
			}
		}
	}
	if t.withAdmin {
		admins, err := holders(ctx, tx, b.now, authz.RoleSchoolAdmin)
		if err != nil {
			return o, err
		}
		at(admins)
	}
	if !b.asFamily(t) {
		o.recipient = &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_FAMILY, UserId: t.familyUser, Name: t.familyName}
		there, err := familyThere(ctx, tx, b.today, t)
		if err != nil {
			return o, err
		}
		if !there {
			o.closed = commv1.ThreadClosed_THREAD_CLOSED_FAMILY
		}
		at([]string{t.familyUser})
		along(b.p.UserID)
		return o, nil
	}
	o.recipient = &commv1.Recipient{Kind: recipientKinds[t.kind], UserId: t.lead, Name: t.leadName + t.dutyName, Duty: t.duty}
	switch t.kind {
	case withTeacher:
		if len(o.places) == 0 {
			o.closed = commv1.ThreadClosed_THREAD_CLOSED_TEACHER
			break
		}
		o.recipient = o.places[0].wire(b.now)
		along(o.places[0].teacher)
	case withOffice, withFinance:
		role := authz.RoleSecretary
		if t.kind == withFinance {
			role = authz.RoleFinanceAdmin
		}
		list, err := holders(ctx, tx, b.now, role)
		if err != nil {
			return o, err
		}
		at(list)
	default:
		o.closed = commv1.ThreadClosed_THREAD_CLOSED_DUTY
		asks := ""
		if b.asFamily(t) {
			asks = b.p.UserID
		}
		running, err := s.duties(ctx, tx, b.now, t.student, asks)
		if err != nil {
			return o, err
		}
		for _, d := range running {
			if d.GetDuty() == t.duty {
				o.closed, o.recipient = commv1.ThreadClosed_THREAD_CLOSED_UNSPECIFIED, d.Recipient
				at(d.people)
			}
		}
	}
	return o, nil
}

// wire is a teacher as whoever writes to her sees her: who reads, and when.
func (a arrival) wire(now time.Time) *commv1.Recipient {
	x := &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_TEACHER, UserId: a.teacher, Name: a.teacherName}
	if a.standsIn() {
		x.AwayUntil, x.Deputy = wireDay(&a.away.last), a.readerName
	}
	if a.waits != nil {
		x.AwayUntil, x.Waits = wireDay(&a.waits.last), true
	}
	if a.at.After(now) {
		x.QuietUntil = timestamppb.New(a.at)
	}
	return x
}

// familyThere reports whether the family's person of a conversation still reads it.
func familyThere(ctx context.Context, db querier, today time.Time, t thread) (there bool, err error) {
	ids := strings.NewReplacer("::text", "", "$2", "$3") // the same rule, with the day as $3
	err = db.QueryRow(ctx, `
		SELECT u.status = 'ACTIVE' AND ($2::uuid IN (`+ids.Replace(mayWriteAbout)+`) OR $4 AND $2::uuid IN (`+ids.Replace(mayPayFor)+`)
		       OR EXISTS (SELECT 1 FROM students s WHERE s.student_id = $2::uuid AND s.user_id = $1::uuid))
		FROM users u WHERE u.user_id = $1::uuid`, t.familyUser, t.student, iso(today), t.kind == withFinance).Scan(&there)
	return there, err
}

// running is a duty with the active people on it.
type running struct {
	*commv1.Recipient
	people []string
}

// duties are the duties that have the student in their care now, each with somebody on it who can read. asks is the family's person who wants to
// know, "" for the staff: a running duty says where the child is, so for whom a pickup restriction names there is none, now or in a conversation
// she began before (REQ-CUST-SAFE-012).
func (s *Service) duties(ctx context.Context, db querier, now time.Time, student, asks string) ([]running, error) {
	if asks != "" {
		held, err := people.RestrictedFor(ctx, db, people.Days{From: dayOf(now)}, asks)
		if err != nil || held[student] {
			return nil, err
		}
	}
	list, err := s.People.Duties(ctx, db, now, student)
	if err != nil {
		return nil, err
	}
	var out []running
	for _, d := range list {
		rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE' ORDER BY last_name, first_name`, d.People)
		if err != nil {
			return nil, err
		}
		var ids, names []string
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { ids, names = append(ids, id), append(names, name); return nil }); err != nil {
			return nil, err
		}
		if len(ids) > 0 {
			out = append(out, running{Recipient: wireDuty(d, names), people: ids})
		}
	}
	return out, nil
}

// GetThreadForm is whom the caller can write to.
func (s MessageService) GetThreadForm(ctx context.Context, req *commv1.GetThreadFormRequest) (*commv1.GetThreadFormResponse, error) {
	out := &commv1.GetThreadFormResponse{}
	return out, s.read(ctx, "reading the form of a message", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		b, err := s.inboxOf(ctx, tx, p.InView(req.GetView()), now)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		out.AttachmentTypes, out.AttachmentMaxMb = r.types, int32(r.maxMB)
		if out.Students, err = s.writesAbout(ctx, tx, b); err != nil {
			return err
		}
		out.StudentId = req.GetStudentId()
		if out.StudentId == "" && len(out.Students) > 0 && (b.family() || len(out.Students) == 1) {
			out.StudentId = out.Students[0].Id
		}
		if out.StudentId == "" {
			return nil
		}
		if !slices.ContainsFunc(out.Students, func(x *commv1.AudienceStudent) bool { return x.Id == out.StudentId }) {
			return denied("student")
		}
		out.Recipients, out.WithoutAccess, err = s.recipients(ctx, tx, b, out.StudentId)
		return err
	})
}

// family reports whether the caller writes as a family.
func (b inbox) family() bool { return b.p.Roles&(authz.RoleGuardian|authz.RoleStudentOS) != 0 }

// writesAbout are the students the caller can begin a conversation about: her own, those she teaches, or for the office and finance all.
func (s *Service) writesAbout(ctx context.Context, tx pgx.Tx, b inbox) ([]*commv1.AudienceStudent, error) {
	days, err := countingDays(ctx, tx, b.today)
	if err != nil {
		return nil, err
	}
	on := make([]string, len(days))
	for i, d := range days {
		on[i] = iso(d)
	}
	all := b.p.Roles&(authz.Office|authz.RoleFinanceAdmin) != 0
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce((SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id)
		       WHERE e.student_id = s.student_id AND e.active_period @> ANY($3::date[]) ORDER BY e.active_period DESC LIMIT 1), '')
		FROM students s WHERE s.student_id = ANY($1::uuid[]) OR ($2 AND EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = s.student_id AND e.active_period @> ANY($3::date[])))
		ORDER BY CASE WHEN $4 THEN s.first_name ELSE s.last_name END, s.first_name, s.student_id`, slices.Concat(b.kids, b.pays, b.mine), all, on, b.family())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.AudienceStudent, error) {
		x := &commv1.AudienceStudent{}
		return x, r.Scan(&x.Id, &x.Name, &x.ClassName)
	})
}

// recipients are whom the caller can write to about a student. For the staff these are the family, with the colleagues who may read along, and
// the guardians who cannot be reached.
func (s *Service) recipients(ctx context.Context, tx pgx.Tx, b inbox, student string) (out []*commv1.Recipient, without []string, err error) {
	asFamily := slices.Contains(b.kids, student) || slices.Contains(b.pays, student)
	if !asFamily {
		if out, without, err = s.familyOfStudent(ctx, tx, b, student); err != nil {
			return nil, nil, err
		}
	}
	if slices.Contains(b.kids, student) || slices.Contains(b.mine, student) {
		teachers, err := s.teachersFor(ctx, tx, b, student)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, teachers...)
	}
	if !asFamily || !b.p.Roles.Has(authz.RoleGuardian) {
		return out, without, nil
	}
	if slices.Contains(b.kids, student) {
		running, err := s.duties(ctx, tx, b.now, student, b.p.UserID)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range running {
			out = append(out, d.Recipient)
		}
		out = append(out, &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_OFFICE})
	}
	return append(out, &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_FINANCE}), nil, nil
}

// teachersFor are the teachers of a student who can be written to, the class teacher and the coach first.
func (s *Service) teachersFor(ctx context.Context, tx pgx.Tx, b inbox, student string) ([]*commv1.Recipient, error) {
	list, err := s.teaching(ctx, tx, b.today, "", student)
	if err != nil {
		return nil, err
	}
	var out []*commv1.Recipient
	for _, x := range list {
		if x.teacher == b.p.UserID {
			continue
		}
		a, ok, err := s.arrivalOf(ctx, tx, b.now, x.teacher, student)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue // a locked account
		}
		to := a.wire(b.now)
		for _, part := range []struct {
			is   bool
			part commv1.TeacherPart
		}{{x.class, commv1.TeacherPart_TEACHER_PART_CLASS}, {x.coach, commv1.TeacherPart_TEACHER_PART_COACH}, {x.onlyLesson, commv1.TeacherPart_TEACHER_PART_SUBJECT}} {
			if part.is {
				to.Parts = append(to.Parts, part.part)
			}
		}
		out = append(out, to)
	}
	slices.SortFunc(out, func(a, c *commv1.Recipient) int {
		return cmp.Or(int(a.Parts[0])-int(c.Parts[0]), strings.Compare(lastName(a.Name), lastName(c.Name)), strings.Compare(a.Name, c.Name))
	})
	return out, nil
}

// lastName is the last word of a name, by which lists of people are sorted.
func lastName(name string) string { return name[strings.LastIndex(name, " ")+1:] }

// familyOfStudent are the people of a student's family the staff can write to: her guardians, for finance those who pay, and for her teachers
// the student herself; without names the guardians who have no access.
func (s *Service) familyOfStudent(ctx context.Context, tx pgx.Tx, b inbox, student string) (out []*commv1.Recipient, without []string, err error) {
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE' FROM users u
		WHERE u.user_id <> $5::uuid AND (EXISTS (SELECT 1 FROM guardians g JOIN student_guardians sg USING (guardian_id) WHERE g.user_id = u.user_id AND sg.student_id = $1::uuid
		       AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view OR ($3 AND sg.billing)))
		   OR ($4 AND u.status = 'ACTIVE' AND EXISTS (SELECT 1 FROM students s WHERE s.student_id = $1::uuid AND s.user_id = u.user_id)))
		ORDER BY u.last_name, u.first_name, u.user_id`, student, iso(b.today), b.as(student) == withFinance, b.as(student) == withTeacher, b.p.UserID)
	if err != nil {
		return nil, nil, err
	}
	var id, name string
	var there bool
	_, err = pgx.ForEachRow(rows, []any{&id, &name, &there}, func() error {
		if there {
			out = append(out, &commv1.Recipient{Kind: commv1.RecipientKind_RECIPIENT_KIND_FAMILY, UserId: id, Name: name})
		} else {
			without = append(without, name)
		}
		return nil
	})
	return out, without, err
}

// as is what a member of the staff writes as about a student: her teacher, else the office, else finance.
func (b inbox) as(student string) string {
	switch {
	case slices.Contains(b.mine, student):
		return withTeacher
	case isOffice(b.p):
		return withOffice
	}
	return withFinance
}

// messageText checks the text of a message.
func messageText(s string) (string, error) {
	s = paragraphs(s)
	if s == "" || tooLong(s, maxLetters) {
		return "", invalid("text")
	}
	return s, nil
}

const (
	maxLetters      = 4000
	maxTopic        = 80
	filesPerMessage = 5
)
