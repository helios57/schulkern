package permissions_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	mirjam = "Mirjam Keller"
	andrea = "Andrea Brunner"
	karin  = "Karin Tobler"
	lukas  = "Lukas Meier"
	claud  = "Claudia Schmid"
	elena  = "Elena Rossi"

	no, yes = int32(0), int32(1)
	unsaid  = int32(-1)
)

type site struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	svc      *permissions.Service
	nora     string
	leo      string
	photos   string // the topic of the photos for the class
	changed  []string
	sessions map[string]string
}

// follower is a feature that follows the people.
type follower struct{ s *site }

func (follower) PhonesChanged(context.Context, pgx.Tx, time.Time, string) error { return nil }
func (f follower) PeopleChanged(_ context.Context, _ pgx.Tx, _ time.Time, ids ...string) error {
	f.s.changed = append(f.s.changed, ids...)
	return nil
}

// newSite is the school on Monday 2027-01-11, 08:05. Nora is on the level that asks the child too, and has a father beside Mirjam.
func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{t: t, sessions: map[string]string{}, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2027, 1, 11, 8, 5, 0, 0, clock.Zurich))}
	hooks := &people.Hooks{}
	hooks.AddContacts(follower{s})
	s.svc = s.on(s.pool, hooks)
	s.nora = s.text(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	s.leo = s.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	s.photos = s.text(`SELECT topic_id::text FROM permission_topics WHERE reach = 'CLASS'`)
	s.exec(`UPDATE student_guardians SET consent_authority = true WHERE NOT info_only`)
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	return s
}

func (s *site) on(pool *pgxpool.Pool, hooks *people.Hooks) *permissions.Service {
	return permissions.NewService(pool, s.clock, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), hooks, func() {})
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) user(name string) string {
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a person with a session, whose second factor she gave when she first came.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	ctx, id := context.Background(), s.user(name)
	var roles int32
	if err := s.pool.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	if s.sessions[name] == "" {
		hash := make([]byte, 64)
		_, _ = rand.Read(hash)
		s.sessions[name] = s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`,
			id, hash[:32], hash[32:], s.clock.Now())
		s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id)
		if authz.Role(roles).Staff() {
			s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, s.clock.Now())
		}
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id, SessionID: s.sessions[name], Roles: authz.Role(roles)})
}

// father gives Nora a second guardian who may consent.
func (s *site) father() string {
	const name = "Jonas Keller"
	s.exec(`WITH u AS (INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at) VALUES ('jonas.keller@example.ch', 'Jonas', 'Keller', $2, 'ACTIVE', 'de-CH', $3, $3) RETURNING user_id),
		g AS (INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, $3, $3 FROM u RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g`,
		s.nora, int32(authz.RoleGuardian), s.clock.Now())
	return name
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) eq(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func (s *site) settings() *corev1.GetPermissionSettingsResponse {
	s.t.Helper()
	out, err := s.svc.GetPermissionSettings(s.as(karin), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) topic(id string) *corev1.PermissionTopic {
	s.t.Helper()
	for _, x := range s.settings().Topics {
		if x.Id == id {
			return x
		}
	}
	s.t.Fatalf("no topic %s", id)
	return nil
}

func (s *site) save(x *corev1.PermissionTopic, again bool) (string, error) {
	out, err := s.svc.SavePermissionTopic(s.as(karin), &corev1.SavePermissionTopicRequest{IdempotencyKey: key(), Topic: x, AskAgain: again})
	return out.GetId(), err
}

func (s *site) mustSave(x *corev1.PermissionTopic, again bool) string {
	s.t.Helper()
	id, err := s.save(x, again)
	if err != nil {
		s.t.Fatalf("saving %s: %v", x.Name, err)
	}
	return id
}

func (s *site) atOnce(on bool) {
	s.t.Helper()
	if _, err := s.svc.SavePermissionRules(s.as(karin), &corev1.SavePermissionRulesRequest{IdempotencyKey: key(), WithdrawAtOnce: on, RowVersion: s.settings().RowVersion}); err != nil {
		s.t.Fatal(err)
	}
}

// levelOf says what a level does with a topic: that of Nora, or of Leo.
func (s *site) levelOf(topic, student string, asked, child bool) {
	s.t.Helper()
	x, level := s.topic(topic), s.text(`SELECT student_level_id($1::uuid, '2027-01-11', '2027-01-11')::text`, student)
	for _, l := range x.Levels {
		if l.LevelId == level {
			l.Asked, l.ChildAnswers = asked, child
		}
	}
	s.mustSave(x, false)
}

func (s *site) version(topic string) (v int32) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), `SELECT text_version FROM permission_texts WHERE topic_id = $1::uuid`, topic).Scan(&v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *site) answer(who, student, topic string, choice int32) error {
	_, err := s.svc.AnswerPermission(s.as(who), &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: student, TopicId: topic, Choice: choice, TextVersion: s.version(topic)})
	return err
}

func (s *site) mustAnswer(who, student, topic string, choice int32) {
	s.t.Helper()
	if err := s.answer(who, student, topic, choice); err != nil {
		s.t.Fatalf("%s: %v", who, err)
	}
}

func (s *site) allowed(who string) *corev1.ListAllowedResponse {
	s.t.Helper()
	s.likeOneByOne()
	out, err := s.svc.ListAllowed(s.as(who), &corev1.ListAllowedRequest{})
	if err != nil {
		s.t.Fatalf("the list of %s: %v", who, err)
	}
	return out
}

// likeOneByOne: what permission_choices says about all children at once is what the functions for one child and one topic say, whatever a test has made of the
// answers. It returns how many children with a topic it compared on the four days, and how many of them have an answer that holds.
func (s *site) likeOneByOne() (rows, answered int) {
	s.t.Helper()
	for _, day := range []string{"2026-08-01", "2027-01-11", "2027-07-20", "2027-08-30"} {
		var all, got, said, differ int
		if err := s.pool.QueryRow(context.Background(), `
			SELECT (SELECT count(*) FROM students CROSS JOIN permission_topics), count(*), count(c.choice), count(*) FILTER (WHERE (c.asked, c.child, c.choice) IS DISTINCT FROM
			       (permission_asked(c.topic_id, c.student_id, $1::date), permission_child(c.topic_id, c.student_id, $1::date), permission_choice(c.topic_id, c.student_id, $1::date)))
			FROM permission_choices(ARRAY(SELECT student_id FROM students), $1::date) c`, day).Scan(&all, &got, &said, &differ); err != nil {
			s.t.Fatal(err)
		}
		if got == 0 || got != all || differ != 0 {
			s.t.Errorf("asked for all at once and one by one, %s: %d of %d, %d differ", day, got, all, differ)
		}
		rows, answered = rows+got, answered+said
	}
	return rows, answered
}

// TestChoices_likeOneByOne: the list form of the choices says what the single form says, for a no, an answer to an older text, two guardians of whom one may not
// decide, and a child who answers too. Every other test compares both again before it reads the list (allowed).
func TestChoices_likeOneByOne(t *testing.T) {
	s := newSite(t)
	father, id := s.father(), s.village()
	const nora = "Nora Keller"
	before := 0
	compare := func(what string, more int) {
		t.Helper()
		rows, answered := s.likeOneByOne()
		t.Logf("%s: compared %d, %d with an answer", what, rows, answered)
		if sign := answered - before; sign == 0 && more != 0 || sign*more < 0 {
			t.Errorf("%s: %d answers hold, before %d", what, answered, before)
		}
		before = answered
	}
	compare("nobody has answered", 0)
	s.levelOf(s.photos, s.nora, true, true)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.mustAnswer(mirjam, s.leo, s.photos, yes)
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.mustAnswer(father, s.nora, id, 1)
	s.take()
	compare("the guardians", 1)
	s.mustAnswer(nora, s.nora, s.photos, yes)
	s.take()
	compare("the child too", 1)
	s.exec(`UPDATE permission_topics SET text_version = text_version + 1 WHERE topic_id = $1::uuid`, id)
	compare("another text ends a yes", -1)
	s.mustAnswer(father, s.nora, id, no)
	s.take()
	compare("a no", 1)
	s.exec(`UPDATE permission_topics SET text_version = text_version + 1 WHERE topic_id = $1::uuid`, id)
	compare("a no holds for another text", 0)
	s.exec(`UPDATE student_guardians sg SET consent_authority = false FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.user(father))
	compare("he may not decide any more", -1)
	s.levelOf(s.photos, s.nora, false, false)
	compare("her level is asked no more", -1)
}

