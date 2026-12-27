package comm_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What the questions of a list tell about a child goes through the eyes of who asks, like the list itself (REQ-CUST-GOV-092, -094).

// nothing is what the cells of a column say that somebody reads of nobody.
const nothing = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_EMPTY

// kept is a field that the test fills: who reads it, for whom there is a value, and the entries of its log.
type kept struct {
	readers []string // user IDs
	of      map[string]string
	log     []string
}

func (s *site) keeps(name string, protection corev1.ChildFieldProtection, readers ...string) *kept {
	k := &kept{of: map[string]string{}}
	for _, r := range readers {
		k.readers = append(k.readers, s.user(r))
	}
	s.directory.Add(childdata.Field{Key: name, Block: "test", Title: "Probe", Name: name, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: protection,
		ReadBy: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
			return slices.Contains(k.readers, p.UserID), nil
		},
		Read: func(_ context.Context, _ pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
			return childdata.Text(k.of[student]), nil
		},
		Seen: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, purpose string, opened map[string]bool) error {
			k.log = append(k.log, fmt.Sprintf("%s %s %d", p.UserID, purpose, len(opened)))
			return nil
		}})
	return k
}

const (
	open_  = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN
	health = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH
)

// confirmed is a call with a second factor of just now.
func (s *site) confirmed(email string) context.Context { return s.signedIn(email, true) }

// signedIn is a call in a session of its own, with a second factor of just now or of this morning.
func (s *site) signedIn(email string, fresh bool) context.Context {
	s.t.Helper()
	factor := s.clock.Now()
	if !fresh {
		factor = factor.Add(-time.Hour)
	}
	p := s.principal(email)
	s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, p.UserID, s.clock.Now())
	p.SessionID = get[string](s, `INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '15 minutes', sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $2, $2, $3)
		RETURNING session_id::text`, p.UserID, s.clock.Now(), factor)
	return session.WithPrincipal(context.Background(), p)
}

func (s *site) lend(owner, list string, with ...string) error {
	ids := make([]string, len(with))
	for i, w := range with {
		ids[i] = s.user(w)
	}
	_, err := s.lists.ShareChildList(s.as(owner), &corev1.ShareChildListRequest{IdempotencyKey: key(), ListId: list, UserIds: ids})
	return err
}

func (s *site) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// narrowed saves the list with a filter, or without any.
func (s *site) narrowed(owner string, l *corev1.ChildListSummary, field, answer string) *corev1.ChildListSummary {
	s.t.Helper()
	l = s.list(owner, l.Id)
	d := l.Definition
	d.Columns = slices.DeleteFunc(d.Columns, func(c *corev1.ChildListColumn) bool { return c.Key == field })
	if answer != "" {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: field, Filter: []string{answer}})
	}
	_, err := s.lists.SaveChildList(s.as(owner), &corev1.SaveChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: l.RowVersion, Definition: d})
	s.must(err)
	return s.list(owner, l.Id)
}

// seen are the states of the first column for everybody at the school, as somebody sees them who puts the own fields on a list without a filter.
func (s *site) seen(email string, fields []*corev1.ChildListOwnField) (states map[corev1.ChildListCellState]int, table *corev1.ChildListTable) {
	s.t.Helper()
	d := &corev1.ChildListDefinition{Fields: fields, Shows: corev1.ChildListShows_CHILD_LIST_SHOWS_BOTH}
	for _, f := range fields {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: "own." + f.Id})
	}
	out := &sentPieces[corev1.ReadChildListResponse]{ctx: s.as(email)}
	s.must(s.lists.ReadChildList(&corev1.ReadChildListRequest{Definition: d, OpeningId: key()}, out))
	states = map[corev1.ChildListCellState]int{}
	for _, p := range out.got {
		for _, r := range p.Rows {
			states[r.Cells[0].State]++
		}
	}
	return states, out.got[0].Table
}

