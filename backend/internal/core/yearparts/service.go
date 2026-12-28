package yearparts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/outbox"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change; it goes to the staff alone.
var EventType = string((&corev1.YearPartChanged{}).ProtoReflect().Descriptor().FullName())

// The limits of a request.
const (
	maxPlaces  = 200
	maxPeople  = 500
	maxLines   = 700
	maxLine    = 300
	MaxMessage = 1000
	MaxText    = 1000
)

// Service implements YearPartService.
type Service struct {
	corev1.UnimplementedYearPartServiceServer
	run     command.Runner
	content map[Part]Content
}

// NewService returns the service with the parts that are offered. wake is the job runner's Wake, for the neutral emails of the notices.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func(), content map[Part]Content) *Service {
	return &Service{run: command.Runner{Feature: "yearparts", Pool: pool, Clock: c, Log: log, Wake: wake}, content: content}
}

// year is the school year of a request; released says that it is no preparation.
type year struct {
	schoolyear.Year
	released bool
}

func (s *Service) part(p corev1.YearPart) (Part, error) {
	part := wire[p]
	if s.content[part] == nil {
		return "", command.Invalid("part")
	}
	return part, nil
}

func yearOf(ctx context.Context, tx pgx.Tx, id string) (y year, err error) {
	if !command.IsUUID(id) {
		return y, command.Invalid("year_id")
	}
	var ok bool
	if y.Year, y.released, ok, err = schoolyear.ByID(ctx, tx, id); err == nil && !ok {
		err = command.Missing("year")
	}
	return y, err
}

// change runs a command. The row of the settings is locked first, as the dates do: the entries stay as they were read.
func (s *Service) change(ctx context.Context, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time, p session.Principal) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
			return err
		}
		return do(tx, now, p)
	})
}

// kept is a part as it is stored.
type kept struct {
	audience string
	deadline *time.Time
	round    int32
	version  int64
	places   []*corev1.SchoolPlace
	people   []string
}

func (k kept) day() string {
	if k.deadline == nil {
		return ""
	}
	return k.deadline.Format("02.01.2006")
}

// keptOf reads a part; nil while it is not released to anybody. Of the chosen people only those are there who can be chosen today: whoever has left is no
// choice any more, and the form that opens with them is saved without her.
func keptOf(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part) (*kept, error) {
	rows, err := tx.Query(ctx, `
		SELECT audience, deadline, round, row_version,
		       ARRAY(SELECT concat(site_id, '/', level_id) FROM year_part_places x WHERE x.academic_year_id = p.academic_year_id AND x.part = p.part ORDER BY 1),
		       ARRAY(SELECT u.user_id::text FROM year_part_people x JOIN users u USING (user_id) WHERE x.academic_year_id = p.academic_year_id AND x.part = p.part
		       	AND u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, $3) & $4 <> 0 ORDER BY 1)
		FROM year_parts p WHERE academic_year_id = $1::uuid AND part = $2`, yearID, string(part), now, int32(ReadBy(part)))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*kept, error) {
		k, places := &kept{}, []string{}
		err := r.Scan(&k.audience, &k.deadline, &k.round, &k.version, &places, &k.people)
		for _, x := range places {
			site, level, _ := strings.Cut(x, "/")
			k.places = append(k.places, &corev1.SchoolPlace{SiteId: site, LevelId: level})
		}
		return k, err
	})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// change1 is an entry that is another one than the team was told last.
type change1 struct {
	id            string
	before, after *Entry
}

