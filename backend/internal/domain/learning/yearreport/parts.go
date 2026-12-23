package yearreport

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The order of the parts of a template, taking one out and bringing it back, and the lists of sentences (UJ-02.S80, S81).

// partTable is where a kind of part is stored.
type partTable struct{ what, table, id, list, find string }

var partTables = map[learningv1.YearReportPart]partTable{
	learningv1.YearReportPart_YEAR_REPORT_PART_SECTION:    {"section", "year_report_sections", "section_id", "template_id", byAnySection},
	learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK:      {"block", "year_report_blocks", "block_id", "section_id", byBlock},
	learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE:   {"sentence", "year_report_sentences", "sentence_id", "block_id", bySentence},
	learningv1.YearReportPart_YEAR_REPORT_PART_SUGGESTION: {"suggestion", "year_report_suggestions", "suggestion_id", "template_id", bySuggestion},
}

// editPart locks the template a part belongs to and checks that it is the one the caller names.
func (s *Templates) editPart(ctx context.Context, tx pgx.Tx, now time.Time, part partTable, templateID, id string) (*template, error) {
	if !isUUID(templateID) {
		return nil, bad("template_id")
	}
	if !isUUID(id) {
		return nil, bad("id")
	}
	t, err := s.edit(ctx, tx, now, part.find, id, part.what)
	if err != nil {
		return nil, err
	}
	if t.id != templateID {
		return nil, status.Error(codes.NotFound, part.what)
	}
	return t, nil
}

// words is a part as the audit trail names it.
func (t *template) words(id string) string {
	for _, x := range t.suggestions {
		if x.id == id {
			return x.words()
		}
	}
	for _, s := range t.sections {
		if s.id == id {
			return s.title
		}
		for _, b := range s.blocks {
			if b.id == id {
				return b.name
			}
			if x, ok := b.sentence(id); ok {
				return b.name + ": " + x.text
			}
		}
	}
	return ""
}

// MoveYearReportPart moves a part one place among those of its list that are not archived.
func (s *Templates) MoveYearReportPart(ctx context.Context, req *learningv1.MoveYearReportPartRequest) (*learningv1.MoveYearReportPartResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	part, ok := partTables[req.GetPart()]
	if !ok {
		return nil, bad("part")
	}
	out := &learningv1.MoveYearReportPartResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "MoveYearReportPart", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.editPart(ctx, tx, now, part, req.GetTemplateId(), req.GetId())
		if err != nil {
			return err
		}
		if out.OrderVersion = t.order; t.order != req.GetOrderVersion() {
			return errStale
		}
		rows, err := tx.Query(ctx, `SELECT `+part.id+`::text FROM `+part.table+` WHERE archived_at IS NULL AND `+part.list+` = (SELECT `+part.list+` FROM `+part.table+
			` WHERE `+part.id+` = $1::uuid) ORDER BY position, `+part.id, req.GetId())
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		from := slices.Index(ids, req.GetId())
		if from < 0 {
			return status.Error(codes.NotFound, part.what)
		}
		to := from + 1
		if req.GetUp() {
			to = from - 1
		}
		if to < 0 || to >= len(ids) {
			return nil
		}
		ids[from], ids[to] = ids[to], ids[from]
		if _, err := tx.Exec(ctx, `UPDATE `+part.table+` x SET position = o.n FROM unnest($1::uuid[]) WITH ORDINALITY o (id, n) WHERE x.`+part.id+` = o.id`, ids); err != nil {
			return err
		}
		out.OrderVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_templates SET order_version = order_version + 1 WHERE template_id = $1::uuid`, t.id); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, "order", t.words(ids[from]), t.words(req.GetId()))
	})
	if err != nil {
		return nil, s.done("moving a part", err)
	}
	return out, nil
}

// ArchiveYearReportPart takes a part out; its texts in the reports stay stored.
func (s *Templates) ArchiveYearReportPart(ctx context.Context, req *learningv1.ArchiveYearReportPartRequest) (*learningv1.ArchiveYearReportPartResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	part, ok := partTables[req.GetPart()]
	if !ok {
		return nil, bad("part")
	}
	out := &learningv1.ArchiveYearReportPartResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ArchiveYearReportPart", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.editPart(ctx, tx, now, part, req.GetTemplateId(), req.GetId())
		if err != nil {
			return err
		}
		if part.what == "section" {
			i := slices.IndexFunc(t.sections, func(x *section) bool { return x.id == req.GetId() })
			if i < 0 {
				return status.Error(codes.NotFound, part.what)
			}
			if slices.ContainsFunc(t.sections[i].blocks, func(b *block) bool { return !b.archived }) {
				return status.Error(codes.FailedPrecondition, "section_not_empty")
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE `+part.table+` SET archived_at = $2, updated_by = $3::uuid, updated_at = $2 WHERE `+part.id+` = $1::uuid AND archived_at IS NULL`, req.GetId(), now, p.UserID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, part.what, t.words(req.GetId()), "")
	})
	if err != nil {
		return nil, s.done("removing a part", err)
	}
	return out, nil
}