// The names of the children are those of the list: the care staff read a last name as a letter.
func namesAsOnTheList(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	was := get[string](s, `SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date`, leo, monday)
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, leo, s.class("Basisstufe"))
	s.exec(`DELETE FROM student_guardians WHERE student_id = $1::uuid`, mael)
	list := s.fest(lukas, thirdFourth)
	s.must(s.lend(lukas, list.Id, claudia, hofer))
	s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, leo, was)
	for who, want := range map[string][2]string{claudia: {"Leo K.", "Mael W."}, hofer: {"Leo Keller", "Mael Wyss"}} {
		x := s.request(who, list.Id)
		if !slices.Equal(x.NewChildren, []string{want[0]}) || !slices.Equal(x.WithoutFamily, []string{want[1]}) {
			t.Errorf("%s reads %q and %q", who, x.NewChildren, x.WithoutFamily)
		}
	}
}

// Whoever does not read the field that narrowed the questions learns from nothing whose parents were asked: not from the card, not from the own fields without
// the filter, not from its numbers or from filling in, and not after the filter is gone.
func whoWasAskedStaysHidden(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	k := s.keeps("test.quiet", open_, andrea)
	k.of[leo], k.of[mael] = "ja", "ja"
	s.exec(`DELETE FROM student_guardians WHERE student_id = $1::uuid`, mael)
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE email = $1`, mirjam)
	list := s.narrowed(andrea, s.fest(andrea, ""), "test.quiet", "filled")
	s.must(s.lend(andrea, list.Id, hofer, claudia))
	x := s.mustAsk(andrea, list.Id, day(2026, 9, 30))
	if x.Families == 0 || x.Missing != x.Families || !slices.Equal(x.WithoutFamily, []string{"Mael Wyss"}) || len(x.WithoutAccess) == 0 {
		t.Fatalf("Andrea reads %v", x)
	}
	fields := list.Definition.Fields
	fill := func(who, student string) error {
		_, err := s.lists.FillChildList(s.as(who), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: fields[1].Id, StudentId: student, UnitId: student,
			Value: &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}})
		return err
	}
	s.must(fill(andrea, leo))
	hidden := func(when string) {
		t.Helper()
		// Karin takes the request back or moves its last day, and reads none of it either: she is the office and does not read the field.
		for _, who := range []string{hofer, claudia, karin} {
			if x := s.request(who, list.Id); x.Families != 0 || x.Missing != 0 || len(x.NewChildren)+len(x.WithoutAccess)+len(x.WithoutFamily) != 0 {
				t.Errorf("%s: %s reads %v", when, who, x)
			}
			states, table := s.seen(who, []*corev1.ChildListOwnField{fields[1], fields[0]})
			if states[nothing] == 0 || len(states) != 1 || table.Columns[0].State != corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT || len(table.Total.Numbers) != 0 {
				t.Errorf("%s: %s sees the cells %v, the numbers %v", when, who, states, table.Total.Numbers)
			}
			s.want(when+": "+who+" fills in", fill(who, leo), codes.PermissionDenied, "student")
		}
		_, err := s.announcements.RemindUnread(s.as(karin), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId})
		s.want(when+": Karin reminds", err, codes.FailedPrecondition, "all_answered")
	}
	hidden("narrowed")
	// Without the filter the list has everybody; who was asked stays hidden from them, and Andrea still reads all.
	s.narrowed(andrea, list, "test.quiet", "")
	hidden("the filter is gone")
	if states, _ := s.seen(andrea, []*corev1.ChildListOwnField{fields[1]}); states[nothing] != 0 || states[corev1.ChildListCellState_CHILD_LIST_CELL_STATE_VALUE] != 1 {
		t.Errorf("Andrea sees %v", states)
	}
	if now := s.request(andrea, list.Id); now.Families != x.Families {
		t.Errorf("Andrea reads %v", now)
	}
}

// opensQuestions are the calls that name an announcement and know what the questions of a list are; every other one answers as if they were not there. A new call
// is closed until it stands here.
var opensQuestions = map[string]string{
	"GetAnnouncement":      "the title and the text, no child",
	"MarkAnnouncementRead": "whoever is asked has read it",
	"CancelAnnouncement":   "takes them back",
	"RemindUnread":         "by the sight of the list (childlists.Sight)",
	"ChangeListRequest":    "the last day",
	"GetListQuestions":     "her own family",
	"AnswerListQuestions":  "her own family",
}

func questionsAreClosed(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	k := s.keeps("test.sick", health, andrea)
	k.of[leo] = "ja"
	list := s.narrowed(andrea, s.fest(andrea, ""), "test.sick", "filled")
	x, err := s.asks.SendListRequest(s.confirmed(andrea), &commv1.SendListRequestRequest{IdempotencyKey: key(), ListId: list.Id, OpeningId: key(), AnswerUntil: day(2026, 9, 30)})
	s.must(err)
	id, seen := x.Request.AnnouncementId, 0
	for desc, impl := range map[*grpc.ServiceDesc]any{&commv1.AnnouncementService_ServiceDesc: s.announcements, &commv1.ConsentService_ServiceDesc: s.consents,
		&commv1.ListRequestService_ServiceDesc: s.asks, &commv1.ConferenceService_ServiceDesc: s.conferences, &commv1.ConferenceRoundService_ServiceDesc: s.rounds,
		&commv1.ConferenceNoteService_ServiceDesc: s.notes, &commv1.MessageService_ServiceDesc: s.messages, &commv1.PhoneListService_ServiceDesc: s.phones,
		&commv1.ChildCalendarService_ServiceDesc: s.childCalendar, &commv1.CommSettingsService_ServiceDesc: s.settings} {
		for _, m := range desc.Methods {
			for _, who := range []string{andrea, karin, mirjam} {
				names := false
				_, err := m.Handler(impl, s.as(who), func(in any) error {
					r := in.(proto.Message).ProtoReflect()
					f := r.Descriptor().Fields().ByName("announcement_id")
					if f == nil {
						return status.Error(codes.Unimplemented, "")
					}
					names = true
					r.Set(f, protoreflect.ValueOfString(id))
					for name, v := range map[protoreflect.Name]string{"idempotency_key": key(), "student_id": leo} {
						if f := r.Descriptor().Fields().ByName(name); f != nil {
							r.Set(f, protoreflect.ValueOfString(v))
						}
					}
					switch in := in.(type) {
					case *commv1.CountAudienceRequest:
						in.Audience = &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_SCHOOL}
					case *commv1.SaveAnnouncementRequest:
						in.Version = x.Request.Version
						in.Content = &commv1.AnnouncementContent{Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_LETTER, Title: "Brief", Text: "Text", Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_SCHOOL}}
					}
					return nil
				}, nil)
				if !names || opensQuestions[m.MethodName] != "" {
					continue
				}
				seen++
				if st := status.Convert(err); st.Code() != codes.NotFound && (st.Code() != codes.PermissionDenied || who != mirjam) {
					t.Errorf("%s for %s: %v", m.MethodName, who, err)
				}
			}
		}
	}
	if seen < 9*3 {
		t.Errorf("only %d calls name an announcement", seen)
	}
	// A key reads the text like that of every announcement, and neither reminds nor takes back: the questions stay in the browser.
	p := s.principal(andrea)
	p.SessionID, p.APIKeyID = "", key()
	viaKey := session.WithPrincipal(context.Background(), p)
	_, err = s.announcements.GetAnnouncement(viaKey, &commv1.GetAnnouncementRequest{AnnouncementId: id})
	s.must(err)
	_, err = s.announcements.RemindUnread(viaKey, &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
	s.want("reminding with a key", err, codes.PermissionDenied, "browser_only")
	_, err = s.announcements.CancelAnnouncement(viaKey, &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id, Version: x.Request.Version})
	s.want("taking back with a key", err, codes.PermissionDenied, "browser_only")
	// The reminder tells how many have not answered: with the same second factor and the same entry as the card of the list.
	_, err = s.announcements.RemindUnread(s.signedIn(andrea, false), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
	s.want("reminding", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	was := len(k.log)
	out, err := s.announcements.RemindUnread(s.confirmed(andrea), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
	s.must(err)
	if out.Reminded != 1 || len(out.Receipts.GetHouseholds()) != 0 || len(k.log) != was+1 {
		t.Errorf("reminded %v, the log %q", out, k.log[was:])
	}
}

// An own field and the card still tell who passed a filter after it is gone, so they ask for the same second factor and stand in the same log as the field.
func formerFilterIsLogged(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	k := s.keeps("test.sick", health, andrea)
	k.of[leo] = "ja"
	list := s.narrowed(andrea, s.fest(andrea, ""), "test.sick", "filled")
	ctx := s.confirmed(andrea)
	_, err := s.asks.SendListRequest(ctx, &commv1.SendListRequestRequest{IdempotencyKey: key(), ListId: list.Id, OpeningId: key(), AnswerUntil: day(2026, 9, 30)})
	s.must(err)
	_, err = s.lists.FillChildList(s.as(andrea), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: list.Definition.Fields[1].Id, StudentId: leo, UnitId: leo,
		Value: &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}})
	s.must(err)
	s.narrowed(andrea, list, "test.sick", "")
	card := func(ctx context.Context, opening string) error {
		_, err := s.asks.GetListRequest(ctx, &commv1.GetListRequestRequest{ListId: list.Id, OpeningId: opening})
		return err
	}
	read := func(ctx context.Context, opening string) error {
		return s.lists.ReadChildList(&corev1.ReadChildListRequest{ListId: list.Id, OpeningId: opening}, &sentPieces[corev1.ReadChildListResponse]{ctx: ctx})
	}
	k.log = nil
	s.want("the card", card(s.signedIn(andrea, false), key()), codes.FailedPrecondition, "STEP_UP_REQUIRED")
	s.want("the list", read(s.signedIn(andrea, false), key()), codes.FailedPrecondition, "STEP_UP_REQUIRED")
	opening := key()
	s.must(card(ctx, opening))
	s.must(read(ctx, opening))
	s.must(read(ctx, key()))
	if who := s.user(andrea); !slices.Equal(k.log, []string{who + " CHILD_LIST 1", who + " CHILD_LIST 1"}) {
		t.Errorf("the log: %q", k.log)
	}
}

// The answer of her own household is not hers to read here, also in the row of a child who is not linked to her.
func ownHousehold(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	list := s.fest(lukas, thirdFourth)
	x := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	s.mustAnswerList(sandra, x.AnnouncementId, "3", true)
	before := s.request(lukas, list.Id)
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01')`, s.user(lukas))
	s.together(sandra, lukas)
	s.exec(`UPDATE child_list_answers SET guardian_id = NULL, household_id = g.household_id, value_sealed = NULL FROM guardians g WHERE g.guardian_id = child_list_answers.guardian_id`)
	s.must(s.lend(lukas, list.Id, hofer))
	cells := func(who string) (out []*corev1.ChildListUnit) {
		got := &sentPieces[corev1.ReadChildListResponse]{ctx: s.as(who)}
		s.must(s.lists.ReadChildList(&corev1.ReadChildListRequest{ListId: list.Id, OpeningId: key()}, got))
		for _, p := range got.got {
			for _, r := range p.Rows {
				if r.StudentId == mael {
					out = r.Cells[0].Units
				}
			}
		}
		return out
	}
	states := map[string]corev1.ChildListCellState{}
	home := get[string](s, `SELECT household_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(lukas))
	for _, who := range []string{lukas, hofer} {
		units := cells(who)
		if len(units) != 2 {
			t.Fatalf("%s reads %v", who, units)
		}
		for _, u := range units {
			if u.Id == home {
				states[who] = u.State
			}
		}
	}
	if states[lukas] != corev1.ChildListCellState_CHILD_LIST_CELL_STATE_NO_RIGHT || states[hofer] != corev1.ChildListCellState_CHILD_LIST_CELL_STATE_EMPTY {
		t.Errorf("the answer of the household: %v", states)
	}
	if now := s.request(lukas, list.Id); now.Families != before.Families-1 || now.Missing != before.Missing {
		t.Errorf("he reads %v, before %v", now, before)
	}
	_, err := s.lists.FillChildList(s.as(lukas), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: list.Definition.Fields[0].Id, StudentId: mael, UnitId: home,
		Value: childdata.Text("9")})
	s.want("he fills it in", err, codes.PermissionDenied, "student")
}

// A list that is deleted after the last day of its questions tells nobody: there is nothing to answer any more. The same holds for taking them back.
func oldListGoesQuietly(t *testing.T) {
	const asks = "Die Schule bittet um deine Antwort: «Schulfest», bis 30.09.2026."
	s := newSite(t)
	list, other := s.fest(lukas, thirdFourth), s.fest(lukas, thirdFourth)
	x, y := s.mustAsk(lukas, list.Id, day(2026, 9, 30)), s.mustAsk(lukas, other.Id, day(2026, 9, 30))
	s.wantHeard(mirjam, asks, asks)
	s.clock.Set(time.Date(2026, time.October, 1, 9, 0, 0, 0, clock.Zurich))
	d := s.list(lukas, list.Id)
	_, err := s.lists.DeleteChildList(s.as(lukas), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: d.Id, RowVersion: d.RowVersion})
	s.must(err)
	_, err = s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: y.AnnouncementId, Version: y.Version})
	s.must(err)
	s.wantHeard(mirjam, asks, asks)
	if n := get[int](s, `SELECT count(*) FROM announcements WHERE announcement_id = ANY($1::uuid[]) AND state = 'CANCELLED'`, []string{x.AnnouncementId, y.AnnouncementId}); n != 2 {
		t.Errorf("%d of 2 are closed", n)
	}
}

// Whoever has a child of her own on the list learns nothing about that family's answer: it is in no number, and a reminder counts the others.
func ownChildInTheNumbers(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	list := s.fest(lukas, thirdFourth)
	x := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g`, mael, s.user(lukas))
	before := s.request(lukas, list.Id)
	if before.Families >= x.Families || before.Missing != before.Families {
		t.Errorf("with his own child: %v, before: %v", before, x)
	}
	s.mustAnswerList(sandra, x.AnnouncementId, "3", true)
	if now := s.request(lukas, list.Id); now.Missing != before.Missing || now.Families != before.Families {
		t.Errorf("after her answer: %v", now)
	}
	out, err := s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId})
	s.must(err)
	if out.Reminded != before.Missing {
		t.Errorf("reminded %d of %d", out.Reminded, before.Missing)
	}
}

