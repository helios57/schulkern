// Package yearparts serves schulkern.core.v1.YearPartService: parts of the next school year that the team reads before the year is released (REQ-CUST-GOV-079,
// -080; UJ-07.S37 to S40, E38, E39). The school admin says for each part who has it (the whole team, sites and levels, persons) and by when it is to be
// confirmed; changes are collected and told together, when she sends them; whoever has the part confirms it and can write back.
//
// Who has a part is asked at every read (Readers) and stored nowhere, so whoever joins or leaves the audience or the school is right at once. What a part
// consists of says the package that owns it (Content); that one asks Years here whether a person reads it before the release.
package yearparts

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Part is a part of a school year. The list is closed: a new one is a decision, not a setting.
type Part string

// The parts, as year_parts stores them.
const (
	Dates   Part = "DATES"
	Coaches Part = "COACHES"
	Classes Part = "CLASSES"
	Epochs  Part = "EPOCHS"
)

var wire = map[corev1.YearPart]Part{corev1.YearPart_YEAR_PART_DATES: Dates, corev1.YearPart_YEAR_PART_COACHES: Coaches,
	corev1.YearPart_YEAR_PART_CLASSES: Classes, corev1.YearPart_YEAR_PART_EPOCHS: Epochs}

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// readers is the one rule about who has a part p: whoever is of the staff today and in its audience, while the year is not released. Where somebody works is
// what staff_works says, the same as for the children she reads in the part (WorksOf); whoever works nowhere is in no choice by place. Which dates she reads
// in the part goes by staff_places alone, as on the page of a year that runs (core/dates): without an entry every date. $1 is the instant, $2 the
// roles that can have it (ReadBy).
const readers = `
	SELECT p.academic_year_id, p.part, u.user_id, u.first_name || ' ' || u.last_name AS name, u.last_name, u.first_name, r.bits
	FROM year_parts p CROSS JOIN users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $1) AS bits) r
	WHERE r.bits & $2 <> 0 AND u.status <> 'LOCKED' AND NOT year_released(p.academic_year_id) AND CASE p.audience
		WHEN 'TEAM' THEN true
		WHEN 'PERSONS' THEN EXISTS (SELECT 1 FROM year_part_people x WHERE x.academic_year_id = p.academic_year_id AND x.part = p.part AND x.user_id = u.user_id)
		ELSE u.user_id IN (SELECT w.user_id FROM staff_works(($1::timestamptz AT TIME ZONE 'Europe/Zurich')::date) w JOIN year_part_places x
			ON (w.site_id IS NULL OR x.site_id IS NULL OR w.site_id = x.site_id) AND (w.level_id IS NULL OR x.level_id IS NULL OR w.level_id = x.level_id)
			WHERE x.academic_year_id = p.academic_year_id AND x.part = p.part)
	END`

// Place is a site and a level by their IDs; "" is every one of them.
type Place struct{ Site, Level string }

// Meets reports whether two places have something in common.
func (p Place) Meets(o Place) bool {
	return (p.Site == "" || o.Site == "" || p.Site == o.Site) && (p.Level == "" || o.Level == "" || p.Level == o.Level)
}

// Holds reports whether a child of the site and the level is in the place; one whose site or level is open is only where every one of them is.
func (p Place) Holds(site, level string) bool {
	return (p.Site == "" || p.Site == site) && (p.Level == "" || p.Level == level)
}

