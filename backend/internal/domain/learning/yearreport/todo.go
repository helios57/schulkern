package yearreport

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// *Noch offen*: what a teacher writes about her modules and offerings, across the reports of the school year (slice 6B.4; board YearReportTodo;
// UJ-02.S84, S85). The fields are the ones of the reports; this is another way to them, by offering instead of by child.

// ListOpenFields lists the caller's fields of modules and offerings.
func (s *Reports) ListOpenFields(ctx context.Context, req *learningv1.ListOpenFieldsRequest) (*learningv1.ListOpenFieldsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetAcademicYearId() != "" && !isUUID(req.GetAcademicYearId()) {
		return nil, bad("academic_year_id")
	}
	out := &learningv1.ListOpenFieldsResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, req.GetAcademicYearId(), today)
		if err != nil || !ok {
			return err
		}
		out.AcademicYearId, out.YearName = y.id, y.name
		children, err := loadChildren(ctx, tx, today, y, nil)
		if err != nil {
			return err
		}
		groups := map[string]*learningv1.YearReportFieldGroup{}
		opened := false
		if err := s.fieldsOf(ctx, tx, now, y, children, p.UserID, func(v *view, f *field, lead string) {
			t, c := v.template, v.child
			if today.Before(t.opensOn) {
				if out.OpensOn == nil || iso(t.opensOn) < iso(sawDay(out.OpensOn, today)) {
					out.OpensOn = dateProto(t.opensOn)
				}
				return
			}
			opened = true
			id, module := f.key.block+f.key.item, ""
			if f.block.perModule() {
				id, module = f.key.item, f.key.item
			}
			g := groups[id]
			if g == nil {
				g = &learningv1.YearReportFieldGroup{Title: f.name(), ModuleId: module, Guide: t.guide, Language: string(t.language)}
				groups[id], out.Groups = g, append(out.Groups, g)
			}
			switch f.key.part {
			case partGeneral:
				if g.General == nil {
					g.General = generalProto(f.modules[0].General)
				}
			case partText, partPersonal:
				g.Children = append(g.Children, &learningv1.YearReportFieldChild{StudentId: c.id, Name: c.name(), ClassName: c.class, Lead: lead, Field: v.fieldProto(f, v.school, p.UserID)})
			}
		}); err != nil {
			return err
		}
		if opened {
			out.OpensOn = nil
		}
		slices.SortStableFunc(out.Groups, func(a, b *learningv1.YearReportFieldGroup) int { return strings.Compare(a.Title, b.Title) })
		return nil
	})
	if err != nil {
		return nil, s.done("listing the open fields", err)
	}
	return out, nil
}