// A field of the health tier that narrows the list is opened to say whom the questions reach, so its log knows of it.
func openingIsLogged(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	k := s.keeps("test.sick", health, andrea)
	k.of[leo] = "ja"
	list := s.narrowed(andrea, s.fest(andrea, ""), "test.sick", "filled")
	ctx := s.confirmed(andrea)
	who := s.user(andrea)
	was := 0
	logged := func(what string, want int) {
		t.Helper()
		if fresh := k.log[was:]; len(fresh) != want || slices.ContainsFunc(fresh, func(l string) bool { return l != who+" CHILD_LIST 1" }) {
			t.Errorf("%s: %q", what, fresh)
		}
		was = len(k.log)
	}
	_, err := s.asks.GetListRequest(ctx, &commv1.GetListRequestRequest{ListId: list.Id})
	s.want("without an opening", err, codes.InvalidArgument, "opening_id")
	opening := key()
	for range 2 { // the page asks again with every change
		_, err = s.asks.GetListRequest(ctx, &commv1.GetListRequestRequest{ListId: list.Id, OpeningId: opening})
		s.must(err)
	}
	logged("looking twice", 1)
	send := func(id string) error {
		_, err := s.asks.SendListRequest(ctx, &commv1.SendListRequestRequest{IdempotencyKey: key(), ListId: list.Id, OpeningId: id, AnswerUntil: day(2026, 9, 30)})
		return err
	}
	s.must(send(opening))
	logged("sending from the page", 0)
	// A refusal tells something too, and the log stays although the command is taken back.
	s.want("again", send(key()), codes.FailedPrecondition, "asked")
	logged("a refused call", 1)
	_, err = s.asks.ExtendListRequest(ctx, &commv1.ExtendListRequestRequest{IdempotencyKey: key(), ListId: list.Id, OpeningId: key()})
	s.want("nobody is new", err, codes.FailedPrecondition, "empty")
	logged("a refused extension", 1)
}

