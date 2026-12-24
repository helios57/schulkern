package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// MaxTypes is the most Arten one save takes (the six kinds with a few labels each).
const MaxTypes = 60

// Service implements the Arten RPCs of CatalogService (the school admin saves and removes, everyone reads).
type Service struct {
	pool  catalog.Conn
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return NewServiceOn(pool, c, log)
}

// NewServiceOn returns the service on a pool or a transaction (catalog.Conn).
func NewServiceOn(db catalog.Conn, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: db, clock: c, log: log}
}

func (s *Service) internal(what string, err error) error {
	if _, ok := status.FromError(err); ok {
		return err
	}
	return dbfail.Internal(s.log, "epochs", what, err)
}

// ListOfferingTypes returns the stored Arten of a grid (of every grid for none), the usage counts for the school admin
// only.
func (s *Service) ListOfferingTypes(ctx context.Context, req *epochsv1.ListOfferingTypesRequest) (*epochsv1.ListOfferingTypesResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if g := req.GetGridId(); g != "" && !isUUID(g) {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	list, err := List(ctx, s.pool, req.GetGridId(), p.Roles.Has(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, s.internal("listing the kinds", err)
	}
	return &epochsv1.ListOfferingTypesResponse{Types: list}, nil
}

// audited is an Art as an audit row shows it.
func audited(t *epochsv1.OfferingType) string {
	b, _ := json.Marshal(struct {
		Label  string `json:"label"`
		Kind   string `json:"kind"`
		Colour int32  `json:"colour"`
		// Whether its offerings have a text of the student (REQ-CUST-ACAD-086).
		OwnText bool `json:"own_text"`
	}{t.Label, modules.Kinds[t.Kind], t.Colour, hasText(t)})
	return string(b)
}

// hasText is whether the offerings of an Art have a text of the student; one that does not say has the default of its kind.
func hasText(t *epochsv1.OfferingType) bool {
	if t.OwnText == nil {
		return t.GetKind() == epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME
	}
	return t.GetOwnText()
}

// command runs do once per idempotency key in one transaction and stores the answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return catalog.Retried(func() error {
		proto.Reset(out)
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
				return err
			}
			var stored []byte
			var owner, storedMethod string
			err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
				Scan(&stored, &owner, &storedMethod)
			if err == nil {
				if owner != p.UserID || storedMethod != method {
					return status.Error(codes.InvalidArgument, "idempotency_key")
				}
				return proto.Unmarshal(stored, out)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := do(tx, now); err != nil {
				return err
			}
			response, err := proto.Marshal(out)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
				VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
			return err
		})
	})
}

// told writes the audit row of one change and the live event of the grid.
func told(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, gridID string, changes []audit.Entry) error {
	if len(changes) == 0 {
		return nil
	}
	for _, e := range changes {
		e.ActorUserID, e.ActorRoles, e.Action, e.SubjectKind, e.SubjectID = p.UserID, p.Roles, audit.SettingsChanged, audit.KindSchool, audit.SchoolID
		e.RelatedID, e.Field = gridID, AuditField
		if err := audit.Append(ctx, tx, now, e); err != nil {
			return err
		}
	}
	// A message of one string always marshals.
	payload, _ := proto.Marshal(&epochsv1.OfferingTypesChanged{GridId: gridID})
	return events.Append(ctx, tx, now, events.New{
		Scopes: []string{events.ScopeSchool}, Type: EventType, EntityID: gridID, RowVersion: now.UnixMicro(), Payload: payload,
	})
}

// sameArt reports whether a stored Art and another form of it are the same: label, colour and the text, all a save can change of a stored
// one; a form that does not name the text leaves it. What a save changes and what a form was opened with are both judged here.
func sameArt(a, b *epochsv1.OfferingType) bool {
	return a.GetLabel() == strings.TrimSpace(b.GetLabel()) && a.GetColour() == b.GetColour() &&
		(b.OwnText == nil || hasText(a) == b.GetOwnText())
}

// movedOn reports whether somebody else changed an Art since the form was opened with it: it is gone, or shows something else
// than then and than this save wants. One without an id is the built-in row of a kind: the kind had no Art of its own.
func movedOn(opened *epochsv1.OfferingType, before, items []*epochsv1.OfferingType) bool {
	if opened.GetId() == "" {
		return slices.ContainsFunc(before, func(t *epochsv1.OfferingType) bool { return t.Kind == opened.GetKind() })
	}
	return !slices.ContainsFunc(before, func(t *epochsv1.OfferingType) bool {
		return t.Id == opened.GetId() && (sameArt(t, opened) ||
			slices.ContainsFunc(items, func(i *epochsv1.OfferingType) bool { return i.GetId() == t.Id && sameArt(t, i) }))
	})
}

