package permissions_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

func (s *site) on2027(month time.Month, day int) {
	s.clock.Set(time.Date(2027, month, day, 9, 0, 0, 0, clock.Zurich))
}

// nextYear is the school year after the one of the fixture, with one class.
func (s *site) nextYear() string {
	return s.text(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2027-05-01') RETURNING academic_year_id)
		INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y RETURNING class_id::text`)
}

func (s *site) enrolled(student, class, period string, grade int) {
	s.t.Helper()
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, $2::daterange, $3, $4::uuid)`, student, period, grade, class)
}

func (s *site) paper(who, student, topic, guardian string, choice int32) error {
	_, err := s.svc.AnswerPermission(s.as(who), &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: student, TopicId: topic, Choice: choice, TextVersion: s.version(strings.ToLower(topic)),
		Note: "Ordner Einwilligungen", UserId: guardian})
	return err
}

// UJ-17.E192: in the summer no enrolment runs, and what was said holds on; with the first day of the new school year the rules of the new level do.
func TestPermissions_acrossTheSummer(t *testing.T) {
	s := newSite(t)
	const nora = "Nora Keller"
	id := s.village()
	s.levelOf(s.photos, s.nora, true, true)
	s.levelOf(id, s.nora, true, true)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.mustAnswer(nora, s.nora, s.photos, no)
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.mustAnswer(mirjam, s.leo, s.photos, yes)
	s.take()
	class := s.nextYear()
	s.enrolled(s.nora, class, "[2027-08-16,2028-07-31)", 5) // where Leo was
	s.enrolled(s.leo, class, "[2027-08-16,2028-07-31)", 9)  // where Nora was

	check := func(day, photos, village, leo string) {
		t.Helper()
		s.eq(day+": her no", s.holds(lukas, s.nora, s.photos), photos)
		s.eq(day+": the village", s.holds(lukas, s.nora, id), village)
		s.eq(day+": her brother", s.holds(lukas, s.leo, s.photos), leo)
		s.eq(day+": the photos ask the same", s.text(`SELECT coalesce(photo_consent($1::uuid, 'SCHOOL', $2::date)::int::text, 'open')`, s.nora, day), photos)
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		here, _, err := attending.At(context.Background(), s.pool, at)
		if err != nil {
			t.Fatal(err)
		}
		ids, days := attending.Days(here)
		s.eq(day+": the level is that of attending.At", s.text(`SELECT count(*)::text FROM unnest($1::uuid[], $2::date[]) x (id, day) WHERE permission_level(id, $3::date) IS DISTINCT FROM student_level_id(id, day, day)`, ids, days, day), "0")
	}
	s.on2027(time.July, 2)
	check("2027-07-02", "0", "open", "1")
	s.on2027(time.July, 3)
	check("2027-07-03", "0", "open", "1")
	s.on2027(time.July, 15)
	check("2027-07-15", "0", "open", "1")
	s.mustAnswer(nora, s.nora, id, 1) // she can still answer
	s.take()
	check("2027-07-15", "0", "1", "1")
	s.on2027(time.August, 15)
	check("2027-08-15", "0", "1", "1")
	s.on2027(time.August, 16)
	check("2027-08-16", "1", "2", "open") // on her new level she is not asked, and he is
	want(t, "nobody asks her", s.answer(nora, s.nora, id, no), codes.InvalidArgument, "user_id")

	// A grade that no level holds: what she said counts, in doubt nothing becomes allowed.
	s.exec(`UPDATE school_levels SET grade_from = grade_to WHERE 5 BETWEEN grade_from AND grade_to AND grade_from < grade_to AND grade_to > 5`)
	s.exec(`UPDATE school_levels SET grade_to = grade_from WHERE 5 BETWEEN grade_from AND grade_to AND grade_from < 5`)
	s.eq("no level", s.text(`SELECT coalesce(permission_level($1::uuid, '2027-08-16')::text, 'none')`, s.nora), "none")
	s.eq("in doubt her no", s.text(`SELECT permission_choice($1::uuid, $2::uuid, '2027-08-16')::text`, s.photos, s.nora), "0")
}

