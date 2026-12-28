package yearreport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// A finished report (YEAR-REPORT §6; slice 6B.3; REQ-CUST-ACAD-075): a full copy of its own, which nothing it was made from can change. A
// correction begins with this copy and not with the template.

// stateFinished is the state of a report whose last version stands; a report under correction is a draft again.
const stateFinished = "FINISHED"

// partOf is the part of a stored field.
func partOf(part string) string {
	if part == "" {
		return partText
	}
	return part
}

// kindFrozen is the kind of a field of a correction: the text as it was finished, whatever it was made from.
const kindFrozen = "FROZEN"

// version is a finished version of a report without its content.
type version struct {
	number          int
	contentSHA, pdf string
	by              string
	finished        time.Time
	exception       bool
	visible         *time.Time
	told            *time.Time
	// withdrawn: a correction took it back from the family.
	withdrawn   *time.Time
	withdrawnBy string
	content     *learningv1.StoredYearReport
}

// readable reports whether the family may read the version on a day. It is the one place that says so: every read of the family asks it.
func (v version) readable(today time.Time) bool {
	return v.withdrawn == nil && v.visible != nil && !v.visible.After(today)
}

// forFamily counts the versions a family could read up to one: its number on their page and in the PDF. A version that was taken back before
// its day is in no count of theirs; 0 for such a one. One that was withdrawn later keeps its number, so no other version ever stands at its address.
func forFamily(all []version, number int) int {
	n := 0
	for _, v := range all {
		if v.visible == nil {
			continue
		}
		if n++; v.number == number {
			return n
		}
	}
	return 0
}

// familyReads is the version a family reads on a day, by its number for them; 0 for none.
func familyReads(all []version, today time.Time) int {
	n := 0
	for _, v := range all {
		if v.readable(today) {
			n = forFamily(all, v.number)
		}
	}
	return n
}

// loadVersions reads the versions of reports, the first one first, with their content.
func loadVersions(ctx context.Context, db Querier, reports []string) (map[string][]version, error) {
	rows, err := db.Query(ctx, `
		SELECT v.report_id::text, v.version, v.content, v.content_checksum, v.pdf_sha256, coalesce(u.first_name || ' ' || u.last_name, ''), v.finished_at, v.override_reason IS NOT NULL,
		       v.visible_from, v.told_at, v.withdrawn_at, coalesce(w.first_name || ' ' || w.last_name, '')
		FROM year_report_versions v LEFT JOIN users u ON u.user_id = v.finished_by LEFT JOIN users w ON w.user_id = v.withdrawn_by WHERE v.report_id = ANY($1::uuid[]) ORDER BY v.report_id, v.version`, reports)
	if err != nil {
		return nil, err
	}
	out := map[string][]version{}
	var id string
	var content []byte
	var v version
	_, err = pgx.ForEachRow(rows, []any{&id, &v.number, &content, &v.contentSHA, &v.pdf, &v.by, &v.finished, &v.exception, &v.visible, &v.told, &v.withdrawn, &v.withdrawnBy}, func() error {
		v.content = &learningv1.StoredYearReport{}
		if err := proto.Unmarshal(content, v.content); err != nil {
			return errors.New("a finished report does not decode")
		}
		out[id] = append(out[id], v)
		return nil
	})
	return out, err
}

// last is the last finished version; ok is false while there is none.
func (r *report) last() (version, bool) {
	if r == nil || len(r.versions) == 0 {
		return version{}, false
	}
	return r.versions[len(r.versions)-1], true
}

func (r *report) finished() bool { return r != nil && r.state == stateFinished }

// correcting reports whether a correction of a finished version is open.
func (r *report) correcting() bool {
	return r != nil && r.state != stateFinished && len(r.versions) > 0
}

// frozenChapters are the fields of a correction: those of the last version with their titles as they were, each a text of its own.
func frozenChapters(c *child, base *learningv1.StoredYearReport, admins []person) []*chapter {
	who := c.answersFor(admins)
	var out []*chapter
	for _, s := range base.GetSections() {
		ch := &chapter{id: s.GetSectionId(), title: s.GetTitle()}
		for _, x := range s.GetFields() {
			f := &field{key: fieldKey{x.GetBlockId(), x.GetItemId(), partOf(x.GetPart())}, responsible: who,
				block: &block{id: x.GetBlockId(), kind: kindFrozen, name: x.GetName(), heading: x.GetHeading(), maxLength: int(x.GetMaxLength()), extra: x.GetExtra(), optional: x.GetOptional() && !x.GetOpen(), runsOn: x.GetRunsOn(), grouped: x.GetGrouped()}}
			f.saved = c.report.fields[f.key]
			f.compute(nil, facts{})
			ch.fields = append(ch.fields, f)
		}
		out = append(out, ch)
	}
	return out
}

// school is what a finished report copies of the school.
type school struct {
	settings.School
	accent  uint32
	logo    image.Image
	logoSHA string
}

func loadSchool(ctx context.Context, db settings.DB) (school, error) {
	out := school{}
	var err error
	if out.School, err = settings.ReadSchool(ctx, db); err != nil {
		return out, err
	}
	css, err := settings.ThemeCSS(ctx, db)
	if err != nil {
		return out, err
	}
	r, g, b := settings.PrimaryRGB(css)
	for _, c := range []float64{r, g, b} {
		out.accent = out.accent<<8 | uint32(math.Round(c*255))
	}
	if out.logo, err = settings.LogoImage(ctx, db); err != nil || out.logo == nil {
		return out, err
	}
	sum := sha256.Sum256(pdf.SmallLogo(out.logo))
	out.logoSHA = hex.EncodeToString(sum[:])
	return out, nil
}

