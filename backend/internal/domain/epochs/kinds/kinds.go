// Package kinds holds the kinds (*Arten*) of the time grids (slice 2D.11; REQ-CUST-ACAD-039, -007, -036; UJ-17.S70, E45,
// UJ-14.S27, UJ-15.S39; ADR-27, DATA-MODEL §4, offering_types). A grid keeps a list of Arten: a label of the school's own
// choosing, one of the six module kinds (fixed once saved) and an optional colour of the palette. An Art only changes
// how an offering is shown, never a rule. No label of a school is built in: a kind without a stored Art shows its
// built-in label without a colour. An offering names its Art in type_id; without one it takes over the Art of its module
// (modules.type_label) that its grid has for its kind, else it shows the first Art of its kind in its grid (by position), so a
// change of the module or of that list reaches it live without a notice.
package kinds

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the type of the live event of a change of the Arten of a grid (scope school).
const EventType = "schulkern.epochs.v1.OfferingTypesChanged"

// AuditField is the field of the audit row of one Art (action SETTINGS_CHANGED, subject the school, related the grid):
// {"label":…,"kind":…,"colour":n,"own_text":b} before and after; an empty before is an added Art, an empty after a removed one.
const AuditField = "offering_type"

// MaxLabel is the longest label of an Art.
const MaxLabel = 30

// MaxColour is the size of the palette (REQ-CUST-ACAD-036).
const MaxColour = 12

// Querier is what the reads need from the database: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ownText is whether the offerings of the Art t have a text of the student (REQ-CUST-ACAD-086): what the school set, else the default of the
// kind, on for study time.
const ownText = `coalesce(t.own_text, t.kind = 'STUDY_TIME')`

// OwnText is the SQL condition that the offering o of the module m has a text of the student: by the Art it shows (Fill), else by its kind.
const OwnText = `coalesce((SELECT ` + ownText + ` FROM offering_types t WHERE t.grid_id = o.grid_id AND t.kind = ` + modules.LivedKind + `
	ORDER BY ` + shownFirst + ` LIMIT 1), ` + modules.LivedKind + ` = 'STUDY_TIME')`

// shownFirst orders the Arten t of the grid and kind of the offering o by which it shows: the chosen one, the one of its module, the first.
const shownFirst = `coalesce(t.type_id = o.type_id, false) DESC, ` + modules.TakesOver + ` DESC, t.position, t.type_id`

// List reads the stored Arten of a grid by position (an empty gridID lists those of every grid, by grid). With withUses each
// one counts the offerings that name it or take it over from their module (the school admin's list), else uses is 0.
func List(ctx context.Context, db Querier, gridID string, withUses bool) ([]*epochsv1.OfferingType, error) {
	rows, err := db.Query(ctx, `
		SELECT t.type_id::text, t.grid_id::text, coalesce(t.label, ''), t.kind, coalesce(t.colour, 0),
		       CASE WHEN $2 THEN (SELECT count(*) FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		            WHERE o.type_id = t.type_id OR (o.type_id IS NULL AND o.status <> 'CANCELLED' AND o.grid_id = t.grid_id
		              AND `+modules.LivedKind+` = t.kind AND `+modules.TakesOver+`))::integer ELSE 0 END, `+ownText+`
		FROM offering_types t WHERE $1 = '' OR t.grid_id::text = $1
		ORDER BY t.grid_id, t.position, t.type_id`, gridID, withUses)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.OfferingType, error) {
		var t epochsv1.OfferingType
		var kind string
		if err := r.Scan(&t.Id, &t.GridId, &t.Label, &kind, &t.Colour, &t.Uses, &t.OwnText); err != nil {
			return nil, err
		}
		t.Kind = modules.KindOf(kind)
		return &t, nil
	})
}