// take takes over everything that waits.
func (s *site) take() {
	s.t.Helper()
	var ids []string
	for _, r := range s.allowed(andrea).Requests {
		ids = append(ids, r.Id)
	}
	if _, err := s.svc.TakeOverPermissions(s.as(andrea), &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: ids}); err != nil {
		s.t.Fatal(err)
	}
}

// holds is what the team reads about a child and a topic: "0", "open", with "!" when a withdrawal is reported, "" when it is not asked.
func (s *site) holds(who, student, topic string) string {
	s.t.Helper()
	for _, c := range s.allowed(who).Children {
		if c.StudentId != student {
			continue
		}
		for _, a := range c.Answers {
			if a.TopicId == topic {
				out := "open"
				if a.Choice != nil {
					out = fmt.Sprint(a.GetChoice())
				}
				return out + map[bool]string{true: "!"}[a.WithdrawalReported]
			}
		}
	}
	return ""
}

func (s *site) mine(who, student, topic string) *corev1.ChildPermission {
	s.t.Helper()
	out, err := s.svc.ListPermissions(s.as(who), &corev1.ListPermissionsRequest{StudentId: student})
	if err != nil || len(out.Children) != 1 {
		s.t.Fatalf("%s: %v, %v", who, out, err)
	}
	for _, x := range out.Children[0].Topics {
		if x.TopicId == topic {
			return x
		}
	}
	return nil
}

// got counts the notices of a kind that a person has.
func (s *site) got(kind, name string) string {
	return s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, s.user(name))
}

// village is a topic of the school with three answers.
func (s *site) village() string {
	s.t.Helper()
	return s.mustSave(&corev1.PermissionTopic{Name: "Dorf am Mittag", Description: "Über Mittag ins Dorf", Options: []string{"Nein", "Im Einzelfall", "Ja"}, Offered: true}, false)
}

// UJ-17.E192: two guardians and the child in every combination of yes, no and nothing. The most careful answer holds, and it is not answered until everybody has
// answered who has to, unless one says no.
//
// @UJ-17.E192
func TestPermissions_everyCombination(t *testing.T) {
	s := newSite(t)
	father := s.father()
	for _, child := range []bool{false, true} {
		s.levelOf(s.photos, s.nora, true, child)
		for _, a := range []int32{unsaid, no, yes} {
			for _, b := range []int32{unsaid, no, yes} {
				for _, c := range []int32{unsaid, no, yes} {
					s.exec(`DELETE FROM photo_consents`)
					s.exec(`DELETE FROM permission_answers`)
					for who, says := range map[string]int32{mirjam: a, father: b, "Nora Keller": c} {
						if says == unsaid || who == "Nora Keller" && !child {
							continue
						}
						s.mustAnswer(who, s.nora, s.photos, says)
					}
					if len(s.allowed(andrea).Requests) > 0 {
						s.eq("before the office", strings.TrimSuffix(s.holds(lukas, s.nora, s.photos), "!"), "open")
						s.take()
					}
					says := "1"
					switch {
					case a == no || b == no || child && c == no:
						says = "0"
					case a == unsaid && b == unsaid || child && c == unsaid:
						says = "open"
					}
					s.eq(fmt.Sprintf("mother %d, father %d, child %d (asked %v)", a, b, c, child), s.holds(lukas, s.nora, s.photos), says)
					s.eq("the photos ask the same", s.text(`SELECT coalesce(photo_consent($1::uuid, 'CLASS', '2027-01-11')::text, 'open')`, s.nora), map[string]string{"1": "true", "0": "false", "open": "open"}[says])
				}
			}
		}
	}
}