// state names a change: what it was and what it is.
func (c change1) state() string {
	h := sha256.New()
	h.Write([]byte(c.id))
	for _, e := range []*Entry{c.before, c.after} {
		h.Write([]byte{0})
		if e != nil {
			b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(e.State)
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// changes are what the team has not been told of, in the order of the entries, those that are gone at the end. An entry that is again as it was is none.
func (s *Service) changes(ctx context.Context, tx pgx.Tx, yearID string, part Part, list []Entry) ([]change1, error) {
	old, err := s.toldOf(ctx, tx, yearID, part)
	if err != nil {
		return nil, err
	}
	var out []change1
	for i := range list {
		e := list[i]
		t, ok := old[e.ID]
		delete(old, e.ID)
		switch {
		case !ok:
			out = append(out, change1{id: e.ID, after: &e})
		case !s.content[part].Same(t.state, e.State):
			out = append(out, change1{id: e.ID, before: &Entry{ID: e.ID, Student: e.Student, State: t.state, Team: e.Team}, after: &e})
		}
	}
	gone := make([]string, 0, len(old))
	for id := range old {
		gone = append(gone, id)
	}
	slices.Sort(gone)
	for _, id := range gone {
		out = append(out, change1{id: id, before: &Entry{ID: id, Student: old[id].student, State: old[id].state, Team: old[id].team}})
	}
	return out, nil
}

// GetYearPart reads a part.
func (s *Service) GetYearPart(ctx context.Context, req *corev1.GetYearPartRequest) (*corev1.GetYearPartResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	p = p.InView(req.GetView())
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	out := &corev1.GetYearPartResponse{}
	return out, s.run.Read(ctx, "reading a part of a school year", func(tx pgx.Tx, now time.Time) error {
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			y, err := yearOf(ctx, tx, req.GetYearId())
			if err == nil {
				out.Kept, err = s.keep(ctx, tx, now, y, part)
			}
			return err
		}
		y, mine, err := s.mine(ctx, tx, now, p, req.GetYearId(), part)
		if err != nil || mine == nil {
			return err
		}
		k, err := keptOf(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		out.Mine = &corev1.MyYearPart{Round: k.round, Open: mine.Open, ChangedIds: mine.Changed}
		if k.deadline != nil {
			out.Mine.Deadline = command.WireDay(*k.deadline)
		}
		out.Mine.Feedback, err = feedbackOf(ctx, tx, y.ID, part, p.UserID)
		return err
	})
}

// mine is the year and what the caller owes of its part. Whoever does not have the part learns nothing of the year, but the office, which prepares it; what
// she owes is nil then, and for a school admin.
func (s *Service) mine(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, yearID string, part Part) (year, *Owes, error) {
	if !command.IsUUID(yearID) {
		return year{}, nil, command.Invalid("year_id")
	}
	has := false
	if p.Roles.Staff() {
		list, err := Years(ctx, tx, now, part, p.UserID)
		if err != nil {
			return year{}, nil, err
		}
		has = slices.Contains(list, strings.ToLower(yearID))
	}
	if !has && p.Roles&authz.Office == 0 {
		return year{}, nil, command.Missing("year")
	}
	y, err := yearOf(ctx, tx, yearID)
	if err != nil || !has {
		return y, nil, err
	}
	all, err := s.owes(ctx, tx, now, y.ID, part)
	if err != nil {
		return y, nil, err
	}
	if i := slices.IndexFunc(all, func(o Owes) bool { return o.UserID == p.UserID }); i >= 0 {
		return y, &all[i], nil
	}
	return y, nil, nil
}

func (s *Service) keep(ctx context.Context, tx pgx.Tx, now time.Time, y year, part Part) (*corev1.KeptYearPart, error) {
	k, err := keptOf(ctx, tx, now, y.ID, part)
	if err != nil {
		return nil, err
	}
	list, drafts, finishable, err := s.content[part].Entries(ctx, tx, y.ID)
	if err != nil {
		return nil, err
	}
	out := &corev1.KeptYearPart{Drafts: int32(drafts), Finishable: int32(finishable)}
	may, err := accounts(ctx, tx, now, ReadBy(part))
	if err != nil {
		return nil, err
	}
	works, err := WorksOf(ctx, tx, now, may)
	if err != nil {
		return nil, err
	}
	for _, id := range may {
		x := &corev1.YearPartCandidate{UserId: id}
		for _, at := range works[id] {
			x.Places = append(x.Places, &corev1.SchoolPlace{SiteId: at.Site, LevelId: at.Level})
		}
		out.Eligible = append(out.Eligible, x)
	}
	if k == nil {
		return out, nil
	}
	out.Released, out.RowVersion, out.Places, out.UserIds = true, k.version, k.places, k.people
	out.Audience = corev1.YearPartAudience(corev1.YearPartAudience_value["YEAR_PART_AUDIENCE_"+k.audience])
	if k.deadline != nil {
		out.Deadline = command.WireDay(*k.deadline)
	}
	if !y.released {
		changes, err := s.changes(ctx, tx, y.ID, part, list)
		if err != nil {
			return nil, err
		}
		for _, c := range changes {
			x := &corev1.YearPartChange{EntryId: c.id, State: c.state()}
			s.content[part].Put(x, stateOf(c.before), stateOf(c.after))
			out.Changes = append(out.Changes, x)
		}
	}
	owes, err := s.owes(ctx, tx, now, y.ID, part)
	if err != nil {
		return nil, err
	}
	for _, o := range owes {
		out.Readers = append(out.Readers, &corev1.YearPartReader{UserId: o.UserID, Name: o.Name, Open: o.Open, Changed: int32(len(o.Changed))})
	}
	out.Feedback, err = feedbackOf(ctx, tx, y.ID, part, "")
	return out, err
}

func stateOf(e *Entry) proto.Message {
	if e == nil {
		return nil
	}
	return e.State
}

// feedbackOf is what came back about a part: all of it for a school admin, else that of one account.
func feedbackOf(ctx context.Context, tx pgx.Tx, yearID string, part Part, userID string) ([]*corev1.YearPartFeedback, error) {
	rows, err := tx.Query(ctx, `
		SELECT f.feedback_id::text, coalesce(f.entry_id::text, ''), f.about, u.first_name || ' ' || u.last_name, f.written_at, f.text, f.settled
		FROM year_part_feedback f JOIN users u USING (user_id) WHERE f.academic_year_id = $1::uuid AND f.part = $2 AND ($3 = '' OR f.user_id = NULLIF($3, '')::uuid)
		ORDER BY $3 = '' AND f.settled, f.written_at DESC, f.feedback_id DESC`, yearID, string(part), userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.YearPartFeedback, error) {
		x, at := &corev1.YearPartFeedback{}, time.Time{}
		err := r.Scan(&x.Id, &x.EntryId, &x.About, &x.Name, &at, &x.Text, &x.Settled)
		x.WrittenAt = timestamppb.New(at)
		return x, err
	})
}

// open is a year whose part a school admin may change.
func (s *Service) open(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part, version int64) (year, *kept, error) {
	y, err := yearOf(ctx, tx, yearID)
	if err != nil {
		return y, nil, err
	}
	if y.released {
		return y, nil, command.Refused("year_released")
	}
	k, err := keptOf(ctx, tx, now, y.ID, part)
	if err == nil && (k == nil && version != 0 || k != nil && k.version != version) {
		err = command.Stale()
	}
	return y, k, err
}

// asked is the audience of a request, checked.
func asked(req *corev1.SaveYearPartRequest, today time.Time, old *kept) (k kept, err error) {
	k.audience = strings.TrimPrefix(req.GetAudience().String(), "YEAR_PART_AUDIENCE_")
	switch req.GetAudience() {
	case corev1.YearPartAudience_YEAR_PART_AUDIENCE_TEAM:
	case corev1.YearPartAudience_YEAR_PART_AUDIENCE_PLACES:
		for _, x := range req.GetPlaces() {
			if x.GetSiteId() == "" && x.GetLevelId() == "" || x.GetSiteId() != "" && !command.IsUUID(x.GetSiteId()) || x.GetLevelId() != "" && !command.IsUUID(x.GetLevelId()) {
				return k, command.Invalid("audience")
			}
			p := &corev1.SchoolPlace{SiteId: strings.ToLower(x.GetSiteId()), LevelId: strings.ToLower(x.GetLevelId())}
			if !slices.ContainsFunc(k.places, func(o *corev1.SchoolPlace) bool { return proto.Equal(o, p) }) {
				k.places = append(k.places, p)
			}
		}
		if len(k.places) == 0 || len(k.places) > maxPlaces {
			return k, command.Invalid("audience")
		}
	case corev1.YearPartAudience_YEAR_PART_AUDIENCE_PERSONS:
		for _, id := range req.GetUserIds() {
			if !command.IsUUID(id) {
				return k, command.Invalid("audience")
			}
			if id = strings.ToLower(id); !slices.Contains(k.people, id) {
				k.people = append(k.people, id)
			}
		}
		if len(k.people) == 0 || len(k.people) > maxPeople {
			return k, command.Invalid("audience")
		}
	default:
		return k, command.Invalid("audience")
	}
	if req.GetDeadline() != (*commonv1.LocalDate)(nil) {
		day, ok := command.Day(req.GetDeadline())
		if !ok || day.Before(today) && (old == nil || old.deadline == nil || !old.deadline.Equal(day)) {
			return k, command.Invalid("deadline")
		}
		k.deadline = &day
	}
	return k, nil
}

func sameDay(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// SaveYearPart releases a part or changes for whom it is.
func (s *Service) SaveYearPart(ctx context.Context, req *corev1.SaveYearPartRequest) (*corev1.SaveYearPartResponse, error) {
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveYearPartResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveYearPart", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, old, err := s.open(ctx, tx, now, req.GetYearId(), part, req.GetRowVersion())
		if err != nil {
			return err
		}
		k, err := asked(req, command.Today(now), old)
		if err != nil {
			return err
		}
		if req.GetFinishDrafts() {
			if out.Finished, err = s.content[part].Finish(ctx, tx, p, now, y.ID); err != nil {
				return err
			}
		}
		had, err := holders(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if err := s.write(ctx, tx, now, y.ID, part, old, &k); err != nil {
			return err
		}
		has, err := Readers(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, part, summary(y, old), summary(y, &k)); err != nil {
			return err
		}
		t := s.teller(p.UserID, now, y, part)
		fresh, still, gone := split(had, has)
		if err := t.tell(ctx, tx, KindOpen, notice{deadline: k.day()}, fresh); err != nil {
			return err
		}
		if err := t.tell(ctx, tx, KindWithdrawn, notice{}, gone); err != nil {
			return err
		}
		if old != nil && !sameDay(old.deadline, k.deadline) && k.deadline != nil {
			owes, err := s.Missing(ctx, tx, now, y.ID, part)
			if err != nil {
				return err
			}
			if err := t.tell(ctx, tx, KindDeadline, notice{deadline: k.day()}, slices.DeleteFunc(ids(owes), func(id string) bool { return !slices.Contains(still, id) })); err != nil {
				return err
			}
		}
		if err := s.content[part].Opened(ctx, tx, t.batch, now, y.ID); err != nil {
			return err
		}
		if err := t.batch.Close(ctx, tx); err != nil {
			return err
		}
		out.Told = t.told
		return changed(ctx, tx, now)
	})
}

// write stores the part; of the chosen people those who can be chosen today, and k names them then. Its first release takes the entries as what the team is told of.
func (s *Service) write(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part, old, k *kept) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO year_parts AS p (academic_year_id, part, audience, deadline) VALUES ($1::uuid, $2, $3, $4::date)
		ON CONFLICT (academic_year_id, part) DO UPDATE SET audience = excluded.audience, deadline = excluded.deadline, row_version = p.row_version + 1,
			reminded = p.reminded AND p.deadline IS NOT DISTINCT FROM excluded.deadline`, yearID, string(part), k.audience, k.deadline); err != nil {
		return err
	}
	for _, sql := range []string{`DELETE FROM year_part_places WHERE academic_year_id = $1::uuid AND part = $2`, `DELETE FROM year_part_people WHERE academic_year_id = $1::uuid AND part = $2`} {
		if _, err := tx.Exec(ctx, sql, yearID, string(part)); err != nil {
			return err
		}
	}
	sites, levels := []string{}, []string{}
	for _, x := range k.places {
		sites, levels = append(sites, x.SiteId), append(levels, x.LevelId)
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO year_part_places (academic_year_id, part, site_id, level_id)
		SELECT $1::uuid, $2, s.site_id, l.level_id FROM unnest($3::text[], $4::text[]) AS x (site, level)
		LEFT JOIN sites s ON s.site_id = NULLIF(x.site, '')::uuid LEFT JOIN school_levels l ON l.level_id = NULLIF(x.level, '')::uuid
		WHERE (x.site = '' OR s.site_id IS NOT NULL) AND (x.level = '' OR l.level_id IS NOT NULL)`, yearID, string(part), sites, levels)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(k.places) {
		return command.Stale()
	}
	chosen := len(k.people)
	rows, err := tx.Query(ctx, `
		INSERT INTO year_part_people (academic_year_id, part, user_id)
		SELECT $1::uuid, $2, user_id FROM users WHERE user_id = ANY($3::uuid[]) AND status <> 'LOCKED' AND roles_at(user_id, roles, $4) & $5 <> 0 RETURNING user_id::text`,
		yearID, string(part), append([]string{}, k.people...), now, int32(ReadBy(part)))
	if err != nil {
		return err
	}
	if k.people, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return err
	}
	if chosen > 0 && len(k.people) == 0 {
		return command.Stale() // everybody she chose has left since
	}
	if old == nil {
		list, _, _, err := s.content[part].Entries(ctx, tx, yearID)
		if err != nil {
			return err
		}
		if err := keepTold(ctx, tx, yearID, part, 1, list); err != nil {
			return err
		}
	}
	if err := keepHolders(ctx, tx, now, yearID, part); err != nil {
		return err
	}
	return remindAt(ctx, tx, now, yearID, part, k.deadline)
}

