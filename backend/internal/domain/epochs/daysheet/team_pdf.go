package daysheet

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// GetTeamDayPdf is the view as an A4 PDF in the language of the reader. See the contract in teamday.proto.
func (s *TeamService) GetTeamDayPdf(ctx context.Context, req *epochsv1.GetTeamDayPdfRequest) (*epochsv1.GetTeamDayPdfResponse, error) {
	out := &epochsv1.GetTeamDayPdfResponse{}
	ask := req.GetDay()
	if ask == nil {
		ask = &epochsv1.GetTeamDayRequest{}
	}
	err := s.day(ctx, ask, func(tx pgx.Tx, now time.Time, t *team) error {
		if t == nil {
			return command.Missing("epoch")
		}
		pc, err := printouts.LoadContext(ctx, tx, t.reader.UserID, now)
		if err != nil {
			return err
		}
		data, err := printouts.TeamSheet(pc, t.sheetOf(pc.Locale))
		if err != nil {
			return err
		}
		if len(data) > maxFile {
			return command.Refused("too_large")
		}
		out.File = &epochsv1.ExportFile{FileName: "tagblatt-team-" + dateText(t.date) + ".pdf", ContentType: "application/pdf", Data: data, Rows: int32(len(t.rows))}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sheetOf is the page as the PDF draws it.
func (t *team) sheetOf(l i18n.Locale) printouts.TeamSheetData {
	d := printouts.TeamSheetData{Epoch: t.epoch.Number, Weekday: t.weekday, Date: t.date, Notes: t.note.text}
	for _, x := range t.sites {
		if x.Id == t.site && len(t.sites) > 1 {
			d.Site = x.Name
		}
	}
	for _, x := range t.levels {
		if x.Id == t.level {
			d.Level = x.Name
		}
	}
	for _, w := range t.windows {
		d.Windows = append(d.Windows, printouts.SheetWindow{Number: w.Number, Start: w.Start, End: w.End, Fixed: w.Fixed, Label: w.Label})
	}
	for _, id := range t.rows {
		if t.present(id) {
			d.Present++
		}
		p := t.person(id)
		row := printouts.TeamSheetRow{Name: p.Name}
		for _, c := range p.Cells {
			cell := printouts.TeamSheetCell{Place: c.Place}
			switch c.State {
			case epochsv1.TeamBlockState_TEAM_BLOCK_STATE_UNSPECIFIED:
				cell.Kind = printouts.TeamUnknown
			case epochsv1.TeamBlockState_TEAM_BLOCK_STATE_OFF:
				cell.Kind = printouts.TeamOff
			case epochsv1.TeamBlockState_TEAM_BLOCK_STATE_ELSEWHERE:
				cell.Kind = printouts.TeamElsewhere
			case epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY:
				cell.Kind = printouts.TeamAbsent
			}
			for _, x := range c.Duties {
				cell.Duties = append(cell.Duties, printouts.TeamSheetDuty{Lines: dutyLines(l, x), Colour: x.Colour, Grey: x.Elsewhere || x.SubstituteId != "" && !x.Substitute, Open: x.Open})
			}
			row.Cells = append(row.Cells, cell)
		}
		for _, r := range p.Reminders {
			text := r.StartsAt + " " + r.Title
			if r.Duty != nil {
				for i, line := range dutyLines(l, r.Duty) {
					if i > 0 {
						text += ", "
					}
					text += line
				}
			}
			for i, name := range r.With {
				if i == 0 {
					text += " " + i18n.T(l, i18n.TeamSheetWith, map[string]string{"name": name})
				} else {
					text += ", " + name
				}
			}
			row.Reminders = append(row.Reminders, text)
		}
		if p.Note != "" {
			row.Reminders = append(row.Reminders, p.Note)
		}
		d.Rows = append(d.Rows, row)
	}
	return d
}

// dutyLines are the lines of an offering or a coaching: what it is, the children, who stands in, that it is open.
func dutyLines(l i18n.Locale, x *epochsv1.TeamDuty) []string {
	what := x.Title
	if x.Coaching {
		what = i18n.T(l, i18n.TeamSheetCoaching, nil)
	}
	if x.Unnamed {
		what = i18n.T(l, i18n.TeamSheetOffering, nil)
	}
	if x.Substitute {
		what += " " + i18n.T(l, i18n.TeamSheetSub, nil)
	}
	lines := []string{what}
	if x.Coaching {
		lines = append(lines, x.Children...)
	}
	if x.SubstitutedBy != "" {
		lines = append(lines, i18n.T(l, i18n.TeamSheetBy, map[string]string{"name": x.SubstitutedBy}))
	}
	if x.Open {
		lines = append(lines, i18n.T(l, i18n.TeamSheetOpen, nil))
	}
	return lines
}