// fieldsOf goes through the fields of modules, and those of one child, that a person is responsible for in the reports that are written: what
// *Noch offen* lists, and who may write a description. lead is the opening sentence of the field.
func (s *Reports) fieldsOf(ctx context.Context, tx pgx.Tx, now time.Time, y year, children []*child, userID string, do func(v *view, f *field, lead string)) error {
	today := dayOf(now)
	var ids []string
	for _, c := range children {
		if c.templateID != "" && !slices.Contains(ids, c.templateID) {
			ids = append(ids, c.templateID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	templates, err := loadTemplates(ctx, tx, now, ids)
	if err != nil {
		return err
	}
	if err := s.attended(ctx, tx, now, y, templates, children); err != nil {
		return err
	}
	school, err := settings.ReadSchool(ctx, tx)
	if err != nil {
		return err
	}
	for _, c := range children {
		t := templates[c.templateID]
		if t == nil || (len(c.placed) == 0 && !c.hasExtras()) || today.After(t.yearLast) || c.leftOn != nil {
			continue
		}
		v := &view{year: y, template: t, child: c, school: school.Name}
		lead := map[fieldKey]string{}
		for _, ch := range render(t, c, school.Name, nil) {
			for _, f := range ch.fields {
				at := fieldKey{f.key.block, f.key.item, partText}
				if f.key.part == partOpening {
					lead[at] = plain(f.spans)
				}
				if (len(f.modules) > 0 || f.block.kind == kindExtra) && slices.ContainsFunc(f.responsible, func(x person) bool { return x.id == userID }) {
					do(v, f, lead[at])
				}
			}
		}
	}
	return nil
}

// describes reports whether a person may write the description of a module: who teaches it, the school admin, and whoever *Noch offen* asks for it
// because no teacher of it is left.
func (s *Reports) describes(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, moduleID string) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	taught, err := s.People.OfferingTexts().TaughtIn(ctx, tx, now, y.id, p.UserID)
	if err != nil || taught[moduleID] {
		return err == nil, err
	}
	children, err := loadChildren(ctx, tx, dayOf(now), y, nil)
	if err != nil {
		return false, err
	}
	asked := false
	err = s.fieldsOf(ctx, tx, now, y, children, p.UserID, func(v *view, f *field, _ string) {
		asked = asked || (f.key.part == partGeneral && f.key.item == moduleID && !dayOf(now).Before(v.template.opensOn))
	})
	return asked, err
}

// hasExtras reports whether the report is written and has fields that stand only in it.
func (c *child) hasExtras() bool {
	return c.report != nil && len(c.report.extras) > 0 && !c.report.correcting() && !c.report.finished()
}

func generalProto(g people.YearText) *learningv1.YearReportGeneral {
	out := &learningv1.YearReportGeneral{Text: g.Draft, Draft: g.Text == nil, UpdatedByName: g.By, RowVersion: g.Version}
	if g.Text != nil {
		out.Text = *g.Text
	}
	if g.Version > 0 {
		out.UpdatedAt = timestamppb.New(g.At)
	}
	return out
}

// SaveGeneralDescription saves the description of an offering for every report of the school year.
func (s *Reports) SaveGeneralDescription(ctx context.Context, req *learningv1.SaveGeneralDescriptionRequest) (*learningv1.SaveGeneralDescriptionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	for name, id := range map[string]string{"module_id": req.GetModuleId(), "academic_year_id": req.GetAcademicYearId()} {
		if !isUUID(id) {
			return nil, bad(name)
		}
	}
	text := strings.TrimSpace(req.GetText())
	if n := utf8.RuneCountInString(text); n > maxText {
		return nil, bad("too_long:" + strconv.Itoa(n) + ":" + strconv.Itoa(maxText))
	}
	out := &learningv1.SaveGeneralDescriptionResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveGeneralDescription", out, func(tx pgx.Tx, now time.Time) error {
		texts := s.People.OfferingTexts()
		if texts == nil {
			return status.Error(codes.FailedPrecondition, "no_modules")
		}
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, req.GetAcademicYearId(), today)
		if err != nil {
			return err
		}
		if ok {
			if may, err := s.describes(ctx, tx, now, p, y, req.GetModuleId()); err != nil {
				return err
			} else if !may {
				return status.Error(codes.PermissionDenied, "offering")
			}
		}
		if !ok || today.After(y.last) {
			return status.Error(codes.FailedPrecondition, "year_over")
		}
		out.SavedAt = stamp(now)
		if out.RowVersion, err = texts.SaveGeneral(ctx, tx, now, p.UserID, req.GetModuleId(), y.id, text, req.GetRowVersion()); errors.Is(err, people.ErrTextStale) {
			return errStale
		} else if err != nil {
			return err
		}
		return s.generalChanged(ctx, tx, now, y, req.GetModuleId())
	})
	if err != nil {
		return nil, s.done("saving a description", err)
	}
	return out, nil
}

// generalChanged tells the open reports in which the description of a module stands.
func (s *Reports) generalChanged(ctx context.Context, tx pgx.Tx, now time.Time, y year, moduleID string) error {
	children, err := loadChildren(ctx, tx, dayOf(now), y, nil)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(children))
	for _, c := range children {
		ids = append(ids, c.templateID)
	}
	slices.Sort(ids)
	templates, err := loadTemplates(ctx, tx, now, slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return id == "" }))
	if err != nil {
		return err
	}
	if err := s.attended(ctx, tx, now, y, templates, children); err != nil {
		return err
	}
	for _, c := range children {
		for block, modules := range c.placed {
			b, _ := templates[c.templateID].block(block)
			if !b.perModule() || !slices.ContainsFunc(modules, func(m people.AttendedModule) bool { return m.ID == moduleID }) {
				continue
			}
			version := now.UnixMilli()
			if c.report != nil {
				version = c.report.version
			}
			if err := reportChanged(ctx, tx, now, c.templateID, c.id, y.id, version); err != nil {
				return err
			}
		}
	}
	return nil
}