// Release gives a part to the whole team for the first time, for the demo data: nobody is told.
func Release(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part, content Content, deadline time.Time) error {
	return (&Service{content: map[Part]Content{part: content}}).write(ctx, tx, now, yearID, part, nil, &kept{audience: "TEAM", deadline: &deadline})
}

// keepTold stores the entries as the team is told of them now.
func keepTold(ctx context.Context, tx pgx.Tx, yearID string, part Part, round int32, list []Entry) error {
	entries, students, states := []string{}, []string{}, [][]byte{}
	for _, e := range list {
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(e.State)
		if err != nil {
			return err
		}
		entries, students, states = append(entries, e.ID), append(students, e.Student), append(states, b)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO year_part_told (academic_year_id, part, entry_id, student_id, state, round)
		SELECT $1::uuid, $2, x.id, NULLIF(x.student, '')::uuid, x.state, $3 FROM unnest($4::uuid[], $5::text[], $6::bytea[]) AS x (id, student, state)
		ON CONFLICT (academic_year_id, part, entry_id) DO UPDATE SET state = excluded.state, round = excluded.round`, yearID, string(part), round, entries, students, states)
	return err
}

// WithdrawYearPart takes a part back.
func (s *Service) WithdrawYearPart(ctx context.Context, req *corev1.WithdrawYearPartRequest) (*corev1.WithdrawYearPartResponse, error) {
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	out := &corev1.WithdrawYearPartResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "WithdrawYearPart", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, old, err := s.open(ctx, tx, now, req.GetYearId(), part, req.GetRowVersion())
		if err != nil {
			return err
		}
		if old == nil {
			return command.Stale()
		}
		had, err := holders(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM year_parts WHERE academic_year_id = $1::uuid AND part = $2`, y.ID, string(part)); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, part, summary(y, old), ""); err != nil {
			return err
		}
		out.Told, err = s.taken(ctx, tx, now, p.UserID, y, part, had)
		return err
	})
}

