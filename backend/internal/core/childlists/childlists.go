// Package childlists is the lists of children that the team puts together itself (Listen; REQ-CUST-GOV-090 to -092; slice 9B.21): which fields, in which order,
// narrowed, grouped and counted. What a list is made of is kept here and never a value: the columns, their readers and their values are those of the directory
// of the data of a child (package childdata), asked at every read (table.go), for the page and for paper (sheet.go) alike. The one exception are the own fields of a
// list, whose answers stand nowhere else (fields.go; REQ-CUST-GOV-093, -094; slice 9B.22).
package childlists

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const (
	maxTitle   = 80
	maxHeading = 40
	maxColumns = 20
	maxFilter  = 100
	maxOwn     = 100
	maxKey     = 80
)

// byFirstName orders a list by the first name.
const byFirstName = "first_name"

// EventType is the type of the live event (payload ChildListsChanged).
var EventType = string((&corev1.ChildListsChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements ChildListService.
type Service struct {
	corev1.UnimplementedChildListServiceServer
	pool  *pgxpool.Pool
	run   command.Runner
	clock clock.Clock
	log   *slog.Logger
	data  *childdata.Directory
	duty  *duty.Hooks
	keys  *crypto.Keys
	// asking is set once at the start.
	asking Asking
}

// NewService returns the service; data is the directory with the fields of core and of the enabled features, keys seal the answers
// to the own fields.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, data *childdata.Directory, hooks *duty.Hooks, keys *crypto.Keys) *Service {
	return &Service{pool: pool, clock: c, log: log, data: data, duty: hooks, keys: keys, run: command.Runner{Feature: "childlists", Pool: pool, Clock: c, Log: log}}
}

// logged runs a read that keeps in the log what was seen, so its transaction writes and commits.
func (s *Service) logged(ctx context.Context, what string, do func(tx pgx.Tx, now time.Time) error) error {
	return s.run.Done(what, pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, func(tx pgx.Tx) error { return do(tx, s.clock.Now()) })))
}

var shown = []string{"CHILDREN", "CHILDREN", "BOTH", "NUMBERS"} // by the number of the contract

func showsOf(name string) corev1.ChildListShows {
	return corev1.ChildListShows(max(slices.Index(shown[1:], name), 0) + 1)
}

// checked is the definition as it is kept, or INVALID_ARGUMENT with the part that is wrong. title says whether it needs one: a list that is only looked at does not.
func checked(d *corev1.ChildListDefinition, title bool) (*corev1.ChildListDefinition, error) {
	out := &corev1.ChildListDefinition{SortKey: d.GetSortKey(), Descending: d.GetDescending(), GroupKey: d.GetGroupKey(), Shows: d.GetShows(), Landscape: d.GetLandscape()}
	var err error
	if out.Title, err = command.Text("title", d.GetTitle(), maxTitle); err != nil || title && out.Title == "" || strings.ContainsAny(out.Title, "\r\n") {
		return nil, command.Invalid("title")
	}
	if int(out.Shows) < 0 || int(out.Shows) >= len(shown) {
		return nil, command.Invalid("shows")
	}
	if out.Note, err = command.Text("note", d.GetNote(), maxNote); err != nil {
		return nil, err
	}
	if out.Fields, err = checkedFields(d.GetFields()); err != nil {
		return nil, err
	}
	out.Shows = max(out.Shows, corev1.ChildListShows_CHILD_LIST_SHOWS_CHILDREN)
	keys := map[string]bool{childdata.KeyClass: true}
	seen := map[string]bool{}
	for _, c := range d.GetColumns() {
		x := &corev1.ChildListColumn{Key: c.GetKey(), Filter: slices.Clone(c.GetFilter())}
		slices.Sort(x.Filter)
		x.Filter = slices.Compact(x.Filter)
		if x.Heading, err = command.Text("columns", c.GetHeading(), maxHeading); err != nil {
			return nil, err
		}
		wrong := len(x.Key) > maxKey || seen[x.Key] || len(x.Filter) > maxFilter || slices.ContainsFunc(x.Filter, func(a string) bool { return a == "" || len(a) > maxKey })
		if x.Key == "" {
			wrong = len(x.Filter) > 0
		} else {
			x.Heading, seen[x.Key], keys[x.Key] = "", true, true
		}
		if wrong {
			return nil, command.Invalid("columns")
		}
		out.Columns = append(out.Columns, x)
	}
	if len(out.Columns) > maxColumns+1 || len(out.Columns) > maxColumns && !seen[childdata.KeyClass] {
		return nil, command.Invalid("columns")
	}
	if out.SortKey != "" && out.SortKey != byFirstName && !keys[out.SortKey] {
		return nil, command.Invalid("sort")
	}
	if out.GroupKey != "" && !keys[out.GroupKey] {
		return nil, command.Invalid("group")
	}
	return out, nil
}