// UJ-17.E192: the family of a child who comes later answers already; the office finds it on the list and takes it over, the team reads nothing of her yet.
func TestPermissions_aChildWhoComesLater(t *testing.T) {
	s := newSite(t)
	mia := s.text(`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Mia', 'Keller', 'de-CH', $1, $1) RETURNING student_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT student_id, (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid), true, true, false, false, true, false, '[2027-01-01,)' FROM s RETURNING student_id::text`, s.clock.Now(), s.user(mirjam))
	s.enrolled(mia, s.text(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, s.leo), "[2027-02-01,2027-07-03)", 2)
	s.mustAnswer(mirjam, mia, s.photos, yes)
	s.eq("the secretary hears", s.got(permissions.KindAsked, andrea), "1")
	r := s.allowed(andrea).Requests
	if len(r) != 1 || r[0].StudentId != mia || r[0].ClassName == "" {
		t.Fatalf("what waits: %v", r)
	}
	names := func(who string) (out []string) {
		for _, c := range s.allowed(who).Children {
			if c.LastName == "Keller" {
				out = append(out, fmt.Sprintf("%s %d.%d.", c.FirstName, c.GetComesOn().GetDay(), c.GetComesOn().GetMonth()))
			}
		}
		return out
	}
	s.eq("by name, with her first day", fmt.Sprint(names(andrea)), "[Leo 0.0. Mia 1.2. Norah 0.0.]")
	s.eq("not for the team", fmt.Sprint(names(lukas)), "[Leo 0.0. Norah 0.0.]")
	if text := s.printed(andrea, mia, s.photos); !strings.Contains(text, "Eintritt am 01.02.2027") {
		t.Errorf("the PDF: %s", text)
	}
	s.take()
	s.eq("the office reads it", s.holds(andrea, mia, s.photos), "1")
	s.eq("the team not yet", s.holds(lukas, mia, s.photos), "")
	s.on2027(time.February, 1)
	s.eq("from her first day", s.holds(lukas, mia, s.photos), "1")
}

// UJ-17.E192: a paper holds at once also when the same answer waits, and the trail names who took over what, never the answer.
func TestPermissions_paperAndTrail(t *testing.T) {
	s := newSite(t)
	father := s.father()
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	if err := s.paper(andrea, s.nora, s.photos, s.user(mirjam), yes); err != nil {
		t.Fatal(err)
	}
	s.eq("it holds", s.holds(lukas, s.nora, s.photos), "1")
	if x := s.mine(mirjam, s.nora, s.photos); len(x.Answers) != 1 || x.Answers[0].Waiting || x.Answers[0].EnteredByName != andrea {
		t.Errorf("her page: %v", x)
	}
	s.eq("with the note", s.text(`SELECT note FROM permission_answers`), "Ordner Einwilligungen")
	s.eq("the father hears once", s.got(permissions.KindOther, father), "1")
	const trail = `SELECT coalesce(string_agg(concat_ws('|', actor_user_id, related_id, field, before_value, after_value, reason), ' ' ORDER BY at), '') FROM admin_audit_log WHERE action = 'PERMISSION_ANSWER_TAKEN'`
	s.eq("nothing was taken over", s.text(trail), "")
	s.mustAnswer(father, s.nora, s.photos, no)
	s.take()
	s.eq("taken over", strings.TrimRight(s.text(trail), "|"), s.user(andrea)+"|"+s.user(father)+"|Schulintern")
}