// UJ-17.E192: an answer waits, is taken back and is taken over; a withdrawal is reported until then, or holds at once.
func TestPermissions_waitsForTheOffice(t *testing.T) {
	s := newSite(t)
	father, id := s.father(), s.village()
	s.eq("nobody has answered", s.holds(lukas, s.nora, id), "open")
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.eq("it waits", s.holds(lukas, s.nora, id), "open")
	s.eq("the secretary hears", s.got(permissions.KindAsked, andrea), "1")
	s.eq("not the school admin while there is one", s.got(permissions.KindAsked, karin), "0")
	s.eq("the father hears", s.got(permissions.KindOther, father), "1")
	r := s.allowed(andrea).Requests
	if len(r) != 1 || r[0].ByName != mirjam || r[0].ByChild || r[0].Before != nil || r[0].GetAfter() != 2 || r[0].ClassName == "" {
		t.Fatalf("what waits: %v", r)
	}
	s.changed = nil
	s.take()
	s.eq("it holds", s.holds(lukas, s.nora, id), "2")
	s.eq("the features follow", strings.Join(s.changed, ","), s.nora)
	s.eq("she hears", s.got(permissions.KindHolds, mirjam), "1")
	s.eq("the coach hears", s.got(permissions.KindTeam, lukas), "1")
	s.eq("the school admin hears", s.got(permissions.KindTeam, karin), "1")

	// She changes her mind twice: nothing waits, nobody has to do anything.
	s.mustAnswer(mirjam, s.nora, id, no)
	s.eq("reported", s.holds(lukas, s.nora, id), "2!")
	s.eq("by its name", s.got(permissions.KindWithdrawal, andrea), "1")
	if x := s.mine(mirjam, s.nora, id); len(x.Answers) != 2 || !x.Answers[0].Holds || x.Answers[0].Waiting || !x.Answers[1].Waiting || x.GetChoice() != 2 {
		t.Errorf("her page: %v", x)
	}
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.eq("taken back", s.holds(lukas, s.nora, id), "2")
	if r := s.allowed(andrea).Requests; len(r) != 0 {
		t.Errorf("still waits: %v", r)
	}
	// The father is more careful: that is a withdrawal too, and Mirjam's yes changes nothing any more.
	s.mustAnswer(father, s.nora, id, 1)
	s.eq("the father", s.holds(lukas, s.nora, id), "2!")
	s.take()
	s.eq("the more careful one", s.holds(lukas, s.nora, id), "1")

	s.atOnce(true)
	s.mustAnswer(mirjam, s.nora, id, no)
	s.eq("at once", s.holds(lukas, s.nora, id), "0")
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.eq("a permission waits all the same", s.holds(lukas, s.nora, id), "0")
	s.take()
	s.eq("the father's again", s.holds(lukas, s.nora, id), "1")

	// The office enters a paper: it holds, and she reads who entered it.
	paper := func(who, user, note string) error {
		_, err := s.svc.AnswerPermission(s.as(who), &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: s.nora, TopicId: id, Choice: no, TextVersion: s.version(id), Note: note, UserId: user})
		return err
	}
	if err := paper(andrea, s.user(mirjam), "Ordner Einwilligungen"); err != nil {
		t.Fatal(err)
	}
	s.eq("from paper", s.holds(lukas, s.nora, id), "0")
	s.eq("entered by", s.mine(mirjam, s.nora, id).Answers[1].EnteredByName, andrea)
	want(t, "a stranger's paper", paper(andrea, s.user(lukas), "Ordner"), codes.InvalidArgument, "user_id")
	want(t, "nobody's paper", paper(andrea, "x", "Ordner"), codes.InvalidArgument, "user_id")
	want(t, "without a note", paper(andrea, s.user(mirjam), ""), codes.PermissionDenied, "student")
	want(t, "a teacher's paper", paper(lukas, s.user(mirjam), "Ordner"), codes.PermissionDenied, "student")
}