// WorksOf says where each of the accounts works (staff_works); nil asks for everybody. Whoever works nowhere is not in it.
func WorksOf(ctx context.Context, db Querier, now time.Time, users []string) (map[string][]Place, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text, coalesce(site_id::text, ''), coalesce(level_id::text, '')
		FROM staff_works(($1::timestamptz AT TIME ZONE 'Europe/Zurich')::date) WHERE $2::uuid[] IS NULL OR user_id = ANY($2) ORDER BY 1, 2, 3`, now, users)
	if err != nil {
		return nil, fmt.Errorf("yearparts: reading where the staff work: %w", err)
	}
	out := map[string][]Place{}
	var id string
	var at Place
	if _, err := pgx.ForEachRow(rows, []any{&id, &at.Site, &at.Level}, func() error { out[id] = append(out[id], at); return nil }); err != nil {
		return nil, fmt.Errorf("yearparts: reading where the staff work: %w", err)
	}
	return out, nil
}

// Within are the places a part of the year in preparation is released for: outside the office nobody reads a child of another one in it. A part for the
// whole team or for persons is for every place.
func Within(ctx context.Context, db Querier, part Part) ([]Place, error) {
	rows, err := db.Query(ctx, `
		SELECT coalesce(x.site_id::text, ''), coalesce(x.level_id::text, '') FROM year_parts p LEFT JOIN year_part_places x
			ON x.academic_year_id = p.academic_year_id AND x.part = p.part AND p.audience = 'PLACES'
		WHERE p.part = $1 AND NOT year_released(p.academic_year_id) AND (p.audience <> 'PLACES' OR x.part IS NOT NULL)`, string(part))
	if err != nil {
		return nil, fmt.Errorf("yearparts: reading for which places a part is: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Place])
}

// ReadBy are the roles that can have a part: for the dates everybody of the staff, for the parts that name children whoever reads the list of a year that runs.
func ReadBy(part Part) authz.Role {
	action := map[Part]authz.Action{Coaches: authz.ActionCoachList, Classes: authz.ActionContactLists}[part]
	if action == "" {
		return authz.StaffRoles
	}
	var out authz.Role
	for role := authz.Role(1); role <= authz.StaffRoles; role <<= 1 {
		if authz.StaffRoles.Has(role) && authz.Allow(authz.Subject{UserID: "-", Roles: role}, action) {
			out |= role
		}
	}
	return out
}

// Reader is somebody who has a part.
type Reader struct {
	UserID, Name string
	// Admin: she is a school admin, who releases the part and owes no confirmation.
	Admin bool
}

// Readers are who has a part of a school year now, by name.
func Readers(ctx context.Context, db Querier, now time.Time, yearID string, part Part) ([]Reader, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text, name, bits & $5 <> 0 FROM (`+readers+`) r WHERE academic_year_id = $3::uuid AND part = $4
		ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", user_id`, now, int32(ReadBy(part)), yearID, string(part), int32(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, fmt.Errorf("yearparts: reading who has a part: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Reader])
}

// holders are the readers and whoever else of the staff had the part when it was last saved or its changes were sent (told_to): only they are told that it is
// taken from them. It gives nobody a right.
func holders(ctx context.Context, db Querier, now time.Time, yearID string, part Part) ([]Reader, error) {
	list, err := Readers(ctx, db, now, yearID, part)
	if err != nil {
		return nil, err
	}
	in := make([]string, 0, len(list))
	for _, r := range list {
		in = append(in, r.UserID)
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, roles_at(u.user_id, u.roles, $3) & $5 <> 0
		FROM year_parts p JOIN users u ON u.user_id = ANY(p.told_to)
		WHERE p.academic_year_id = $1::uuid AND p.part = $2 AND u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, $3) & $4 <> 0 AND u.user_id <> ALL($6::uuid[])
		ORDER BY u.user_id`, yearID, string(part), now, int32(authz.StaffRoles), int32(authz.RoleSchoolAdmin), in)
	if err != nil {
		return nil, fmt.Errorf("yearparts: reading who had a part: %w", err)
	}
	more, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Reader])
	return append(list, more...), err
}

// keepHolders stores who has the part now.
func keepHolders(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part) error {
	list, err := Readers(ctx, tx, now, yearID, part)
	if err != nil {
		return err
	}
	users := make([]string, 0, len(list))
	for _, r := range list {
		users = append(users, r.UserID)
	}
	_, err = tx.Exec(ctx, `UPDATE year_parts SET told_to = $3::uuid[] WHERE academic_year_id = $1::uuid AND part = $2`, yearID, string(part), users)
	return err
}

// Years are the school years in preparation of which a person has a part now. The caller has seen that she asks as one of the staff.
func Years(ctx context.Context, db Querier, now time.Time, part Part, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT academic_year_id::text FROM (`+readers+` AND u.user_id = $3::uuid) r WHERE part = $4`, now, int32(ReadBy(part)), userID, string(part))
	if err != nil {
		return nil, fmt.Errorf("yearparts: reading which years she has: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Entry is one thing of a part that the team sees: a date or a child.
type Entry struct {
	ID string
	// Student is the child the entry is, whose ID is the entry's then; "" for an entry that names no child.
	Student string
	// State is what it says; two that differ (Content.Same) are a change.
	State proto.Message
	// Team are accounts that see it wherever they work.
	Team []string
}

// Content is what a part consists of; the package that owns the part implements it.
type Content interface {
	// Category begins the kinds of the notices about the part and is their topic.
	Category() string
	// Entries are the entries the team sees, in the order of the page, and how many drafts it does not see; finishable of these can be finished together.
	Entries(ctx context.Context, tx pgx.Tx, yearID string) (list []Entry, drafts, finishable int, err error)
	// Sees returns who of the accounts sees which entry: for each entry the accounts.
	Sees(ctx context.Context, tx pgx.Tx, now time.Time, list []Entry, users []string) ([]map[string]bool, error)
	// Same reports whether two states of an entry say the same to the team.
	Same(a, b proto.Message) bool
	// About is an entry in a few words.
	About(state proto.Message) string
	// New is an empty state, and Put shows two of them as a change; nil for none.
	New() proto.Message
	Put(change *corev1.YearPartChange, before, after proto.Message)
	// Finish makes the drafts of the year finished ones and returns how many.
	Finish(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, yearID string) (int32, error)
	// Opened is called when somebody may see the part who could not before: what waited for that is told now.
	Opened(ctx context.Context, tx pgx.Tx, batch *notify.Batch, now time.Time, yearID string) error
}

// Owes is what a reader has not confirmed.
type Owes struct {
	Reader
	// Open: she has never confirmed the part. Changed are the entries she was told of since she did.
	Open    bool
	Changed []string
}

// Missing are the readers who owe a confirmation of a part, whom the release of the year names (it is never held back by them), with what each owes.
func (s *Service) Missing(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part) ([]Owes, error) {
	all, err := s.owes(ctx, tx, now, yearID, part)
	var out []Owes
	for _, o := range all {
		if o.Open || len(o.Changed) > 0 {
			out = append(out, o)
		}
	}
	return out, err
}

// owes are the readers who are to confirm the part: everybody who has it but the school admins.
func (s *Service) owes(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part) ([]Owes, error) {
	list, err := Readers(ctx, tx, now, yearID, part)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text, round FROM year_part_confirmations WHERE academic_year_id = $1::uuid AND part = $2`, yearID, string(part))
	if err != nil {
		return nil, err
	}
	confirmed := map[string]int32{}
	var user string
	var round int32
	if _, err := pgx.ForEachRow(rows, []any{&user, &round}, func() error { confirmed[user] = round; return nil }); err != nil {
		return nil, err
	}
	old, err := s.toldOf(ctx, tx, yearID, part)
	if err != nil {
		return nil, err
	}
	entries, _, _, err := s.content[part].Entries(ctx, tx, yearID)
	if err != nil {
		return nil, err
	}
	var users []string
	for _, r := range list {
		users = append(users, r.UserID)
	}
	sees, err := s.content[part].Sees(ctx, tx, now, entries, users)
	if err != nil {
		return nil, err
	}
	out := make([]Owes, 0, len(list))
	for _, r := range list {
		if r.Admin {
			continue
		}
		o := Owes{Reader: r}
		round, ok := confirmed[r.UserID]
		o.Open = !ok
		for i, e := range entries {
			if t, told := old[e.ID]; ok && told && t.round > round && sees[i][r.UserID] {
				o.Changed = append(o.Changed, e.ID)
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// told is an entry as the team was told of it last.
type told struct {
	id, student string
	state       proto.Message
	round       int32
	team        []string
}

func (s *Service) toldOf(ctx context.Context, tx pgx.Tx, yearID string, part Part) (map[string]told, error) {
	rows, err := tx.Query(ctx, `SELECT entry_id::text, coalesce(student_id::text, ''), state, round, team::text[] FROM year_part_told WHERE academic_year_id = $1::uuid AND part = $2`, yearID, string(part))
	if err != nil {
		return nil, err
	}
	out := map[string]told{}
	var t told
	var state []byte
	_, err = pgx.ForEachRow(rows, []any{&t.id, &t.student, &state, &t.round, &t.team}, func() error {
		t.state = s.content[part].New()
		out[t.id] = t
		return proto.Unmarshal(state, t.state)
	})
	return out, err
}