// An answer that does not open is not a missing one: the family and the team read so, and nobody writes over it.
func brokenAnswerStays(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	list := s.fest(lukas, thirdFourth)
	id := s.mustAsk(lukas, list.Id, day(2026, 9, 30)).AnnouncementId
	s.mustAnswerList(mirjam, id, "4", true)
	s.exec(`UPDATE child_list_answers SET value_sealed = '\x000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c' WHERE student_id = $1::uuid`, leo)
	field := list.Definition.Fields[1].Id
	if q, _ := s.askedOn(mirjam, id); q.Questions[0].Unreadable || !q.Questions[1].Unreadable || !q.Questions[1].Answered {
		t.Errorf("she reads %v", q.Questions)
	}
	_, err := s.asks.AnswerListQuestions(s.as(mirjam), &commv1.AnswerListQuestionsRequest{IdempotencyKey: key(), AnnouncementId: id,
		Answers: []*commv1.ListAnswer{{FieldId: field, UnitId: leo, Value: &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: false}}}}})
	s.want("the family", err, codes.FailedPrecondition, "unreadable")
	for what, v := range map[string]*corev1.ChildValue{"another answer": {Value: &corev1.ChildValue_YesNo{YesNo: false}}, "none": nil} {
		_, err := s.lists.FillChildList(s.as(lukas), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: field, StudentId: leo, UnitId: leo, Value: v})
		s.want("the team, "+what, err, codes.FailedPrecondition, "unreadable")
	}
	if n := get[int](s, `SELECT count(*) FROM child_list_answers WHERE student_id = $1::uuid AND octet_length(value_sealed) = 29`, leo); n != 1 {
		t.Error("the answer is gone")
	}
}