// UJ-17.E192: what the school changes, and who may decide.
func TestPermissions_theSchoolChanges(t *testing.T) {
	s := newSite(t)
	father, id := s.father(), s.village()
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.mustAnswer(mirjam, s.leo, id, no)
	s.take()
	s.mustAnswer(father, s.nora, id, 1)

	x := s.topic(id)
	x.Offered = false
	s.mustSave(x, false)
	s.eq("no more asked, what was said holds", s.holds(lukas, s.nora, id), "2!")
	want(t, "no new permission", s.answer(father, s.nora, id, 2), codes.InvalidArgument, "choice")
	x = s.topic(id)
	x.Offered, x.Description = true, "Nur zu zweit"
	_, err := s.save(x, false)
	want(t, "another text", err, codes.FailedPrecondition, "ask_again")
	old := &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: s.nora, TopicId: id, Choice: 2, TextVersion: s.version(id)}
	s.mustSave(x, true)
	s.eq("the yes ends", s.holds(lukas, s.nora, id), "open")
	s.eq("the no holds", s.holds(lukas, s.leo, id), "0")
	s.eq("she is asked again", s.got(permissions.KindAgain, mirjam), "1")
	if a := s.mine(mirjam, s.nora, id).Answers; len(a) != 1 || a[0].Holds {
		t.Errorf("her old answer: %v", a)
	}
	_, err = s.svc.AnswerPermission(s.as(mirjam), old)
	want(t, "to the old text", err, codes.Aborted, "stale")

	s.mustAnswer(mirjam, s.nora, id, 2)
	s.take()
	s.levelOf(id, s.nora, false, false)
	s.eq("her level is asked no more", s.holds(lukas, s.nora, id), "")
	want(t, "and nobody answers", s.answer(mirjam, s.nora, id, 1), codes.InvalidArgument, "user_id")
	s.levelOf(id, s.nora, true, true)
	s.eq("the child has to answer now", s.holds(lukas, s.nora, id), "open")
	s.levelOf(id, s.nora, true, false)

	s.mustAnswer(father, s.nora, id, no)
	s.exec(`UPDATE student_guardians sg SET consent_authority = false FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.user(father))
	s.eq("he may not decide any more", s.holds(lukas, s.nora, id), "2")
	if err := s.svc.Maintain(context.Background(), s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	s.eq("the night deletes it", s.text(`SELECT count(*)::text FROM permission_requests`), "0")
	want(t, "he may not answer", s.answer(father, s.nora, id, yes), codes.PermissionDenied, "student")
}

// UJ-17.E192: when a child has left, a no that waits holds, because nobody takes it over any more, and a yes is gone; the answers go a year later.
func TestMaintain_afterTheChildHasLeft(t *testing.T) {
	s := newSite(t)
	id := s.village()
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.mustAnswer(mirjam, s.leo, id, 2)
	s.take()
	s.mustAnswer(mirjam, s.nora, id, no)
	s.mustAnswer(mirjam, s.leo, id, 1) // less than before, and no no
	s.mustAnswer(mirjam, s.leo, s.photos, yes)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-30') WHERE student_id = ANY($1::uuid[])`, []string{s.nora, s.leo})
	told := s.got(permissions.KindTeam, karin)
	for _, x := range []struct {
		at                           time.Time
		waits, village, photos, leos string
	}{
		{time.Date(2027, 1, 20, 4, 0, 0, 0, clock.Zurich), "3", "2", "1", "2 open"},
		{time.Date(2027, 2, 10, 4, 0, 0, 0, clock.Zurich), "0", "0", "1", "1 open"},
		{time.Date(2028, 1, 15, 4, 0, 0, 0, clock.Zurich), "0", "0", "1", "1 open"},
		{time.Date(2028, 2, 10, 4, 0, 0, 0, clock.Zurich), "0", "open", "1", "open open"},
	} {
		s.clock.Set(x.at)
		s.changed = nil
		if err := s.svc.Maintain(context.Background(), s.clock.Now()); err != nil {
			t.Fatal(err)
		}
		day := x.at.Format(time.DateOnly)
		choice := func(topic, student string) string {
			return s.text(`SELECT coalesce(permission_choice($1::uuid, $2::uuid, $3::date)::text, 'open')`, topic, student, day)
		}
		s.eq(day+" waits", s.text(`SELECT count(*)::text FROM permission_requests`), x.waits)
		s.eq(day+" the village", choice(id, s.nora), x.village)
		s.eq(day+" the photos", choice(s.photos, s.nora), x.photos)
		s.eq(day+" her brother", choice(id, s.leo)+" "+choice(s.photos, s.leo), x.leos)
		if first := day == "2027-02-10"; first != (len(s.changed) == 2) {
			t.Errorf("%s: the features follow %v", day, s.changed)
		}
	}
	s.eq("the school admin hears of both", told+" "+s.got(permissions.KindTeam, karin), "3 5")
	s.eq("the trail", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'PERMISSION_ANSWER_TAKEN' AND actor_user_id IS NULL`), "2")
}

// UJ-17.E192, E193: after a child has left, what is allowed can be taken back, and it holds at once; nothing new is allowed.
func TestPermissions_afterTheChildHasLeft(t *testing.T) {
	s := newSite(t)
	father, id := s.father(), s.village()
	const nora = "Nora Keller"
	s.levelOf(s.photos, s.nora, true, true)
	for _, who := range []string{mirjam, father, nora} {
		s.mustAnswer(who, s.nora, s.photos, yes)
	}
	s.mustAnswer(mirjam, s.nora, id, 1)
	s.take()
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-10') WHERE student_id = ANY($1::uuid[])`, []string{s.nora, s.leo})
	choice := func(topic string) string {
		return s.text(`SELECT coalesce(permission_choice($1::uuid, $2::uuid, '2027-01-11')::text, 'open')`, topic, s.nora)
	}
	out, err := s.svc.ListPermissions(s.as(mirjam), &corev1.ListPermissionsRequest{})
	if err != nil || len(out.Children) != 1 || !out.Children[0].Left || !out.Children[0].MayAnswer || len(out.Children[0].Topics) != 2 {
		t.Fatalf("her page, without her son about whom nobody said anything: %v, %v", out, err)
	}
	want(t, "more than before", s.answer(mirjam, s.nora, id, 2), codes.PermissionDenied, "student")
	want(t, "a first yes", s.answer(father, s.nora, id, 1), codes.PermissionDenied, "student")
	want(t, "a yes about her son", s.answer(mirjam, s.leo, s.photos, yes), codes.PermissionDenied, "student")
	want(t, "a yes from paper", s.paper(andrea, s.nora, id, s.user(father), 2), codes.PermissionDenied, "student")
	s.eq("nothing changed", choice(id)+choice(s.photos), "11")
	s.changed = nil
	s.mustAnswer(mirjam, s.nora, id, no)
	s.eq("her no holds at once", choice(id)+" "+s.text(`SELECT count(*)::text FROM permission_requests`), "0 0")
	if len(s.changed) != 1 {
		t.Errorf("the features follow %v", s.changed)
	}
	s.eq("the school admin hears", s.got(permissions.KindTeam, karin), "3")
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		reg := notify.NewRegistry()
		permissions.Register(reg, notify.NewTopics())
		list, _, err := notify.NewReader(reg).List(context.Background(), tx, authz.Subject{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}, s.clock.Now(), i18n.DeCH, 0)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(e notify.Entry) bool {
			return strings.Contains(e.What, "Dorf am Mittag") && strings.Contains(e.What, "Nein")
		}) {
			t.Errorf("she does not find the notice about a child who has left: %v", list)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want(t, "no way back", s.answer(mirjam, s.nora, id, 1), codes.PermissionDenied, "student")

	card, err := s.svc.ListAllowed(s.as(andrea), &corev1.ListAllowedRequest{StudentId: s.nora})
	if err != nil || len(card.Children) != 1 {
		t.Fatalf("the office on her page: %v, %v", card, err)
	}
	s.eq("she is not on the list", s.holds(andrea, s.nora, s.photos), "")
	if card, err = s.svc.ListAllowed(s.as(lukas), &corev1.ListAllowedRequest{StudentId: s.nora}); err != nil || len(card.Children) != 0 {
		t.Errorf("a teacher on her page: %v, %v", card, err)
	}
	if err := s.paper(andrea, s.nora, s.photos, s.user(father), no); err != nil {
		t.Errorf("a no from paper: %v", err)
	}
	s.eq("it holds", choice(s.photos), "0")

	// A no that waited when she left, and that the mother says again before the night.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-07-03') WHERE student_id = $1::uuid`, s.leo)
	s.mustAnswer(mirjam, s.leo, s.photos, yes)
	s.take()
	s.mustAnswer(mirjam, s.leo, s.photos, no)
	request := s.text(`SELECT request_id::text FROM permission_requests`)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-10') WHERE student_id = $1::uuid`, s.leo)
	want(t, "the yes of before her no", s.answer(mirjam, s.leo, s.photos, yes), codes.PermissionDenied, "student")
	want(t, "and from paper", s.paper(andrea, s.leo, s.photos, s.user(mirjam), yes), codes.PermissionDenied, "student")
	s.eq("her no still waits", s.text(`SELECT request_id::text FROM permission_requests`), request)
	_, err = s.svc.TakeOverPermissions(s.as(andrea), &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: []string{request}})
	want(t, "the office takes over nothing more", err, codes.PermissionDenied, "student")
	s.mustAnswer(mirjam, s.leo, s.photos, no)
	s.eq("it holds", s.text(`SELECT photo_consent($1::uuid, 'CLASS', '2027-01-11')::text`, s.leo), "false")
}