// RestoreYearReportPart brings an archived section, block or sentence back at the end of its list: where it stood may be another place by now.
func (s *Templates) RestoreYearReportPart(ctx context.Context, req *learningv1.RestoreYearReportPartRequest) (*learningv1.RestoreYearReportPartResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	part, ok := partTables[req.GetPart()]
	if !ok {
		return nil, bad("part")
	}
	out := &learningv1.RestoreYearReportPartResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RestoreYearReportPart", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.editPart(ctx, tx, now, part, req.GetTemplateId(), req.GetId())
		if err != nil {
			return err
		}
		switch part.what {
		case "block":
			b, sec := t.block(req.GetId())
			if sec == nil {
				return status.Error(codes.NotFound, part.what)
			}
			if sec.archived {
				return status.Error(codes.FailedPrecondition, "section_archived")
			}
			if t.twice(b.id, b.row()) {
				return errTwice
			}
		case "sentence":
			if in := t.listOf(req.GetId()); in == nil {
				return status.Error(codes.NotFound, part.what)
			} else if x, _ := in.sentence(req.GetId()); x.archived && in.count() >= maxSentences {
				return status.Error(codes.FailedPrecondition, "too_many")
			}
		case "suggestion":
			if t.liveSuggestions() >= maxSuggestions {
				return status.Error(codes.FailedPrecondition, "too_many")
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE `+part.table+` x SET archived_at = NULL, updated_by = $2::uuid, updated_at = $3,
			position = (SELECT coalesce(max(o.position), 0) + 1 FROM `+part.table+` o WHERE o.`+part.list+` = x.`+part.list+` AND o.archived_at IS NULL)
			WHERE `+part.id+` = $1::uuid AND archived_at IS NOT NULL`, req.GetId(), p.UserID, now)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, part.what, "", t.words(req.GetId()))
	})
	if isUnique(err) {
		return nil, status.Error(codes.AlreadyExists, "sentence")
	}
	if err != nil {
		return nil, s.done("restoring a part", err)
	}
	return out, nil
}

// bullet is what a pasted line may begin with: a dash, a bullet, or a number or letter with a dot or bracket.
var bullet = regexp.MustCompile(`^\s*(?:[-–—•*·‣▪]+|\d{1,2}[.)]|[a-zA-Z][.)])\s+`)

// line is one line of a pasted list.
type line struct {
	text  string
	known bool
	err   error
}

// readLines reads a pasted list: empty lines and leading bullets are dropped, a sentence the list has already is known.
func readLines(lang i18n.Locale, b *block, pasted string) []line {
	have := map[string]bool{}
	for _, x := range b.sentences {
		if !x.archived {
			have[x.text] = true
		}
	}
	var out []line
	for _, raw := range strings.Split(strings.ReplaceAll(pasted, "\r", ""), "\n") {
		text := strings.Join(strings.Fields(bullet.ReplaceAllString(raw, "")), " ")
		if text == "" {
			continue
		}
		l := line{text: text, known: have[text]}
		if !l.known {
			if l.err = checkText(lang, text, maxSentence, false); l.err == nil {
				have[text] = true
			}
		}
		out = append(out, l)
	}
	return out
}

func fresh(lines []line) (n int) {
	for _, l := range lines {
		if !l.known {
			n++
		}
	}
	return n
}

func (b *block) count() (n int) {
	for _, x := range b.sentences {
		if !x.archived {
			n++
		}
	}
	return n
}

// words is a sentence with its conditions as the audit trail shows it.
func (x sentence) words() string {
	out := x.text
	if x.otherLevel {
		out += " · OTHER_LEVEL"
	}
	if x.fromGrade != nil {
		out += " · FROM_GRADE " + strconv.Itoa(*x.fromGrade)
	}
	return out
}

// listOf is the block that holds a sentence, also an archived one; nil for none.
func (t *template) listOf(sentenceID string) *block {
	for _, s := range t.sections {
		for _, b := range s.blocks {
			if _, ok := b.sentence(sentenceID); ok {
				return b
			}
		}
	}
	return nil
}

// list finds the block of a list of sentences.
func (t *template) list(id string) (*block, error) {
	b, _ := t.block(id)
	if b == nil || b.kind != kindSentence {
		return nil, status.Error(codes.NotFound, "block")
	}
	return b, nil
}

// CheckYearReportSentences says what adding a pasted list would do.
func (s *Templates) CheckYearReportSentences(ctx context.Context, req *learningv1.CheckYearReportSentencesRequest) (*learningv1.CheckYearReportSentencesResponse, error) {
	if !isUUID(req.GetBlockId()) {
		return nil, bad("block_id")
	}
	out := &learningv1.CheckYearReportSentencesResponse{}
	err := s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT template_id::text FROM year_report_templates t WHERE `+byBlock+`), '')`, req.GetBlockId()).Scan(&id); err != nil {
			return err
		}
		if id == "" {
			return status.Error(codes.NotFound, "block")
		}
		t, err := loadTemplate(ctx, tx, now, id)
		if err != nil {
			return err
		}
		b, err := t.list(req.GetBlockId())
		if err != nil {
			return err
		}
		school, err := settings.ReadSchool(ctx, tx)
		if err != nil {
			return err
		}
		lines := readLines(t.language, b, req.GetLines())
		out.TooMany = b.count()+fresh(lines) > maxSentences
		mia := example(t, school.Name)
		for _, l := range lines {
			lp := &learningv1.YearReportLine{Text: l.text, Known: l.known}
			if l.err != nil {
				lp.Problem = l.err.Error()
			} else {
				whole := beginsWith(t.language, b.begins, l.text)
				lp.Example, lp.OtherExamples = filled(t, whole, mia), others(t, whole, mia)
			}
			out.Lines = append(out.Lines, lp)
		}
		return nil
	})
	if err != nil {
		return nil, s.done("checking a list", err)
	}
	return out, nil
}