// freeze is the content of the report as it stands.
func (v *view) freeze(s school) *learningv1.StoredYearReport {
	t, c := v.template, v.child
	out := &learningv1.StoredYearReport{Title: t.title + " " + c.name(), TemplateTitle: t.title, YearName: v.year.name, Language: string(t.language), SchoolName: s.Name,
		ClassName: c.class, CoachName: c.coach.name, Mark: settings.Initials(s.School), Accent: s.accent, LogoSha256: s.logoSHA}
	if c.report.correcting() {
		// The title and the language stay those of the version that is corrected, whatever the template says now.
		last, _ := c.report.last()
		out.TemplateTitle, out.Language = last.content.GetTemplateTitle(), last.content.GetLanguage()
		out.Title = out.TemplateTitle + " " + c.name()
	}
	if out.Overview, out.End = v.overview, v.end.stored; c.report.correcting() {
		last, _ := c.report.last()
		out.Overview = last.content.GetOverview()
	}
	for _, ch := range v.chapters {
		sec := &learningv1.StoredYearReportSection{SectionId: ch.id, Title: ch.title}
		for _, f := range ch.fields {
			if f.aside {
				continue
			}
			b := f.block
			x := &learningv1.StoredYearReportField{BlockId: b.id, ItemId: f.key.item, Part: f.key.part, Name: f.name(), Heading: b.heading, Text: plain(f.spans),
				RunsOn: b.kind == kindSentence || b.runsOn || b.ofModules(), Omitted: f.state == omitted, MaxLength: int32(f.limit()),
				Extra: b.kind == kindExtra || b.extra, Optional: f.optional() || b.kind == kindStandard || f.key.part == partOpening || f.state == empty, Open: f.state == open, Grouped: b.ofModules() || b.grouped}
			// A corrected text keeps the heading it was finished with; the first of a block lost none.
			if f.title != "" {
				x.Heading = f.title // one subject among several is always named
			}
			if n := len(sec.Fields); b.kind != kindFrozen && x.Grouped && n > 0 && sec.Fields[n-1].GetBlockId() == b.id && (f.title == "" || sec.Fields[n-1].GetItemId() == f.key.item) {
				x.Heading = "" // the heading of the block stands above its first module
			}
			sec.Fields = append(sec.Fields, x)
		}
		out.Sections = append(out.Sections, sec)
	}
	return out
}

// checksum is the SHA-256 of a content, and its bytes as they are stored.
func checksum(content *learningv1.StoredYearReport) (raw []byte, sum string, err error) {
	raw, err = proto.MarshalOptions{Deterministic: true}.Marshal(content)
	if err != nil {
		return nil, "", err
	}
	h := sha256.Sum256(raw)
	return raw, hex.EncodeToString(h[:]), nil
}

// readText is a content as it is read: sentences that follow each other run on in one paragraph, everything else begins a new one, and what
// is empty or left out is not there. A section without a text goes with its title.
func readText(content *learningv1.StoredYearReport) []*learningv1.YearReportTextSection {
	var out []*learningv1.YearReportTextSection
	for _, s := range content.GetSections() {
		sec := &learningv1.YearReportTextSection{Title: s.GetTitle()}
		var before *learningv1.StoredYearReportField // the one printed last
		heading := map[string]string{}               // of a block whose first part is empty
		for _, f := range s.GetFields() {
			h := f.GetHeading()
			if f.GetText() == "" {
				if f.GetGrouped() && h != "" {
					heading[f.GetBlockId()] = h
				}
				continue
			}
			if h == "" {
				h = heading[f.GetBlockId()]
			}
			delete(heading, f.GetBlockId())
			if n := len(sec.Paragraphs); h == "" && continues(before, f) {
				sec.Paragraphs[n-1].Text += " " + f.GetText()
			} else {
				sec.Paragraphs = append(sec.Paragraphs, &learningv1.YearReportParagraph{Heading: h, Text: f.GetText()})
			}
			before = f
		}
		if len(sec.Paragraphs) > 0 {
			out = append(out, sec)
		}
	}
	return out
}

// continues reports whether a text goes on in the paragraph of the one before it: the sentences of lists, and the parts of one module.
func continues(before, f *learningv1.StoredYearReportField) bool {
	if before == nil || !before.GetRunsOn() || !f.GetRunsOn() || before.GetGrouped() != f.GetGrouped() {
		return false
	}
	return !f.GetGrouped() || (before.GetBlockId() == f.GetBlockId() && before.GetItemId() == f.GetItemId())
}

// earlierRead is the version before n that a family could read last: what a corrected report says it replaces. A version that was taken back
// before its day has none and is never mentioned.
func earlierRead(all []version, n int) (version, bool) {
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].number < n && all[i].visible != nil {
			return all[i], true
		}
	}
	return version{}, false
}

var errFinished = status.Error(codes.FailedPrecondition, "finished")

// localeOf is the language of a finished report.
func localeOf(c *learningv1.StoredYearReport) i18n.Locale { return i18n.Parse(c.GetLanguage()) }