// UJ-17.E192: about a child who has left the office alone finds a notice, only the one of what is allowed, and nobody whom a pickup restriction keeps from her.
func TestNotices_afterTheChildHasLeft(t *testing.T) {
	s := newSite(t)
	const sandra = "Sandra Wyss"
	reg := notify.NewRegistry()
	permissions.Register(reg, notify.NewTopics())
	finds := func(who string, roles authz.Role) (out string) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			list, _, err := notify.NewReader(reg).List(context.Background(), tx, authz.Subject{UserID: s.user(who), Roles: roles}, s.clock.Now(), i18n.DeCH, 0)
			for _, e := range list {
				out += e.Kind + " "
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		for i, kind := range []string{permissions.KindAsked, permissions.KindTeam} {
			if _, err := notify.NewBatch("", s.clock.Now().Add(time.Duration(i)*time.Second)).Add(context.Background(), tx,
				notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: s.leo}, s.user(andrea), s.user(lukas), s.user(sandra)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	both := permissions.KindTeam + " " + permissions.KindAsked + " "
	s.eq("the coach before", finds(lukas, authz.RoleTeacher), both)
	s.eq("the office before", finds(andrea, authz.RoleSecretary), both)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-10') WHERE student_id = $1::uuid`, s.leo)
	s.eq("the coach", finds(lukas, authz.RoleTeacher), "")
	s.eq("the office", finds(andrea, authz.RoleSecretary), permissions.KindTeam+" ")
	s.eq("another of the office", finds(sandra, authz.RoleSecretary), permissions.KindTeam+" ")
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 1', '[2027-01-11,)', $3 FROM guardians WHERE user_id = $2::uuid`, s.leo, s.user(sandra), s.clock.Now())
	s.eq("whom a restriction names", finds(sandra, authz.RoleSecretary), "")
}

// UJ-17.E193: a child reads and says only what is hers, nobody of the team learns who said no, and the office never decides about a child of its own.
//
// @UJ-17.E193
func TestPermissions_who(t *testing.T) {
	s := newSite(t)
	id, nora := s.village(), "Nora Keller"
	s.levelOf(s.photos, s.nora, true, true)
	want(t, "for her brother", s.answer(nora, s.leo, s.photos, yes), codes.PermissionDenied, "student")
	want(t, "where she is not asked", s.answer(nora, s.nora, id, yes), codes.InvalidArgument, "user_id")
	want(t, "the kitchen", s.answer(elena, s.nora, id, yes), codes.PermissionDenied, "student")
	s.mustAnswer(mirjam, s.nora, s.photos, no)
	s.mustAnswer(nora, s.nora, s.photos, yes)
	s.take()
	x := s.mine(nora, "", s.photos)
	if len(x.Answers) != 1 || !x.Answers[0].Own || x.Choice != nil {
		t.Errorf("Nora reads what her mother said: %v", x)
	}
	if s.mine(nora, "", id) != nil {
		t.Error("Nora reads a topic she is not asked about")
	}
	s.eq("no notice to her about her mother", s.text(`SELECT coalesce(string_agg(DISTINCT kind, ','), '') FROM notifications WHERE user_id = $1::uuid AND kind LIKE 'permissions.%'`, s.user(nora)), permissions.KindOwn)
	for _, who := range []string{lukas, claud} {
		all := s.allowed(who)
		if len(all.Requests) != 0 || all.MayTakeOver {
			t.Errorf("%s reads what waits", who)
		}
		_, err := s.svc.ListPermissions(s.as(who), &corev1.ListPermissionsRequest{StudentId: s.nora})
		want(t, who, err, codes.PermissionDenied, "student")
	}
	for _, c := range s.allowed(claud).Children {
		if len([]rune(c.LastName)) != 2 {
			t.Fatalf("the care staff reads the last name %q", c.LastName)
		}
	}
	if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND convert_from(payload, 'LATIN1') LIKE '%Mirjam%'`, permissions.KindTeam); n != "0" {
		t.Errorf("%s notices of the team name who said no", n)
	}

	// Andrea is Nora's guardian too: her own child is not on her list, and she takes nothing over for her.
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, $3, $3) RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g`, s.nora, s.user(andrea), s.clock.Now())
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.eq("her own child", s.holds(andrea, s.nora, id), "")
	if r := s.allowed(andrea).Requests; len(r) != 0 {
		t.Errorf("she would take over for her own child: %v", r)
	}
	s.eq("the school admin hears instead", s.got(permissions.KindAsked, karin), "1")
	request := s.text(`SELECT request_id::text FROM permission_requests`)
	take := func(who string, ids ...string) error {
		_, err := s.svc.TakeOverPermissions(s.as(who), &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: ids})
		return err
	}
	want(t, "her own child", take(andrea, request), codes.PermissionDenied, "student")
	want(t, "one that is gone", take(karin, request, key()), codes.FailedPrecondition, "gone")
	s.eq("nothing was taken over", s.holds(lukas, s.nora, id), "open")
	want(t, "nothing", take(karin), codes.InvalidArgument, "request_ids")
	want(t, "no ID", take(karin, "x"), codes.InvalidArgument, "request_ids")
	if err := take(karin, request, strings.ToUpper(request)); err != nil {
		t.Fatal(err)
	}
	want(t, "twice", take(karin, request), codes.FailedPrecondition, "gone")
	s.eq("it holds", s.holds(lukas, s.nora, id), "2")

	for what, x := range map[string]struct {
		change  func(*corev1.AnswerPermissionRequest)
		code    codes.Code
		message string
	}{
		"no child":       {func(r *corev1.AnswerPermissionRequest) { r.StudentId = "x" }, codes.InvalidArgument, "student_id"},
		"no topic":       {func(r *corev1.AnswerPermissionRequest) { r.TopicId = "x" }, codes.NotFound, "topic"},
		"another topic":  {func(r *corev1.AnswerPermissionRequest) { r.TopicId = key() }, codes.NotFound, "topic"},
		"no such answer": {func(r *corev1.AnswerPermissionRequest) { r.Choice = 3 }, codes.InvalidArgument, "choice"},
		"a long note":    {func(r *corev1.AnswerPermissionRequest) { r.Note = strings.Repeat("x", 301) }, codes.InvalidArgument, "note"},
	} {
		r := &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: s.nora, TopicId: id, Choice: 1, TextVersion: s.version(id)}
		x.change(r)
		_, err := s.svc.AnswerPermission(s.as(mirjam), r)
		want(t, what, err, x.code, x.message)
	}
	_, err := s.svc.ListPermissions(s.as(mirjam), &corev1.ListPermissionsRequest{StudentId: "x"})
	want(t, "no child", err, codes.InvalidArgument, "student_id")
	_, err = s.svc.ListAllowed(s.as(lukas), &corev1.ListAllowedRequest{StudentId: "x"})
	want(t, "no child in the list", err, codes.InvalidArgument, "student_id")
	if all, err := s.svc.ListPermissions(s.as(mirjam), nil); err != nil || len(all.Children) != 2 || all.Children[0].FirstName != "Leo" {
		t.Errorf("both children, the younger first: %v, %v", all, err)
	}
}