// SaveOfferingTypes adds the Arten without an id after the others of the grid and changes label and colour of those
// with one, once per idempotency key: one audit row per change, a live event, no notice.
func (s *Service) SaveOfferingTypes(ctx context.Context, req *epochsv1.SaveOfferingTypesRequest) (*epochsv1.SaveOfferingTypesResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	grid := req.GetGridId()
	if !isUUID(grid) {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	items := req.GetTypes()
	if len(items) > MaxTypes {
		return nil, status.Error(codes.InvalidArgument, "types")
	}
	seen := map[string]bool{}
	for _, t := range items {
		label := strings.TrimSpace(t.GetLabel())
		n := utf8.RuneCountInString(label)
		switch {
		case n > MaxLabel:
			return nil, status.Error(codes.InvalidArgument, "label")
		case t.GetColour() < 0 || t.GetColour() > MaxColour:
			return nil, status.Error(codes.InvalidArgument, "colour")
		case modules.Kinds[t.GetKind()] == "":
			return nil, status.Error(codes.InvalidArgument, "kind")
		case t.GetId() != "" && !isUUID(t.GetId()):
			return nil, status.Error(codes.InvalidArgument, "type")
		}
		if low := strings.ToLower(label); label != "" && seen[low] {
			return nil, status.Error(codes.InvalidArgument, "label_taken:"+label)
		} else {
			seen[low] = true
		}
	}
	out := &epochsv1.SaveOfferingTypesResponse{}
	err := s.command(ctx, p, req.GetIdempotencyKey(), "SaveOfferingTypes", out, func(tx pgx.Tx, now time.Time) error {
		out.SavedAt = timestamppb.New(now)
		var locked string
		err := tx.QueryRow(ctx, `SELECT time_grid_id::text FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, grid).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.InvalidArgument, "grid")
		}
		if err != nil {
			return err
		}
		before, err := List(ctx, tx, grid, false)
		if err != nil {
			return err
		}
		byID := map[string]*epochsv1.OfferingType{}
		// New Arten go after the last one, also after removals left gaps: the first Art of a kind decides what offerings
		// without a choice show.
		var next int32
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), -1) + 1 FROM offering_types WHERE grid_id = $1::uuid`, grid).Scan(&next); err != nil {
			return err
		}
		final := map[string]string{} // lower(label) → id of the Art that holds it afterwards
		for _, t := range before {
			byID[t.Id] = t
			if t.Label != "" {
				final[strings.ToLower(t.Label)] = t.Id
			}
		}
		// The labels after the save: a changed one gives its old label up first.
		for _, t := range items {
			if old := byID[t.GetId()]; old != nil {
				delete(final, strings.ToLower(old.Label))
			}
		}
		for _, o := range req.GetOpened() {
			if movedOn(o, before, items) {
				return catalog.ErrStale
			}
		}
		var changes []audit.Entry
		type write struct {
			id, label, was string
			colour         int32
			kind           string
			position       int32
			ownText        bool
			add            bool
		}
		var writes []write
		for _, t := range items {
			label := strings.TrimSpace(t.GetLabel())
			low := strings.ToLower(label)
			if other, taken := final[low]; label != "" && taken && other != t.GetId() {
				return status.Error(codes.InvalidArgument, "label_taken:"+label)
			}
			if t.GetId() == "" {
				final[low] = "new:" + low
				writes = append(writes, write{label: label, colour: t.GetColour(), kind: modules.Kinds[t.GetKind()], position: next, ownText: hasText(t), add: true})
				next++
				changes = append(changes, audit.Entry{After: audited(&epochsv1.OfferingType{Label: label, Kind: t.GetKind(), Colour: t.GetColour(), OwnText: t.OwnText})})
				continue
			}
			old := byID[t.GetId()]
			if old == nil {
				return status.Error(codes.InvalidArgument, "type")
			}
			if old.Kind != t.GetKind() {
				return status.Error(codes.InvalidArgument, "kind")
			}
			if label != "" {
				final[low] = old.Id
			}
			if sameArt(old, t) {
				continue
			}
			text := old.OwnText
			if t.OwnText != nil {
				text = t.OwnText
			}
			writes = append(writes, write{id: old.Id, label: label, was: old.Label, colour: t.GetColour(), kind: modules.Kinds[old.Kind], ownText: *text})
			changes = append(changes, audit.Entry{
				Before: audited(old), After: audited(&epochsv1.OfferingType{Label: label, Kind: old.Kind, Colour: t.GetColour(), OwnText: text}),
			})
		}
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS offering_types_label_key DEFERRED`); err != nil {
			return err
		}
		renames := renamed{}
		for _, w := range writes {
			if !w.add && w.was != w.label {
				renames.ids, renames.kinds = append(renames.ids, w.id), append(renames.kinds, w.kind)
				renames.old, renames.new = append(renames.old, w.was), append(renames.new, w.label)
			}
			if w.add {
				_, err = tx.Exec(ctx, `INSERT INTO offering_types (grid_id, label, kind, colour, position, own_text) VALUES ($1::uuid, nullif($2, ''), $3, nullif($4, 0), $5, $6)`,
					grid, w.label, w.kind, w.colour, w.position, w.ownText)
			} else {
				_, err = tx.Exec(ctx, `UPDATE offering_types SET label = nullif($2, ''), colour = nullif($3, 0), own_text = $4 WHERE type_id = $1::uuid`, w.id, w.label, w.colour, w.ownText)
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS offering_types_label_key IMMEDIATE`); err != nil {
			return err
		}
		if err := follow(ctx, tx, grid, renames); err != nil {
			return err
		}
		if out.Types, err = List(ctx, tx, grid, true); err != nil {
			return err
		}
		return told(ctx, tx, p, now, grid, changes)
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "offering_types_builtin_key" {
			return nil, status.Error(codes.InvalidArgument, "label_taken:")
		}
		return nil, s.internal("saving the kinds", err)
	}
	return out, nil
}

// renamed are the Arten of one save with another label than before ("" for the built-in one).
type renamed struct{ ids, kinds, old, new []string }

// oldLabel is the condition that the module m names the old label of the rename r.
const oldLabel = `m.kind = r.kind AND (r.old = '' AND m.type_builtin OR r.old <> '' AND lower(m.type_label) = lower(r.old))`

// follow keeps the link of the modules and offerings to the Arten a save of this grid renamed, all renames at once, so chains and
// swaps of labels go right. A module names its Art by the label: it takes the new one, unless another grid keeps the old label;
// then its offerings of this grid that took the Art over name it themselves from now on, unless only upper and lower case changed
// (labels are compared without it).
func follow(ctx context.Context, tx pgx.Tx, grid string, r renamed) error {
	if len(r.ids) == 0 {
		return nil
	}
	const elsewhere = `EXISTS (SELECT 1 FROM offering_types t WHERE t.grid_id <> $1::uuid AND t.kind = r.kind
		AND (r.old = '' AND t.label IS NULL OR r.old <> '' AND lower(t.label) = lower(r.old)))`
	if _, err := tx.Exec(ctx, `
		UPDATE module_offerings o SET type_id = r.id
		FROM modules m, unnest($2::uuid[], $3::text[], $4::text[], $5::text[]) r(id, kind, old, new)
		WHERE m.module_id = o.module_id AND o.grid_id = $1::uuid AND o.type_id IS NULL AND o.kind IS NULL AND lower(r.old) <> lower(r.new) AND `+oldLabel+` AND `+elsewhere,
		grid, r.ids, r.kinds, r.old, r.new); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE modules m SET type_label = nullif(r.new, ''), type_builtin = (r.new = '')
		FROM unnest($2::text[], $3::text[], $4::text[]) r(kind, old, new) WHERE `+oldLabel+` AND NOT `+elsewhere, grid, r.kinds, r.old, r.new)
	return err
}

// DeleteOfferingType removes an Art that no offering names or takes over from its module.
func (s *Service) DeleteOfferingType(ctx context.Context, req *epochsv1.DeleteOfferingTypeRequest) (*epochsv1.DeleteOfferingTypeResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !isUUID(req.GetId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	out := &epochsv1.DeleteOfferingTypeResponse{}
	label := ""
	err := s.command(ctx, p, req.GetIdempotencyKey(), "DeleteOfferingType", out, func(tx pgx.Tx, now time.Time) error {
		// The grid first, as a save locks it.
		var grid string
		err := tx.QueryRow(ctx, `SELECT grid_id::text FROM offering_types WHERE type_id = $1::uuid`, req.GetId()).Scan(&grid)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "type")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, grid); err != nil {
			return err
		}
		// The Art itself next: a write that names it holds it (FOR KEY SHARE) until it commits, so the count is final.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM offering_types WHERE type_id = $1::uuid FOR UPDATE`, req.GetId()); err != nil {
			return err
		}
		list, err := List(ctx, tx, grid, true)
		if err != nil {
			return err
		}
		var was *epochsv1.OfferingType
		for _, t := range list {
			if t.Id == req.GetId() {
				was = t
			}
		}
		if was == nil {
			return status.Error(codes.NotFound, "type")
		}
		label = was.Label
		if was.Uses > 0 {
			return status.Error(codes.InvalidArgument, fmt.Sprintf("type_in_use:%s:%d", was.Label, was.Uses))
		}
		if _, err := tx.Exec(ctx, `DELETE FROM offering_types WHERE type_id = $1::uuid`, req.GetId()); err != nil {
			return err
		}
		if out.Types, err = List(ctx, tx, grid, true); err != nil {
			return err
		}
		return told(ctx, tx, p, now, grid, []audit.Entry{{Before: audited(was)}})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		// An offering named it between the count and the removal.
		return nil, status.Error(codes.InvalidArgument, "type_in_use:"+label+":1")
	}
	if err != nil {
		return nil, s.internal("removing a kind", err)
	}
	return out, nil
}