// UJ-17.E193: an ID with capital letters is the same child, person and topic, and nobody says anything about a child who has left.
func TestPermissions_capitalLetters(t *testing.T) {
	s := newSite(t)
	s.father()
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, $3, $3) RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, s.nora, s.user(andrea), s.clock.Now())
	up := strings.ToUpper
	want(t, "a paper for her own child", s.paper(andrea, up(s.nora), up(s.photos), up(s.user(mirjam)), yes), codes.PermissionDenied, "student")
	s.eq("nothing holds", s.holds(lukas, s.nora, s.photos), "open")
	if _, err := s.svc.AnswerPermission(s.as(mirjam), &corev1.AnswerPermissionRequest{IdempotencyKey: key(), StudentId: up(s.nora), TopicId: up(s.photos), Choice: yes, TextVersion: 1}); err != nil {
		t.Errorf("her mother: %v", err)
	}
	if x := s.mine(mirjam, up(s.nora), s.photos); x == nil || len(x.Answers) != 1 {
		t.Errorf("her page: %v", x)
	}
	if err := s.paper(andrea, up(s.leo), up(s.photos), up(s.user(mirjam)), yes); err != nil {
		t.Errorf("a paper for another child: %v", err)
	}
	if out, err := s.svc.ListAllowed(s.as(lukas), &corev1.ListAllowedRequest{StudentId: up(s.leo)}); err != nil || len(out.Children) != 1 {
		t.Errorf("one child: %v, %v", out, err)
	}
	x := s.topic(s.photos)
	x.Id, x.Levels[0].LevelId = up(x.Id), up(x.Levels[0].LevelId)
	s.eq("the topic", s.mustSave(x, false), s.photos)
	village := s.village()
	if _, err := s.svc.RemovePermissionTopic(s.as(karin), &corev1.RemovePermissionTopicRequest{IdempotencyKey: key(), TopicId: up(village)}); err != nil {
		t.Error(err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-10') WHERE student_id = $1::uuid`, s.leo)
	village = s.village()
	want(t, "a yes about a child who has left", s.paper(andrea, up(s.leo), up(village), up(s.user(mirjam)), yes), codes.PermissionDenied, "student")
}

// UJ-17.S194: the school lets the child answer no more. Her no would fall away without a word, so the school admin reads before how many do, and says that she wants it.
func TestSettings_theNoOfTheChildFallsAway(t *testing.T) {
	s := newSite(t)
	const nora = "Nora Keller"
	level := s.text(`SELECT permission_level($1::uuid, '2027-01-11')::text`, s.nora)
	set := func(asked, child bool) (*corev1.PermissionTopic, int32) {
		t.Helper()
		x, n := s.topic(s.photos), int32(-1)
		for _, l := range x.Levels {
			if l.LevelId == level {
				n, l.Asked, l.ChildAnswers = l.ChildNo, asked, child
			} else if l.ChildNo != 0 {
				t.Errorf("%s: %d", l.Name, l.ChildNo)
			}
		}
		return x, n
	}
	refused := func(what string, count int32) {
		t.Helper()
		x, n := set(true, false)
		if n != count {
			t.Errorf("%s: %d, want %d", what, n, count)
		}
		_, err := s.save(x, false)
		want(t, what, err, codes.FailedPrecondition, "child_no")
	}
	s.levelOf(s.photos, s.nora, true, true)
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.mustAnswer(nora, s.nora, s.photos, no)
	refused("it waits for the office", 1)
	s.take()
	refused("it holds", 1)
	s.eq("nothing changed", s.holds(lukas, s.nora, s.photos), "0")

	// A level that is asked no more allows nothing; asked again without the child, her no would be gone too.
	x, _ := set(false, false)
	s.mustSave(x, false)
	refused("asked again", 1)

	x, _ = set(true, false)
	if _, err := s.svc.SavePermissionTopic(s.as(karin), &corev1.SavePermissionTopicRequest{IdempotencyKey: key(), Topic: x, DropChildNo: true}); err != nil {
		t.Fatal(err)
	}
	s.eq("the yes of her mother holds", s.holds(lukas, s.nora, s.photos), "1")
	if _, n := set(true, false); n != 0 {
		t.Errorf("afterwards: %d", n)
	}
	s.levelOf(s.photos, s.nora, true, false)
}

// UJ-17.S194: the school lets the child answer too. The school admin reads before how many permissions are open then, and whoever has to do something hears of it once.
func TestSettings_theChildAnswersToo(t *testing.T) {
	s := newSite(t)
	const nora = "Nora Keller"
	opens := func(student string) int32 {
		t.Helper()
		level := s.text(`SELECT permission_level($1::uuid, '2027-01-11')::text`, student)
		for _, l := range s.topic(s.photos).Levels {
			if l.LevelId == level {
				return l.ChildOpen
			}
		}
		return -1
	}
	s.mustAnswer(mirjam, s.nora, s.photos, yes)
	s.mustAnswer(mirjam, s.leo, s.photos, yes)
	if n := opens(s.nora); n != 0 {
		t.Errorf("before it holds: %d", n)
	}
	s.take()
	if n := opens(s.nora); n != 1 {
		t.Errorf("open afterwards: %d, want 1", n)
	}
	s.levelOf(s.photos, s.nora, true, true)
	if n := opens(s.nora); n != 0 {
		t.Errorf("she answers already: %d", n)
	}
	s.eq("it is open", s.holds(lukas, s.nora, s.photos), "open")
	s.eq("her mother hears, for her alone", s.got(permissions.KindChild, mirjam), "1")
	s.eq("she hears", s.got(permissions.KindMissing, nora), "1")
	s.levelOf(s.photos, s.nora, true, true)
	s.eq("once", s.got(permissions.KindMissing, nora), "1")
	s.mustAnswer(nora, s.nora, s.photos, yes)
	s.take()
	s.levelOf(s.photos, s.nora, true, false)
	if n := opens(s.nora); n != 0 {
		t.Errorf("she has answered: %d", n)
	}
	s.levelOf(s.photos, s.nora, true, true)
	s.eq("nothing is missing", s.got(permissions.KindMissing, nora)+s.got(permissions.KindChild, mirjam), "11")
}

// UJ-17.E192: another text is told to those whose answer ends: also the child, not a family that has left nor one whose level is not asked.
func TestPermissions_whoHearsOfAnotherText(t *testing.T) {
	s := newSite(t)
	const nora = "Nora Keller"
	id := s.village()
	s.levelOf(id, s.nora, true, true)
	s.mustAnswer(mirjam, s.leo, id, 2)
	s.mustAnswer(nora, s.nora, id, 2) // her mother has not answered
	s.take()
	again := func(text string) {
		t.Helper()
		x := s.topic(id)
		x.Description = text
		s.mustSave(x, true)
	}
	again("Nur zu zweit")
	s.eq("the child, whose yes ends", s.got(permissions.KindMissing, nora), "1")
	s.eq("her mother, for both", s.got(permissions.KindAgain, mirjam), "2")

	s.mustAnswer(mirjam, s.leo, id, 2)
	s.mustAnswer(mirjam, s.nora, id, 2)
	s.take()
	s.levelOf(id, s.nora, false, false)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-10') WHERE student_id = $1::uuid`, s.leo)
	x := s.topic(id)
	x.Description = "Nur zu dritt"
	s.mustSave(x, false) // nobody's answer ends, so she is not asked either
	s.eq("nobody hears", s.got(permissions.KindAgain, mirjam)+s.got(permissions.KindMissing, nora), "21")
}
