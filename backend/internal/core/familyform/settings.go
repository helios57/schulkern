package familyform

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The limits of a block of the school.
const (
	maxTitle      = 80
	maxNote       = 500
	maxFields     = 20
	maxFieldName  = 80
	minOptions    = 2
	maxOptions    = 20
	maxOptionName = 60
)

// block is a block without its fields.
type block struct {
	id, builtin, title, note, readers string
	version                           int64
}

// key is what the fields of the directory name it by.
func (b block) key() string {
	if b.builtin != "" {
		return b.builtin
	}
	return b.id
}

func (b block) proto() *corev1.FamilyFormBlock {
	out := &corev1.FamilyFormBlock{Id: b.id, Builtin: b.builtin, Title: b.title, Note: b.note, RowVersion: b.version, Readers: corev1.FamilyFormReaders_FAMILY_FORM_READERS_OFFICE}
	if b.readers == readersTeachers {
		out.Readers = corev1.FamilyFormReaders_FAMILY_FORM_READERS_TEACHERS
	}
	return out
}

func readBlocks(ctx context.Context, tx pgx.Tx) ([]block, error) {
	rows, err := tx.Query(ctx, `SELECT block_id::text, coalesce(builtin, ''), coalesce(title, ''), note, readers, row_version FROM family_form_blocks ORDER BY place, block_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (b block, err error) {
		return b, r.Scan(&b.id, &b.builtin, &b.title, &b.note, &b.readers, &b.version)
	})
}

// shown is what a level shows.
type shown struct {
	blocks  []string
	version int64
}

// readLevels reads what the levels show; one nobody has chosen for is missing.
func readLevels(ctx context.Context, tx pgx.Tx) (map[string]shown, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.level_id::text, l.row_version, coalesce(array_agg(b.block_id::text ORDER BY b.place) FILTER (WHERE b.block_id IS NOT NULL), '{}')
		FROM family_form_levels l LEFT JOIN family_form_level_blocks b USING (level_id) GROUP BY l.level_id, l.row_version`)
	if err != nil {
		return nil, err
	}
	out := map[string]shown{}
	var id string
	var x shown
	_, err = pgx.ForEachRow(rows, []any{&id, &x.version, &x.blocks}, func() error {
		out[id] = shown{slices.Clone(x.blocks), x.version}
		return nil
	})
	return out, err
}

// GetFamilyFormSettings reads the blocks and the levels. See the contract in family_form.proto.
func (s *Service) GetFamilyFormSettings(ctx context.Context, _ *corev1.GetFamilyFormSettingsRequest) (*corev1.GetFamilyFormSettingsResponse, error) {
	out := &corev1.GetFamilyFormSettingsResponse{}
	return out, s.run.Read(ctx, "reading the settings of the form", func(tx pgx.Tx, _ time.Time) error {
		all, err := s.blocks(ctx, tx)
		if err != nil {
			return err
		}
		var every []string
		for _, b := range all {
			x := b.proto()
			for _, f := range b.fields {
				x.Fields = append(x.Fields, f.Proto())
			}
			out.Blocks, every = append(out.Blocks, x), append(every, b.id)
		}
		levels, err := settings.ReadLevels(ctx, tx)
		if err != nil {
			return err
		}
		chosen, err := readLevels(ctx, tx)
		if err != nil {
			return err
		}
		for _, l := range levels {
			c, ok := chosen[l.ID]
			if !ok {
				c.blocks = every
			}
			c.blocks = slices.DeleteFunc(slices.Clone(c.blocks), func(id string) bool { return !slices.Contains(every, id) })
			out.Levels = append(out.Levels, &corev1.FamilyFormLevel{LevelId: l.ID, Name: l.Name, BlockIds: c.blocks, Everything: !ok, RowVersion: c.version})
		}
		return nil
	})
}