// UJ-17.S194: the topics of the school.
func TestSettings(t *testing.T) {
	s := newSite(t)
	id := s.village()
	good := func() *corev1.PermissionTopic {
		return &corev1.PermissionTopic{Name: "Handy", Options: []string{"Nein", "Ja"}, Offered: true}
	}
	for what, x := range map[string]struct {
		change  func(*corev1.PermissionTopic)
		code    codes.Code
		message string
	}{
		"no name":          {func(x *corev1.PermissionTopic) { x.Name = " " }, codes.InvalidArgument, "name"},
		"the same name":    {func(x *corev1.PermissionTopic) { x.Name = "dorf am mittag" }, codes.AlreadyExists, "name"},
		"one answer":       {func(x *corev1.PermissionTopic) { x.Options = x.Options[:1] }, codes.InvalidArgument, "options"},
		"an empty answer":  {func(x *corev1.PermissionTopic) { x.Options[1] = "" }, codes.InvalidArgument, "options"},
		"twice the same":   {func(x *corev1.PermissionTopic) { x.Options[1] = "nein" }, codes.InvalidArgument, "options"},
		"a long text":      {func(x *corev1.PermissionTopic) { x.Description = strings.Repeat("x", 601) }, codes.InvalidArgument, "description"},
		"no level":         {func(x *corev1.PermissionTopic) { x.Levels = []*corev1.PermissionLevel{{LevelId: "x"}} }, codes.InvalidArgument, "levels"},
		"an unknown level": {func(x *corev1.PermissionTopic) { x.Levels = []*corev1.PermissionLevel{{LevelId: key()}} }, codes.InvalidArgument, "levels"},
		"no ID":            {func(x *corev1.PermissionTopic) { x.Id = "x" }, codes.NotFound, "topic"},
		"an unknown one":   {func(x *corev1.PermissionTopic) { x.Id = key() }, codes.NotFound, "topic"},
		"an old one":       {func(x *corev1.PermissionTopic) { x.Id = id; x.RowVersion = 9 }, codes.Aborted, "stale"},
	} {
		in := good()
		x.change(in)
		_, err := s.save(in, false)
		want(t, what, err, x.code, x.message)
	}
	remove := func(topic string) error {
		_, err := s.svc.RemovePermissionTopic(s.as(karin), &corev1.RemovePermissionTopicRequest{IdempotencyKey: key(), TopicId: topic})
		return err
	}
	s.mustAnswer(mirjam, s.nora, id, no)
	want(t, "answered", remove(id), codes.FailedPrecondition, "in_use")
	want(t, "the photos", remove(s.photos), codes.NotFound, "topic")
	want(t, "no ID", remove("x"), codes.NotFound, "topic")
	if err := remove(s.mustSave(good(), false)); err != nil {
		t.Error(err)
	}
	if x := s.topic(id); x.Answered != 1 || len(x.Levels) == 0 || !x.Levels[0].Asked {
		t.Errorf("the topic: %v", x)
	}
	s.atOnce(true)
	_, err := s.svc.SavePermissionRules(s.as(karin), &corev1.SavePermissionRulesRequest{IdempotencyKey: key(), RowVersion: 1})
	want(t, "an old rule", err, codes.Aborted, "stale")
	s.atOnce(true)
	s.eq("the trail", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'permissions'`), "4")
}

type sheet struct {
	grpc.ServerStream
	ctx  context.Context
	name string
	data []byte
}

func (x *sheet) Context() context.Context { return x.ctx }
func (x *sheet) Send(p *corev1.ExportAllowedResponse) error {
	x.name += p.FileName
	x.data = append(x.data, p.Data...)
	return nil
}

// printed is the text of the file about one child and one topic.
func (s *site) printed(who, student, topic string) string {
	s.t.Helper()
	out := &sheet{ctx: s.as(who)}
	if err := s.svc.ExportAllowed(&corev1.ExportAllowedRequest{StudentIds: []string{student}, TopicIds: []string{topic}}, out); err != nil {
		s.t.Fatal(err)
	}
	return string(pdftest.Plain(out.data))
}

// UJ-17.S196: the file holds what the page shows, and nobody whom the reader does not see.
func TestExportAllowed(t *testing.T) {
	s := newSite(t)
	id := s.village()
	s.exec(`UPDATE students SET last_name = 'Dvořák' WHERE student_id = $1::uuid`, s.leo)
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.take()
	s.mustAnswer(mirjam, s.nora, id, no)
	out := &sheet{ctx: s.as(lukas)}
	if err := s.svc.ExportAllowed(&corev1.ExportAllowedRequest{StudentIds: []string{s.nora, s.leo, key()}, TopicIds: []string{id, s.photos}, Narrowed: "Dorf am Mittag"}, out); err != nil {
		t.Fatal(err)
	}
	text := string(pdftest.Plain(out.data))
	for _, w := range []string{`Dorf am Mittag: Ja \(Widerruf gemeldet\)`, ": noch nicht beantwortet", ": erlaubt"} {
		if !strings.Contains(text, w) {
			t.Errorf("the sheet does not say %q", w)
		}
	}
	if strings.Contains(text, "Mirjam") || !strings.HasSuffix(out.name, ".pdf") {
		t.Errorf("%q names who answered", out.name)
	}
	for what, x := range map[string]*corev1.ExportAllowedRequest{
		"student_ids": {TopicIds: []string{id}}, "topic_ids": {StudentIds: []string{s.nora}, TopicIds: []string{"x"}},
		"narrowed": {StudentIds: []string{s.nora}, TopicIds: []string{id}, Narrowed: strings.Repeat("x", 601)},
	} {
		want(t, what, s.svc.ExportAllowed(x, out), codes.InvalidArgument, what)
	}
}

// Two of the office take over the same answer: one does, the other reads that it is gone.
func TestTakeOver_twoAtOnce(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	id := s.text(`SELECT request_id::text FROM permission_requests`)
	who := []context.Context{s.as(andrea), s.as(karin)}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range who {
		wg.Go(func() {
			_, errs[i] = s.svc.TakeOverPermissions(who[i], &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: []string{id}})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("one takes it over: %v", errs)
	}
	for _, err := range errs {
		if err != nil {
			want(t, "the other", err, codes.FailedPrecondition, "gone")
		}
	}
	s.eq("once", s.got(permissions.KindHolds, mirjam), "1")
}

// A database that fails in the middle leaves nothing behind.
func TestPermissions_faults(t *testing.T) {
	s := newSite(t)
	s.father()
	id := s.village()
	s.mustAnswer(mirjam, s.nora, id, 2)
	pool, cutter := testfx.Faulty(t, s.pool)
	svc := s.on(pool, &people.Hooks{})
	office, mother, admin := s.as(andrea), s.as(mirjam), s.as(karin)
	x := s.topic(id)
	x.Description = "Anders"
	const state = `SELECT (SELECT count(*) FROM permission_requests)::text || (SELECT count(*) FROM permission_answers) || (SELECT count(*) FROM notifications) || (SELECT count(*) FROM domain_events)
		|| (SELECT count(*) FROM admin_audit_log) || (SELECT sum(row_version) FROM permission_topics)`
	version := s.version(id)
	// One after the other: each goes through in the end, and the next one builds on it.
	for _, c := range []struct {
		what string
		do   func() error
	}{
		{"answer", func() error {
			_, err := svc.AnswerPermission(mother, &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: s.nora, TopicId: id, Choice: 1, TextVersion: version})
			return err
		}},
		{"paper", func() error {
			_, err := svc.AnswerPermission(office, &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: s.leo, TopicId: id, Choice: 1, TextVersion: version, Note: "Ordner", UserId: s.user(mirjam)})
			return err
		}},
		{"take over", func() error {
			_, err := svc.TakeOverPermissions(office, &corev1.TakeOverPermissionsRequest{IdempotencyKey: key(), RequestIds: []string{s.text(`SELECT request_id::text FROM permission_requests`)}})
			return err
		}},
		{"topic", func() error {
			_, err := svc.SavePermissionTopic(admin, &corev1.SavePermissionTopicRequest{IdempotencyKey: key(), Topic: x, AskAgain: true})
			return err
		}},
		{"rules", func() error {
			_, err := svc.SavePermissionRules(admin, &corev1.SavePermissionRulesRequest{IdempotencyKey: key(), WithdrawAtOnce: true, RowVersion: 1})
			return err
		}},
		{"list", func() error { _, err := svc.ListAllowed(office, nil); return err }},
		{"mine", func() error { _, err := svc.ListPermissions(mother, nil); return err }},
		{"settings", func() error { _, err := svc.GetPermissionSettings(admin, nil); return err }},
		{"print", func() error {
			return svc.ExportAllowed(&corev1.ExportAllowedRequest{StudentIds: []string{s.nora}, TopicIds: []string{id}}, &sheet{ctx: office})
		}},
	} {
		cutter.EveryStatement(t, s.pool, c.what, state, c.do)
	}
}

// What the notices say: the photos in the words of the program, everything else as the school calls it, and the team learns when published photos have to go.
func TestPermissions_notices(t *testing.T) {
	reg := notify.NewRegistry()
	permissions.Register(reg, notify.NewTopics())
	const out = "Bitte nehmt schon veröffentlichte Fotos und Videos mit dem Kind weg."
	for _, c := range []struct {
		name, kind     string
		p              notify.Params
		says, saysNone string
	}{
		{"photos refused", permissions.KindTeam, notify.Params{Subject: "Klasse", Before: "photo", After: "refused"}, "Fotos und Videos: Klasse|nicht erlaubt|" + out, "refused"},
		{"photos no longer answered", permissions.KindTeam, notify.Params{Subject: "Klasse", Before: "photo", After: "open"}, out, "erlaubt"},
		{"photos allowed", permissions.KindTeam, notify.Params{Subject: "Klasse", Before: "photo", After: "given"}, "jetzt: erlaubt", out},
		{"the village", permissions.KindTeam, notify.Params{Subject: "Dorf", After: "Nur im Einzelfall"}, "Dorf|Nur im Einzelfall", out},
		{"her answer", permissions.KindHolds, notify.Params{Subject: "Klasse", Before: "photo", After: "refused"}, "nicht erlaubt", out},
	} {
		got, ok := reg.Render(i18n.DeCH, notify.View{Kind: c.kind, Params: c.p, Student: &notify.Student{FirstName: "Nora", LastName: "Keller"}})
		for _, part := range strings.Split(c.says, "|") {
			if !ok || !strings.Contains(got.What, part) {
				t.Errorf("%s: %q, want %q", c.name, got.What, part)
			}
		}
		if strings.Contains(got.What, c.saysNone) {
			t.Errorf("%s: %q, want nothing of %q", c.name, got.What, c.saysNone)
		}
	}
}

// REQ-CUST-GOV-090: a list of children shows what is allowed as the page shows it, for the team alone, and says who has not answered.
func TestChildData(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(mirjam, s.leo, s.photos, 1)
	s.take()
	pupils, now := []string{s.leo, s.nora}, s.clock.Now()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		fields, err := permissions.ChildData(context.Background(), tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(fields, func(f childdata.Field) bool { return f.Key == "permissions.class" })
		f := fields[i]
		if !f.Photo || !f.Listed || len(f.Options) != 2 {
			t.Errorf("the photos of the class: %+v", f)
		}
		got, err := f.ValuesOf(context.Background(), tx, now, pupils)
		if err != nil {
			return err
		}
		if len(got) != 1 || got[s.leo].Value.GetText() != "1" {
			t.Errorf("Leo's family said yes, Nora's nothing: %v", got)
		}
		asked, err := f.Asked(context.Background(), tx, now, pupils)
		if err != nil {
			return err
		}
		if !asked[s.leo] || !asked[s.nora] {
			t.Errorf("who is asked: %v", asked)
		}
		for roles, want := range map[authz.Role]bool{authz.RoleTeacher: true, authz.RoleSecretary: true, authz.RoleGuardian: false, authz.RoleFinanceAdmin: false} {
			may, err := f.ReadableOf(context.Background(), tx, now, session.Principal{UserID: s.user("Petra Lang"), Roles: roles}, pupils)
			if err != nil {
				return err
			}
			if may[s.leo] != want {
				t.Errorf("role %d reads it: %t", roles, may[s.leo])
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