// taken tells whoever had a part that she has it no more, and the open pages of the staff that something changed; it returns how many were told.
func (s *Service) taken(ctx context.Context, tx pgx.Tx, now time.Time, actorID string, y year, part Part, had []Reader) (int32, error) {
	t := s.teller(actorID, now, y, part)
	_, _, gone := split(had, nil)
	if err := t.tell(ctx, tx, KindWithdrawn, notice{}, gone); err != nil {
		return 0, err
	}
	if err := t.batch.Close(ctx, tx); err != nil {
		return 0, err
	}
	return t.told, changed(ctx, tx, now)
}

// YearLeaves is schoolyear.Leaving: a school year in preparation is removed, and its released parts go with it as if each were taken back.
func (s *Service) YearLeaves(ctx context.Context, tx pgx.Tx, now time.Time, actorID, yearID string) error {
	y, err := yearOf(ctx, tx, yearID)
	if err != nil {
		return err
	}
	for _, part := range slices.Sorted(maps.Keys(s.content)) {
		k, err := keptOf(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if k == nil {
			continue
		}
		had, err := holders(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if _, err := s.taken(ctx, tx, now, actorID, y, part, had); err != nil {
			return err
		}
	}
	return nil
}

// SendYearPartNews tells the readers what changed.
func (s *Service) SendYearPartNews(ctx context.Context, req *corev1.SendYearPartNewsRequest) (*corev1.SendYearPartNewsResponse, error) {
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	message, err := command.Text("message", req.GetMessage(), MaxMessage)
	if err != nil {
		return nil, err
	}
	if len(req.GetLines()) > maxLines {
		return nil, command.Invalid("lines")
	}
	texts := map[string]string{}
	for _, l := range req.GetLines() {
		text, err := command.Name("lines", l.GetText(), maxLine)
		if err != nil {
			return nil, err
		}
		texts[l.GetState()] = strings.Join(strings.Fields(text), " ")
	}
	out := &corev1.SendYearPartNewsResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SendYearPartNews", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, err := yearOf(ctx, tx, req.GetYearId())
		if err != nil {
			return err
		}
		if y.released {
			return command.Refused("year_released")
		}
		k, err := keptOf(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		if k == nil {
			return command.Stale()
		}
		list, _, _, err := s.content[part].Entries(ctx, tx, y.ID)
		if err != nil {
			return err
		}
		changes, err := s.changes(ctx, tx, y.ID, part, list)
		if err != nil {
			return err
		}
		// What is kept from her is in no line of hers: it waits for a school admin who reads it.
		kept := people.KeptBack(ctx)
		changes = slices.DeleteFunc(changes, func(c change1) bool { return slices.Contains(kept, c.id) })
		if len(changes) == 0 && len(texts) == 0 {
			return command.Refused("nothing_changed")
		}
		if len(changes) != len(texts) || slices.ContainsFunc(changes, func(c change1) bool { return texts[c.state()] == "" }) {
			return command.Stale()
		}
		if err := s.send(ctx, tx, now, p, y, part, message, changes, texts, out); err != nil {
			return err
		}
		fresh := make([]Entry, 0, len(changes))
		gone := []string{}
		for _, c := range changes {
			if c.after != nil {
				fresh = append(fresh, *c.after)
			} else {
				gone = append(gone, c.id)
			}
		}
		if err := keepTold(ctx, tx, y.ID, part, k.round+1, fresh); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM year_part_told WHERE academic_year_id = $1::uuid AND part = $2 AND entry_id = ANY($3::uuid[])`, y.ID, string(part), gone); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE year_parts SET round = round + 1 WHERE academic_year_id = $1::uuid AND part = $2`, y.ID, string(part)); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// send tells each reader the lines about the entries she sees, or saw, and whoever had the part and has it no more, for example because a child she worked
// for has another coach, that it is taken from her. A school admin is told too (but not the one who sends it): she plans with the dates.
func (s *Service) send(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, part Part, message string, changes []change1, texts map[string]string,
	out *corev1.SendYearPartNewsResponse) error {
	had, err := holders(ctx, tx, now, y.ID, part)
	if err != nil {
		return err
	}
	has, err := Readers(ctx, tx, now, y.ID, part)
	if err != nil {
		return err
	}
	users := make([]string, 0, len(has))
	for _, r := range has {
		users = append(users, r.UserID)
	}
	sees, confirms := make([]map[string]bool, len(changes)), map[string]bool{} // confirms: whoever has something to confirm, an entry that is there
	for i := range sees {
		sees[i] = map[string]bool{}
	}
	for n, side := range []func(change1) *Entry{func(c change1) *Entry { return c.before }, func(c change1) *Entry { return c.after }} {
		var list []Entry
		var at []int
		for i, c := range changes {
			if e := side(c); e != nil {
				list, at = append(list, *e), append(at, i)
			}
		}
		of, err := s.content[part].Sees(ctx, tx, now, list, users)
		if err != nil {
			return err
		}
		for j, who := range of {
			for id, ok := range who {
				sees[at[j]][id] = sees[at[j]][id] || ok
				confirms[id] = confirms[id] || ok && n == 1
			}
		}
	}
	// Whoever reads the same lines gets the same notice; only whoever has something to confirm is asked to, never a school admin.
	type news struct{ kind, lines string }
	same, order := map[news][]string{}, []news{}
	for _, r := range has {
		id := r.UserID
		var lines []string
		for i, c := range changes {
			if sees[i][id] {
				lines = append(lines, texts[c.state()])
			}
		}
		if len(lines) == 0 {
			continue
		}
		n := news{KindTold, strings.Join(lines, "\n")}
		if confirms[id] && !r.Admin {
			n.kind = KindNews
		}
		if same[n] == nil {
			order = append(order, n)
		}
		same[n] = append(same[n], id)
	}
	t := s.teller(p.UserID, now, y, part)
	for _, n := range order {
		if err := t.tell(ctx, tx, n.kind, notice{lines: n.lines, message: message}, same[n]); err != nil {
			return err
		}
	}
	_, _, gone := split(had, has)
	if err := t.tell(ctx, tx, KindWithdrawn, notice{}, gone); err != nil {
		return err
	}
	if err := keepHolders(ctx, tx, now, y.ID, part); err != nil {
		return err
	}
	out.Told = t.told
	return t.batch.Close(ctx, tx)
}

// ConfirmYearPart confirms a part as the caller has seen it.
func (s *Service) ConfirmYearPart(ctx context.Context, req *corev1.ConfirmYearPartRequest) (*corev1.ConfirmYearPartResponse, error) {
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	out := &corev1.ConfirmYearPartResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "ConfirmYearPart", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, mine, err := s.mine(ctx, tx, now, p.InView(req.GetView()), req.GetYearId(), part)
		if err != nil || mine == nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO year_part_confirmations AS c (academic_year_id, part, user_id, round)
			SELECT academic_year_id, part, $3::uuid, least(round, greatest($4::int, 0)) FROM year_parts WHERE academic_year_id = $1::uuid AND part = $2
			ON CONFLICT (academic_year_id, part, user_id) DO UPDATE SET round = greatest(c.round, excluded.round)`, y.ID, string(part), p.UserID, req.GetRound()); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// AddYearPartFeedback writes back about a part. Nothing of it is in the stored answer or the event.
func (s *Service) AddYearPartFeedback(ctx context.Context, req *corev1.AddYearPartFeedbackRequest) (*corev1.AddYearPartFeedbackResponse, error) {
	part, err := s.part(req.GetPart())
	if err != nil {
		return nil, err
	}
	text, err := command.Name("text", req.GetText(), MaxText)
	if err != nil {
		return nil, err
	}
	out := &corev1.AddYearPartFeedbackResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "AddYearPartFeedback", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, mine, err := s.mine(ctx, tx, now, p.InView(req.GetView()), req.GetYearId(), part)
		if err != nil {
			return err
		}
		if mine == nil {
			return command.Missing("year")
		}
		admins, err := Admins(ctx, tx, now)
		if err != nil {
			return err
		}
		about, student := "", ""
		if req.GetEntryId() != "" {
			list, _, _, err := s.content[part].Entries(ctx, tx, y.ID)
			if err != nil {
				return err
			}
			at := slices.IndexFunc(list, func(e Entry) bool { return strings.EqualFold(e.ID, req.GetEntryId()) })
			if at < 0 {
				return command.Missing("entry")
			}
			sees, err := s.content[part].Sees(ctx, tx, now, list[at:at+1], append([]string{p.UserID}, admins...))
			if err != nil {
				return err
			}
			if !sees[0][p.UserID] {
				return command.Missing("entry")
			}
			about, student = s.content[part].About(list[at].State), list[at].Student
			admins = slices.DeleteFunc(admins, func(id string) bool { return !sees[0][id] })
		}
		if _, err := tx.Exec(ctx, `INSERT INTO year_part_feedback (academic_year_id, part, user_id, entry_id, about, text, written_at, student_id)
			VALUES ($1::uuid, $2, $3::uuid, NULLIF($4, '')::uuid, $5, $6, $7, NULLIF($8, '')::uuid)`, y.ID, string(part), p.UserID, req.GetEntryId(), about, text, now, student); err != nil {
			return err
		}
		t := s.teller(p.UserID, now, y, part)
		if err := t.tell(ctx, tx, KindFeedback, notice{about: about}, admins); err != nil {
			return err
		}
		if err := t.batch.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// SettleYearPartFeedback marks what came back as settled.
func (s *Service) SettleYearPartFeedback(ctx context.Context, req *corev1.SettleYearPartFeedbackRequest) (*corev1.SettleYearPartFeedbackResponse, error) {
	out := &corev1.SettleYearPartFeedbackResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SettleYearPartFeedback", out, func(tx pgx.Tx, now time.Time, _ session.Principal) error {
		if !command.IsUUID(req.GetId()) {
			return command.Missing("feedback")
		}
		tag, err := tx.Exec(ctx, `UPDATE year_part_feedback SET settled = $2 WHERE feedback_id = $1::uuid`, req.GetId(), req.GetSettled())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return command.Missing("feedback")
		}
		return changed(ctx, tx, now)
	})
}

// summary is a part as the audit trail keeps it (audit.YearPartChanged); empty for none.
func summary(y year, k *kept) string {
	if k == nil {
		return ""
	}
	return strings.Join([]string{y.Name, k.audience, strconv.Itoa(len(k.places) + len(k.people)), k.day()}, "|")
}

func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, part Part, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.YearPartChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: string(part), Before: before, After: after})
}

// changed tells the open pages of the staff, and nobody else, that a part is another one: the event names nothing.
func changed(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return ToStaff(ctx, tx, now, EventType)
}

// ToStaff sends an event without content to everybody who is of the staff today, each on her own scope: a family does not even learn that something changed.
func ToStaff(ctx context.Context, tx outbox.Querier, now time.Time, event string) error {
	list, err := accounts(ctx, tx, now, authz.StaffRoles)
	if err != nil {
		return err
	}
	return outbox.AppendToUsers(ctx, tx, now, event, list)
}

// ChildrenChanged tells the open pages of the staff that the preparation changed, when a part that names children is released: the lists show it at once.
func (s *Service) ChildrenChanged(ctx context.Context, tx pgx.Tx, now time.Time, yearID string) error {
	var released bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM year_parts WHERE academic_year_id = $1::uuid AND part = ANY($2::text[]))`, yearID,
		[]string{string(Coaches), string(Classes)}).Scan(&released); err != nil || !released {
		return err
	}
	return changed(ctx, tx, now)
}

// Admins are the school admins of today.
func Admins(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	return accounts(ctx, tx, now, authz.RoleSchoolAdmin)
}

func accounts(ctx context.Context, tx outbox.Querier, now time.Time, roles authz.Role) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $1) & $2 <> 0 AND status <> 'LOCKED' ORDER BY user_id`, now, int32(roles))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