// visible is the condition on a list l that a person $1 has it: a template, her own, one that is shared with her, and for the office ($2) one whose parents were asked.
const visible = `(l.owner_id IS NULL OR l.owner_id = $1::uuid OR $2::boolean AND l.asked OR EXISTS (SELECT 1 FROM child_list_shares h WHERE h.list_id = l.list_id AND h.user_id = $1::uuid))`

// stored are the lists that the caller has, by title; one of them with an id.
func stored(ctx context.Context, tx pgx.Tx, p session.Principal, id string) ([]*corev1.ChildListSummary, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.list_id::text, l.title, l.owner_id IS NULL, l.sort_key, l.descending, l.group_key, l.shows, l.landscape, l.row_version, l.note, l.asked,
		       CASE WHEN l.owner_id IS NULL THEN $2::boolean ELSE l.owner_id = $1::uuid END,
		       CASE WHEN l.owner_id <> $1::uuid THEN (SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = l.owner_id) ELSE '' END,
		       ARRAY(SELECT h.user_id::text FROM child_list_shares h WHERE h.list_id = l.list_id AND l.owner_id = $1::uuid ORDER BY 1)
		FROM child_lists l WHERE `+visible+` AND ($3 = '' OR l.list_id = NULLIF($3, '')::uuid) ORDER BY l.title COLLATE "und-x-icu", l.list_id`,
		p.UserID, p.Roles&authz.Office != 0, id)
	if err != nil {
		return nil, err
	}
	of := map[string]*corev1.ChildListDefinition{}
	ids := []string{}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChildListSummary, error) {
		x, d, shows := &corev1.ChildListSummary{}, &corev1.ChildListDefinition{}, ""
		err := r.Scan(&x.Id, &x.Title, &x.Template, &d.SortKey, &d.Descending, &d.GroupKey, &shows, &d.Landscape, &x.RowVersion, &d.Note, &x.Asked, &x.MayChange, &x.OwnerName, &x.SharedWith)
		d.Title, d.Shows, x.Definition = x.Title, showsOf(shows), d
		of[x.Id], ids = d, append(ids, x.Id)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT list_id::text, coalesce(field_key, ''), coalesce(heading, ''), filter FROM child_list_columns WHERE list_id = ANY($1::uuid[]) ORDER BY list_id, place`, ids)
	if err != nil {
		return nil, err
	}
	var list, field, heading string
	var filter []string
	_, err = pgx.ForEachRow(rows, []any{&list, &field, &heading, &filter}, func() error {
		of[list].Columns = append(of[list].Columns, &corev1.ChildListColumn{Key: field, Heading: heading, Filter: slices.Clone(filter)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, readFields(ctx, tx, ids, func(list string, f *corev1.ChildListOwnField) { of[list].Fields = append(of[list].Fields, f) })
}

var errMissing = command.Missing("list")

// one is a list the caller finds.
func one(ctx context.Context, tx pgx.Tx, p session.Principal, id string) (*corev1.ChildListSummary, error) {
	if id = command.Canonical(id); id == "" {
		return nil, errMissing
	}
	found, err := stored(ctx, tx, p, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errMissing
	}
	return found[0], nil
}

// ListChildLists reads the lists and what she can choose. See the contract in child_lists.proto.
func (s *Service) ListChildLists(ctx context.Context, _ *corev1.ListChildListsRequest) (*corev1.ListChildListsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListChildListsResponse{MayKeepTemplates: p.Roles&authz.Office != 0}
	return out, s.run.Read(ctx, "reading the lists of children", func(tx pgx.Tx, now time.Time) error {
		var err error
		if out.Lists, err = stored(ctx, tx, p, ""); err != nil {
			return err
		}
		r := lists.Reader{Now: now, Duty: s.duty}
		seen, err := r.Enrolled(ctx, tx, lists.Viewer{UserID: p.UserID, Roles: p.Roles}, authz.ActionChildLists)
		if err != nil {
			return err
		}
		if out.Head, err = r.Head(ctx, tx, p.UserID, lists.ListOwn, seen); err != nil {
			return err
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		if out.People, err = staff(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		out.Fields, err = s.offered(ctx, tx, now, p, look.Locale, seen.List)
		return err
	})
}

// offered are the fields she reads of at least one of the children; while there is none, those that the office reads tell the office what there will be.
func (s *Service) offered(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, locale i18n.Locale, children []people.ListedStudent) ([]*corev1.ChildListField, error) {
	fields, err := s.data.Fields(ctx, tx)
	if err != nil {
		return nil, err
	}
	childdata.Order(fields)
	own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
	if err != nil {
		return nil, err
	}
	var others []string
	for _, c := range children {
		if !own[c.ID] {
			others = append(others, c.ID)
		}
	}
	words := childdata.Words{Locale: locale}
	var out []*corev1.ChildListField
	for _, f := range fields {
		if f.Personal || f.Key == childdata.KeyClass {
			continue
		}
		may, err := f.ReadableOf(ctx, tx, now, p, others)
		if err != nil {
			return nil, err
		}
		for _, reads := range may {
			if reads {
				out = append(out, &corev1.ChildListField{Key: f.Key, Name: words.Heading(f), Block: words.Block(f), Sensitive: sensitive(f)})
				break
			}
		}
	}
	return out, nil
}

// sensitive is what only the office or only some people read: it is marked, and the log keeps who saw it.
func sensitive(f childdata.Field) bool {
	return f.Protection != corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN
}

// SaveChildList keeps a list. See the contract in child_lists.proto.
func (s *Service) SaveChildList(ctx context.Context, req *corev1.SaveChildListRequest) (*corev1.SaveChildListResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	d, err := checked(req.GetDefinition(), true)
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveChildListResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveChildList", out, func(tx pgx.Tx, now time.Time) error {
		template := req.GetTemplate()
		var was *corev1.ChildListSummary
		if req.GetListId() != "" {
			var err error
			was, err = locked(ctx, tx, p, req.GetListId(), req.GetRowVersion())
			if err != nil {
				return err
			}
			template, out.ListId, out.RowVersion = was.Template, was.Id, was.RowVersion+1
		}
		if template && p.Roles&authz.Office == 0 {
			return errTemplate
		}
		if template && len(d.Fields) > 0 {
			return command.Invalid("fields")
		}
		if err := write(ctx, tx, p, template, was, d, out); err != nil {
			return err
		}
		if template {
			return kept(ctx, tx, now, p, d.Title)
		}
		return Changed(ctx, tx, now, out.ListId)
	})
}

var (
	errTemplate = command.Denied("template")
	errOwner    = command.Denied("owner")
)

func lock(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM child_lists WHERE list_id = NULLIF($1, '')::uuid FOR UPDATE`, command.Canonical(id))
	return err
}

// locked is a list she changes, held until the commit.
func locked(ctx context.Context, tx pgx.Tx, p session.Principal, id string, version int64) (*corev1.ChildListSummary, error) {
	if err := lock(ctx, tx, id); err != nil {
		return nil, err
	}
	was, err := one(ctx, tx, p, id)
	if err != nil {
		return nil, err
	}
	if !was.MayChange {
		if was.Template {
			return nil, errTemplate
		}
		return nil, errOwner
	}
	if was.RowVersion != version {
		return nil, command.Stale()
	}
	return was, nil
}

func write(ctx context.Context, tx pgx.Tx, p session.Principal, template bool, was *corev1.ChildListSummary, d *corev1.ChildListDefinition, out *corev1.SaveChildListResponse) error {
	var err error
	if out.ListId == "" {
		if !template {
			// One after the other, so two pages never pass the limit together.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('childlists:' || $1))`, p.UserID); err != nil {
				return err
			}
			var have int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM child_lists WHERE owner_id = $1::uuid`, p.UserID).Scan(&have); err != nil {
				return err
			}
			if have >= maxOwn {
				return command.Refused("full")
			}
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO child_lists (owner_id, title, sort_key, descending, group_key, shows, landscape, note) VALUES (CASE WHEN NOT $1 THEN $2::uuid END, $3, $4, $5, $6, $7, $8, $9)
			RETURNING list_id::text, row_version`, template, p.UserID, d.Title, d.SortKey, d.Descending, d.GroupKey, shown[d.Shows], d.Landscape, d.Note).Scan(&out.ListId, &out.RowVersion)
	} else if err = narrowed(ctx, tx, out.ListId); err != nil {
		return err
	} else if _, err = tx.Exec(ctx, `UPDATE child_lists SET title = $2, sort_key = $3, descending = $4, group_key = $5, shows = $6, landscape = $7, row_version = $8, note = $9 WHERE list_id = $1::uuid`,
		out.ListId, d.Title, d.SortKey, d.Descending, d.GroupKey, shown[d.Shows], d.Landscape, out.RowVersion, d.Note); err == nil {
		_, err = tx.Exec(ctx, `DELETE FROM child_list_columns WHERE list_id = $1::uuid`, out.ListId)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "child_lists_template_title_idx" {
		return status.Error(codes.AlreadyExists, "title")
	}
	if err != nil {
		return err
	}
	keys := []string{d.SortKey, d.GroupKey}
	if err := writeFields(ctx, tx, out.ListId, was, d); err != nil {
		return err
	}
	if keys[0] != d.SortKey || keys[1] != d.GroupKey { // a new field got its key only now
		if _, err := tx.Exec(ctx, `UPDATE child_lists SET sort_key = $2, group_key = $3 WHERE list_id = $1::uuid`, out.ListId, d.SortKey, d.GroupKey); err != nil {
			return err
		}
	}
	for place, c := range d.Columns {
		if _, err := tx.Exec(ctx, `INSERT INTO child_list_columns (list_id, place, field_key, heading, filter) VALUES ($1::uuid, $2, NULLIF($3, ''), CASE WHEN $3 = '' THEN $4 END, $5)`,
			out.ListId, place, c.Key, c.Heading, append([]string{}, c.Filter...)); err != nil {
			return err
		}
	}
	return nil
}

// kept notes in the trail that a template was saved or, without a title, removed, and tells the open pages of the team.
func kept(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, title string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ChildListTemplate, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: "child_list_template", After: title}); err != nil {
		return err
	}
	return changed(ctx, tx, now, []string{events.ScopeOffice, events.ScopeTeachers, events.ScopeCare})
}