// Whoever has the list keeps its request, also when the office asked again: the last day, the reminder, an answer after it, the hint, and taking it back. Once she has
// left the team the office gets the hint.
func ownerKeepsTheRequest(t *testing.T) {
	s := newSite(t)
	list := s.fest(lukas, thirdFourth)
	s.together(sandra, reto)
	first := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	cancel := func(x *commv1.ListRequest) error {
		_, err := s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId, Version: x.Version})
		return err
	}
	s.must(cancel(first))
	x := s.mustAsk(andrea, list.Id, day(2026, 9, 30))
	if _, err := s.asks.ChangeListRequest(s.as(lukas), &commv1.ChangeListRequestRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId, Version: x.Version, AnswerUntil: day(2026, 10, 2), HintDays: 3}); err != nil {
		t.Errorf("he moves the last day: %v", err)
	}
	if _, err := s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId}); err != nil {
		t.Errorf("he reminds: %v", err)
	}
	hints := func(email string) (out []string) {
		for _, n := range s.told(email) {
			if strings.Contains(n, "fehlen noch Antworten") {
				out = append(out, n)
			}
		}
		return out
	}
	at := func(m time.Month, d int) {
		s.clock.Set(time.Date(2026, m, d, 6, 0, 0, 0, clock.Zurich))
		s.run()
		s.run()
	}
	at(time.September, 29)
	if a, b := hints(lukas), hints(andrea); len(a) != 1 || len(b) != 0 {
		t.Errorf("the hint: he %q, Andrea %q", a, b)
	}
	leo := s.student("Leo", "Keller")
	at(time.October, 5)
	if _, err := s.lists.FillChildList(s.as(lukas), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: list.Definition.Fields[1].Id, StudentId: leo, UnitId: leo,
		Value: &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}}); err != nil {
		t.Errorf("he enters an answer after the last day: %v", err)
	}
	all, err := s.announcements.ListAnnouncements(s.as(lukas), &commv1.ListAnnouncementsRequest{View: corev1.Role_ROLE_TEACHER})
	s.must(err)
	if !slices.ContainsFunc(all.Written, func(r *commv1.AnnouncementRow) bool { return r.Id == x.AnnouncementId }) {
		t.Error("the request does not stand among what he manages")
	}
	s.must(cancel(s.request(lukas, list.Id)))

	// He leaves, and the office asks once more.
	s.mustAsk(andrea, list.Id, day(2026, 10, 14))
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE email = $1`, lukas)
	at(time.October, 11)
	if a, b, c := hints(lukas), hints(andrea), hints(karin); len(a) != 1 || len(b) != 1 || len(c) != 1 {
		t.Errorf("the hint after he left: he %q, Andrea %q, Karin %q", a, b, c)
	}
}