// Fill sets which grades have priority for its places (REQ-CUST-ACAD-090) and what each offering shows for its Art (type_id, type_label, type_colour): the chosen Art, else the Art
// with its module's label, else the first Art of its module's kind in its grid, else nothing (the built-in label of the kind stands). Its fields' type_id is the
// chosen one only. One read for all the offerings.
func Fill(ctx context.Context, db Querier, offerings ...*epochsv1.Offering) error {
	ids := make([]string, 0, len(offerings))
	byID := make(map[string][]*epochsv1.Offering, len(offerings))
	for _, o := range offerings {
		if o == nil || !isUUID(o.GetId()) {
			continue // a self module "self:…" is no offering
		}
		if _, ok := byID[o.Id]; !ok {
			ids = append(ids, o.Id)
		}
		byID[o.Id] = append(byID[o.Id], o)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, CASE WHEN t.type_id = o.type_id THEN t.type_id::text ELSE '' END, coalesce(t.type_id::text, ''), coalesce(t.label, ''), coalesce(t.colour, 0),
		       coalesce(t.own_text, `+modules.LivedKind+` = 'STUDY_TIME'),
		       CASE WHEN o.max_participants > 0 THEN offering_priority_grades(o.offering_id) ELSE '{}' END, r.priority_grades,
		       o.max_participants > 0 AND o.settled_priority IS NOT NULL
		FROM module_offerings o
		JOIN module_offerings r ON r.offering_id = CASE WHEN o.series_id IS NULL THEN o.offering_id ELSE priority_offering(o.offering_id) END
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN LATERAL (
		    SELECT t.type_id, t.label, t.colour, t.own_text FROM offering_types t
		    WHERE t.grid_id = o.grid_id AND t.kind = `+modules.LivedKind+`
		    ORDER BY `+shownFirst+` LIMIT 1) t ON true
		WHERE o.offering_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s shown, err error) {
		var own *[]int32
		var fixed *bool
		err = r.Scan(&s.offering, &s.chosen, &s.id, &s.label, &s.colour, &s.ownText, &s.priority, &own, &fixed)
		s.fixed, s.rule = fixed != nil && *fixed, epochsv1.PriorityRule_PRIORITY_RULE_SCHOOL
		if own != nil {
			if s.own, s.rule = *own, epochsv1.PriorityRule_PRIORITY_RULE_GRADES; len(s.own) == 0 {
				s.rule = epochsv1.PriorityRule_PRIORITY_RULE_NONE
			}
		}
		return s, err
	})
	if err != nil {
		return err
	}
	for _, s := range got {
		for _, o := range byID[s.offering] {
			o.TypeId, o.TypeLabel, o.TypeColour, o.OwnText = s.id, s.label, s.colour, s.ownText
			o.PriorityGrades, o.PriorityFixed = s.priority, s.fixed
			if o.Fields != nil {
				o.Fields.TypeId = s.chosen
				o.Fields.Priority = &epochsv1.PlacePriority{Rule: s.rule, Grades: s.own}
			}
		}
	}
	return nil
}

// A stored Art may have no label (empty here, NULL in offering_types): it stands for the built-in label of its kind, which
// each reader sees in her own language, so a built-in label is never stored as text.

// shown is what one offering shows for its Art.
type shown struct {
	offering, chosen, id, label string
	colour                      int32
	ownText                     bool
	// The grades with priority, the rule they come from with its own grades, and whether the draw fixed them (REQ-CUST-ACAD-090).
	priority, own []int32
	rule          epochsv1.PriorityRule
	fixed         bool
}

// Check refuses an Art that is not one of the grid for the kind (INVALID_ARGUMENT "type"). An empty typeID is none: then the Art the
// offering takes over from its module, when the grid has it, is held (FOR SHARE), so a removal at the same moment waits and finds it
// in use.
func Check(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, typeID, gridID, moduleID, kind string) error {
	var one int
	if typeID == "" {
		err := db.QueryRow(ctx, `SELECT 1 FROM offering_types t JOIN modules m ON m.module_id = $1::uuid
			WHERE t.grid_id = $2::uuid AND t.kind = $3 AND `+modules.NamesArt+` LIMIT 1 FOR SHARE OF t`, moduleID, gridID, kind).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if !isUUID(typeID) {
		return status.Error(codes.InvalidArgument, "type")
	}
	// The row is locked (FOR KEY SHARE), so a removal that runs at the same time waits for this write and then finds
	// the Art in use.
	err := db.QueryRow(ctx, `SELECT 1 FROM offering_types WHERE type_id = $1::uuid AND grid_id = $2::uuid AND kind = $3 FOR KEY SHARE`,
		typeID, gridID, kind).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.InvalidArgument, "type")
	}
	return err
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !strings.ContainsRune("0123456789abcdefABCDEF", c):
			return false
		}
	}
	return true
}