// lockSettings makes the changes of the form follow each other.
func lockSettings(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('familyform.settings'))`)
	return err
}

// audited keeps a change of the settings in the trail and lets the open pages follow.
func audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.FamilyFormChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: "family_form", Before: before, After: after}); err != nil {
		return err
	}
	return announce(ctx, tx, now, "")
}

// SaveFamilyFormLevel saves what a level shows. See the contract in family_form.proto.
func (s *Service) SaveFamilyFormLevel(ctx context.Context, req *corev1.SaveFamilyFormLevelRequest) (*corev1.SaveFamilyFormLevelResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	level, err := canonical(req.GetLevelId(), "level_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveFamilyFormLevelResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveFamilyFormLevel", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM school_levels WHERE level_id = $1::uuid FOR SHARE`, level).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("level")
		} else if err != nil {
			return err
		}
		all, err := readBlocks(ctx, tx)
		if err != nil {
			return err
		}
		titles := func(ids []string) string {
			var out []string
			for _, id := range ids {
				if i := slices.IndexFunc(all, func(b block) bool { return b.id == id }); i >= 0 {
					out = append(out, all[i].builtin+all[i].title)
				}
			}
			return strings.Join(out, ", ")
		}
		var next []string
		for _, id := range req.GetBlockIds() {
			if slices.Contains(next, id) || !slices.ContainsFunc(all, func(b block) bool { return b.id == id }) {
				return command.Invalid("block_ids")
			}
			next = append(next, id)
		}
		chosen, err := readLevels(ctx, tx)
		if err != nil {
			return err
		}
		was, known := chosen[level]
		if was.version != req.GetRowVersion() {
			return command.Stale()
		}
		// A block of a feature that is off is not on the page: it keeps its place at the end, so it is there again when the feature is.
		here, err := s.blocks(ctx, tx)
		if err != nil {
			return err
		}
		if !known {
			for _, b := range all {
				was.blocks = append(was.blocks, b.id)
			}
		}
		for _, id := range was.blocks {
			if !slices.Contains(next, id) && !slices.ContainsFunc(here, func(x section) bool { return x.id == id }) {
				next = append(next, id)
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO family_form_levels (level_id) VALUES ($1::uuid)
			ON CONFLICT (level_id) DO UPDATE SET row_version = family_form_levels.row_version + 1 RETURNING row_version`, level).Scan(&out.RowVersion); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_level_blocks WHERE level_id = $1::uuid`, level); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO family_form_level_blocks (level_id, block_id, place) SELECT $1::uuid, id, n FROM unnest($2::uuid[]) WITH ORDINALITY x (id, n)`,
			level, next); err != nil {
			return err
		}
		return audited(ctx, tx, now, p, name+": "+titles(was.blocks), name+": "+titles(next))
	})
}

// wanted is a checked block of the school.
type wanted struct {
	block
	fields []wantedField
}

type wantedField struct {
	id, name, kind string
	options        []wantedOption
}

type wantedOption struct{ id, name string }

func cleanBlock(b *corev1.FamilyFormBlock) (w wanted, err error) {
	w.version = b.GetRowVersion()
	if b.GetId() != "" {
		if w.id, err = canonical(b.GetId(), "block_id"); err != nil {
			return w, err
		}
	}
	if w.title, err = command.Name("title", b.GetTitle(), maxTitle); err != nil {
		return w, err
	}
	if w.note, err = command.Text("note", b.GetNote(), maxNote); err != nil {
		return w, err
	}
	switch b.GetReaders() {
	case corev1.FamilyFormReaders_FAMILY_FORM_READERS_OFFICE:
		w.readers = readersOffice
	case corev1.FamilyFormReaders_FAMILY_FORM_READERS_TEACHERS:
		w.readers = readersTeachers
	default:
		return w, command.Invalid("readers")
	}
	if n := len(b.GetFields()); n == 0 || n > maxFields {
		return w, command.Invalid("fields")
	}
	for _, f := range b.GetFields() {
		x := wantedField{kind: strings.TrimPrefix(f.GetKind().String(), kindPrefix)}
		if f.GetKey() != "" {
			if x.id, err = canonical(strings.TrimPrefix(f.GetKey(), ownPrefix), "fields"); err != nil {
				return w, err
			}
		}
		if x.name, err = command.Name("field_name", f.GetName(), maxFieldName); err != nil {
			return w, err
		}
		choice := f.GetKind() == corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE
		if !choice && !slices.Contains([]string{"TEXT", "NUMBER", "YES_NO"}, x.kind) {
			return w, command.Invalid("field_kind")
		}
		if choice {
			if n := len(f.GetOptions()); n < minOptions || n > maxOptions {
				return w, command.Invalid("options")
			}
			for _, o := range f.GetOptions() {
				y := wantedOption{}
				if o.GetId() != "" {
					if y.id, err = canonical(o.GetId(), "options"); err != nil {
						return w, err
					}
				}
				if y.name, err = command.Name("options", o.GetName(), maxOptionName); err != nil {
					return w, err
				}
				if slices.ContainsFunc(x.options, func(z wantedOption) bool { return strings.EqualFold(z.name, y.name) || z.id != "" && z.id == y.id }) {
					return w, command.Invalid("options")
				}
				x.options = append(x.options, y)
			}
		}
		if x.id != "" && slices.ContainsFunc(w.fields, func(z wantedField) bool { return z.id == x.id }) {
			return w, command.Invalid("fields")
		}
		w.fields = append(w.fields, x)
	}
	return w, nil
}

// SaveFamilyFormBlock adds or changes a block of the school. See the contract in family_form.proto.
func (s *Service) SaveFamilyFormBlock(ctx context.Context, req *corev1.SaveFamilyFormBlockRequest) (*corev1.SaveFamilyFormBlockResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	w, err := cleanBlock(req.GetBlock())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveFamilyFormBlockResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveFamilyFormBlock", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		before, widened := "", false
		if w.id != "" {
			was, err := ownBlock(ctx, tx, w.id)
			if err != nil {
				return err
			}
			if was.version != w.version {
				return command.Stale()
			}
			before, widened = was.title, was.readers == readersOffice && w.readers == readersTeachers
			_, err = tx.Exec(ctx, `UPDATE family_form_blocks SET title = $2, note = $3, readers = $4, row_version = row_version + 1 WHERE block_id = $1::uuid`, w.id, w.title, w.note, w.readers)
			if err != nil {
				return titleTaken(err)
			}
		} else if err := tx.QueryRow(ctx, `INSERT INTO family_form_blocks (title, note, readers, place) SELECT $1, $2, $3, max(place) + 1 FROM family_form_blocks RETURNING block_id::text`,
			w.title, w.note, w.readers).Scan(&w.id); err != nil {
			return titleTaken(err)
		}
		if err := s.saveFields(ctx, tx, w, widened); err != nil {
			return err
		}
		out.BlockId = w.id
		return audited(ctx, tx, now, p, before, fmt.Sprintf("%s (%d)", w.title, len(w.fields)))
	})
}

func titleTaken(err error) error {
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "23505" {
		return status.Error(codes.AlreadyExists, "title")
	}
	return err
}

// ownBlock reads and holds a block of the school.
func ownBlock(ctx context.Context, tx pgx.Tx, id string) (block, error) {
	b := block{id: id}
	err := tx.QueryRow(ctx, `SELECT title, readers, row_version FROM family_form_blocks WHERE block_id = $1::uuid AND builtin IS NULL FOR UPDATE`, id).Scan(&b.title, &b.readers, &b.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, command.Missing("block")
	}
	return b, err
}

// stored is a field of a block as it stands, with its options and whether a child has an answer to it.
type stored struct {
	kind    string
	options []string
	// values are the answers of the children, and what waits for the office or is typed: all of it sealed, so an option in use is looked up by opening them.
	used bool
}

func readStored(ctx context.Context, tx pgx.Tx, blockID string) (map[string]stored, error) {
	rows, err := tx.Query(ctx, `
		SELECT f.field_id::text, f.kind, ARRAY(SELECT o.option_id::text FROM family_form_options o WHERE o.field_id = f.field_id),
		       EXISTS (SELECT 1 FROM child_field_values v WHERE v.field_id = f.field_id) OR EXISTS (SELECT 1 FROM family_form_answers a WHERE a.field_key = $2::text || f.field_id::text)
		       OR EXISTS (SELECT 1 FROM family_form_changes c WHERE c.field_key = $2::text || f.field_id::text AND c.state = 'WAITING')
		FROM family_form_fields f WHERE f.block_id = $1::uuid`, blockID, ownPrefix)
	if err != nil {
		return nil, err
	}
	out := map[string]stored{}
	var id string
	var x stored
	_, err = pgx.ForEachRow(rows, []any{&id, &x.kind, &x.options, &x.used}, func() error {
		out[id] = stored{x.kind, slices.Clone(x.options), x.used}
		return nil
	})
	return out, err
}

// saveFields writes the fields of a block in the place of those it has. What a child has answered never goes: a field with an answer stays and keeps its
// kind, and so do all its options, because the answers are sealed and nobody sees here which one was chosen.
// Nor does anybody read them whom the family was not told of: widened says that the block would get more readers.
func (s *Service) saveFields(ctx context.Context, tx pgx.Tx, w wanted, widened bool) error {
	// No answer is given while the fields change.
	if _, err := tx.Exec(ctx, `LOCK TABLE child_field_values, family_form_answers, family_form_changes IN SHARE MODE`); err != nil {
		return err
	}
	have, err := readStored(ctx, tx, w.id)
	if err != nil {
		return err
	}
	for _, f := range have {
		if widened && f.used {
			return command.Refused("in_use")
		}
	}
	keep := []string{}
	for i, f := range w.fields {
		was, known := have[f.id]
		if f.id != "" && !known {
			return command.Stale()
		}
		if known && was.used && was.kind != f.kind {
			return command.Refused("in_use")
		}
		if known {
			_, err = tx.Exec(ctx, `UPDATE family_form_fields SET name = $2, kind = $3, place = $4 WHERE field_id = $1::uuid`, f.id, f.name, f.kind, i+1)
		} else {
			err = tx.QueryRow(ctx, `INSERT INTO family_form_fields (block_id, name, kind, place) VALUES ($1::uuid, $2, $3, $4) RETURNING field_id::text`, w.id, f.name, f.kind, i+1).Scan(&f.id)
		}
		if err != nil {
			return err
		}
		keep = append(keep, f.id)
		var options []string
		for n, o := range f.options {
			if o.id != "" && !slices.Contains(was.options, o.id) {
				return command.Stale()
			}
			if o.id == "" {
				o.id = uuid.NewV7().String()
			}
			if _, err := tx.Exec(ctx, `INSERT INTO family_form_options (option_id, field_id, name, place) VALUES ($1::uuid, $2::uuid, $3, $4)
				ON CONFLICT (option_id) DO UPDATE SET name = EXCLUDED.name, place = EXCLUDED.place`, o.id, f.id, o.name, n+1); err != nil {
				return err
			}
			options = append(options, o.id)
		}
		for _, id := range was.options {
			if slices.Contains(options, id) {
				continue
			}
			if was.used {
				return command.Refused("in_use")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM family_form_options WHERE option_id = $1::uuid`, id); err != nil {
				return err
			}
		}
	}
	for id, was := range have {
		if slices.Contains(keep, id) {
			continue
		}
		if was.used {
			return command.Refused("in_use")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_fields WHERE field_id = $1::uuid`, id); err != nil {
			return err
		}
	}
	return nil
}

// RemoveFamilyFormBlock removes a block of the school. See the contract in family_form.proto.
func (s *Service) RemoveFamilyFormBlock(ctx context.Context, req *corev1.RemoveFamilyFormBlockRequest) (*corev1.RemoveFamilyFormBlockResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := canonical(req.GetBlockId(), "block_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveFamilyFormBlockResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveFamilyFormBlock", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		b, err := ownBlock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.saveFields(ctx, tx, wanted{block: b}, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_blocks WHERE block_id = $1::uuid`, id); err != nil {
			return err
		}
		return audited(ctx, tx, now, p, b.title, "")
	})
}