func changed(ctx context.Context, tx pgx.Tx, now time.Time, scopes []string) error {
	b, err := proto.Marshal(&corev1.ChildListsChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: audit.SchoolID, Payload: b})
}

// DeleteChildList removes a list. See the contract in child_lists.proto.
func (s *Service) DeleteChildList(ctx context.Context, req *corev1.DeleteChildListRequest) (*corev1.DeleteChildListResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.DeleteChildListResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "DeleteChildList", out, func(tx pgx.Tx, now time.Time) error {
		was, err := locked(ctx, tx, p, req.GetListId(), req.GetRowVersion())
		if err != nil {
			return err
		}
		if was.Asked && s.asking.Removed != nil {
			if err := s.asking.Removed(ctx, tx, now, p, was.Id); err != nil {
				return err
			}
		}
		if !was.Template {
			if err := Changed(ctx, tx, now, was.Id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM child_lists WHERE list_id = $1::uuid`, was.Id); err != nil || !was.Template {
			return err
		}
		return kept(ctx, tx, now, p, "")
	})
}

// asked is the list a request is about, with the definition it is worked out by.
func (s *Service) asked(ctx context.Context, tx pgx.Tx, p session.Principal, req *corev1.ReadChildListRequest) (*corev1.ChildListDefinition, error) {
	if req.GetListId() == "" {
		return checked(req.GetDefinition(), false)
	}
	found, err := one(ctx, tx, p, req.GetListId())
	if err != nil {
		return nil, err
	}
	return found.Definition, nil
}

// The pieces of the stream: a message of wsgrpc holds 256 KiB.
const (
	rowsPerPiece  = 100
	bytesPerPiece = 128 << 10
)

// ReadChildList works out a list. See the contract in child_lists.proto.
func (s *Service) ReadChildList(req *corev1.ReadChildListRequest, stream grpc.ServerStreamingServer[corev1.ReadChildListResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	opening := command.Canonical(req.GetOpeningId())
	if opening == "" {
		return command.Invalid("opening_id")
	}
	var t *table
	if err := s.logged(ctx, "reading a list of children", func(tx pgx.Tx, now time.Time) error {
		d, err := s.asked(ctx, tx, p, req)
		if err != nil {
			return err
		}
		t, err = s.workOut(ctx, tx, now, p, d, look{site: req.GetSiteId(), level: req.GetLevelId(), opening: opening})
		return err
	}); err != nil {
		return err
	}
	piece := &corev1.ReadChildListResponse{Table: t.head()}
	size := proto.Size(piece)
	for _, r := range t.rows() {
		n := proto.Size(r)
		if len(piece.Rows) >= rowsPerPiece || size+n > bytesPerPiece && (len(piece.Rows) > 0 || piece.Table != nil) {
			if err := stream.Send(piece); err != nil {
				return err
			}
			piece, size = &corev1.ReadChildListResponse{}, 0
		}
		piece.Rows, size = append(piece.Rows, r), size+n
	}
	return stream.Send(piece)
}