// AddYearReportSentences adds the new lines of a pasted list; while one has a problem nothing is saved.
func (s *Templates) AddYearReportSentences(ctx context.Context, req *learningv1.AddYearReportSentencesRequest) (*learningv1.AddYearReportSentencesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.AddYearReportSentencesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AddYearReportSentences", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byBlock, req.GetBlockId(), "block")
		if err != nil {
			return err
		}
		b, err := t.list(req.GetBlockId())
		if err != nil {
			return err
		}
		lines := readLines(t.language, b, req.GetLines())
		if slices.ContainsFunc(lines, func(l line) bool { return l.err != nil }) {
			return bad("lines")
		}
		if b.count()+fresh(lines) > maxSentences {
			return bad("too_many")
		}
		var position int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) FROM year_report_sentences WHERE block_id = $1::uuid`, b.id).Scan(&position); err != nil {
			return err
		}
		var added []string
		for _, l := range lines {
			if l.known {
				continue
			}
			position++
			if err := insertSentence(ctx, tx, now, p, b.id, position, l.text); err != nil {
				return err
			}
			added = append(added, l.text)
		}
		if out.Added = int32(len(added)); len(added) == 0 {
			return nil
		}
		return s.changed(ctx, tx, now, p, t.id, "sentence", "", b.name+": "+strings.Join(added, " / "))
	})
	if err != nil {
		return nil, s.done("adding sentences", err)
	}
	return out, nil
}

// SaveYearReportSentence changes one sentence; where it was chosen and nobody edited it, the reports show the new one.
func (s *Templates) SaveYearReportSentence(ctx context.Context, req *learningv1.SaveYearReportSentenceRequest) (*learningv1.SaveYearReportSentenceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.Join(strings.Fields(req.GetText()), " ")
	out := &learningv1.SaveYearReportSentenceResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportSentence", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, bySentence, req.GetSentenceId(), "sentence")
		if err != nil {
			return err
		}
		if err := checkText(t.language, text, maxSentence, false); err != nil {
			return err
		}
		var was sentence
		var in *block
		for _, sec := range t.sections {
			for _, b := range sec.blocks {
				if x, ok := b.sentence(req.GetSentenceId()); ok {
					was, in = x, b
				}
			}
		}
		if in == nil {
			return status.Error(codes.NotFound, "sentence")
		}
		out.RowVersion, out.SavedAt = was.version, stamp(now)
		switch {
		case was.version != req.GetRowVersion():
			return errStale
		}
		otherLevel, fromGrade := was.otherLevel, was.fromGrade
		if req.SuggestOtherLevel != nil {
			otherLevel = req.GetSuggestOtherLevel()
		}
		if req.SuggestFromGrade != nil {
			switch g := int(req.GetSuggestFromGrade()); {
			case g < -1 || g > 12:
				return bad("suggest_from_grade")
			case g == -1:
				fromGrade = nil
			default:
				fromGrade = &g
			}
		}
		before, after := in.name+": "+was.words(), in.name+": "+sentence{text: text, otherLevel: otherLevel, fromGrade: fromGrade}.words()
		if before == after {
			return nil
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_sentences SET text = $2, updated_by = $3::uuid, updated_at = $4, suggest_other_level = $5, suggest_from_grade = $6, row_version = row_version + 1
			WHERE sentence_id = $1::uuid`, was.id, text, p.UserID, now, otherLevel, fromGrade); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, "sentence", before, after)
	})
	if isUnique(err) {
		return nil, status.Error(codes.AlreadyExists, "sentence")
	}
	if err != nil {
		return nil, s.done("saving a sentence", err)
	}
	return out, nil
}
