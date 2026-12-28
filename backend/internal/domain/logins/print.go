package logins

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// slipFile is the name of the file: it names nobody, since it stays in the list of downloads.
const slipFile = "zugangsdaten.pdf"

// PrintLogins makes the slip of one child, or of every child of a class.
func (s *Service) PrintLogins(ctx context.Context, req *loginsv1.PrintLoginsRequest) (*loginsv1.PrintLoginsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	class := req.GetClassId() != ""
	switch {
	case class && (req.GetStudentId() != "" || !command.IsUUID(req.GetClassId())):
		return nil, command.Invalid("class_id")
	case !class && !command.IsUUID(req.GetStudentId()):
		return nil, command.Invalid("student_id")
	case class && p.Roles&authz.Office == 0:
		// The pile of a whole class is the office's alone: nobody else takes the logins of many children in one go.
		return nil, command.Denied("class")
	}
	out := &loginsv1.PrintLoginsResponse{ContentType: "application/pdf", FileName: slipFile}
	if err := s.uncover(ctx, "printing the slips", func(tx pgx.Tx, now time.Time) error {
		children, err := s.printed(ctx, tx, now, p, req)
		if err != nil {
			return err
		}
		if err := confirmed(ctx, tx, p, now); err != nil {
			return err
		}
		services, err := readServices(ctx, tx, "", "")
		if err != nil {
			return err
		}
		logins, err := readLogins(ctx, tx, "", children...)
		if err != nil {
			return err
		}
		var pages []*pdf.Page
		for _, c := range children {
			if class && !c.staff {
				out.Barred = append(out.Barred, c.name()) // somebody else prints hers
				continue
			}
			parts, err := s.partsOf(ctx, tx, now, c, services, logins)
			if err != nil {
				return err
			}
			if len(parts) == 0 {
				out.Without = append(out.Without, c.name())
				continue
			}
			pages = append(pages, slip(i18n.Parse(c.locale), c.name(), parts)...)
			var names []string
			for _, x := range parts {
				names = append(names, x.name)
			}
			if err := noteRead(ctx, tx, now, p, actionPrinted, c, names...); err != nil {
				return err
			}
		}
		if len(pages) == 0 {
			return command.Missing("login")
		}
		out.Data = pdf.Compose(pages)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// printed are the children of the request: the one child, whose slip the caller may have, or those who are in the class now.
func (s *Service) printed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *loginsv1.PrintLoginsRequest) ([]child, error) {
	if req.GetClassId() == "" {
		c, err := s.one(ctx, tx, now, p, req.GetStudentId())
		if err == nil && !c.prints() {
			err = errDenied
		}
		return []child{c}, err
	}
	children, err := s.children(ctx, tx, now, p)
	kept := people.KeptBack(ctx) // the answer names whom somebody else prints, but nobody kept from the caller (REQ-CUST-SAFE-012)
	return slices.DeleteFunc(children, func(c child) bool {
		return c.classID != req.GetClassId() || c.leftOn != nil || slices.Contains(kept, c.id)
	}), err
}

// part is a service on a slip with its lines.
type part struct {
	name, address string
	lines         []line
}

type line struct {
	label, value string
	unreadable   bool
}

// partsOf opens what stands on the slip of a child.
func (s *Service) partsOf(ctx context.Context, tx pgx.Tx, now time.Time, c child, services []service, logins stored) ([]part, error) {
	var out []part
	for _, x := range services {
		held := logins.of(c.id, x.id).values
		if len(held) == 0 {
			continue
		}
		pt := part{name: x.name, address: x.address}
		for _, f := range x.fields {
			if held[f.id] == nil {
				continue
			}
			text, ok, err := s.openLoud(ctx, tx, now, c.id, x.id, f.id, held[f.id])
			if err != nil {
				return nil, err
			}
			pt.lines = append(pt.lines, line{f.name, text, !ok})
		}
		out = append(out, pt)
	}
	return out, nil
}

// The geometry of a slip (points). A value is set in a fixed pitch, so that a child tells l, I and 1 apart.
const (
	slipName    = 20.0
	slipService = 13.0
	slipSmall   = 9.5
	slipLabel   = 14.0
	slipValue   = 13.0
	slipLine    = 18.0
	slipGap     = 15.0
)

// slip draws the pages of one child: her name and her logins, nothing else. The name of a field stands above its value. Whatever is too long for its
// line goes on in the next one; nothing is ever cut.
func slip(l i18n.Locale, name string, parts []part) []*pdf.Page {
	const width = pdf.PageWidth - 2*pdf.Margin
	var pages []*pdf.Page
	var p *pdf.Page
	var y, top float64
	next := func() {
		p = pdf.NewPage()
		pages = append(pages, p)
		y = pdf.PageHeight - pdf.Margin - slipName
		for i, ln := range pdf.Wrap(name, width, slipName, true, 0) {
			if i > 0 {
				y -= slipName + 4
			}
			p.Text(true, slipName, pdf.Margin, y, ln)
		}
		y -= slipLine
		p.Text(false, 11, pdf.Margin, y, i18n.T(l, i18n.LoginSlipTitle, nil))
		y -= 2 * slipGap
		top = y
	}
	// room starts a new page when the next h points do not fit.
	room := func(h float64) {
		if y < top && y-h < pdf.Margin {
			next()
		}
	}
	next()
	for _, x := range parts {
		title, address := pdf.Wrap(x.name, width, slipService, true, 0), []string(nil)
		if x.address != "" {
			address = pdf.Wrap(x.address, width, slipSmall, false, 0)
		}
		height := 2*slipLine + slipLabel*float64(len(title)-1+len(address))
		for _, ln := range x.lines {
			height += slipLabel*float64(len(pdf.Wrap(ln.label, width, slipSmall, false, 0))) + slipLine*float64(len(pdf.MonoLines(ln.value, width, slipValue)))
		}
		room(height) // a service stands on one page
		p.Line(pdf.Margin, y+slipService+4, pdf.PageWidth-pdf.Margin, y+slipService+4, 0.5)
		for i, ln := range title {
			if i > 0 {
				y -= slipLabel
			}
			p.Text(true, slipService, pdf.Margin, y, ln)
		}
		for _, ln := range address {
			y -= slipLabel
			p.Text(false, slipSmall, pdf.Margin, y, ln)
		}
		y -= slipLine
		for _, ln := range x.lines {
			for _, label := range pdf.Wrap(ln.label, width, slipSmall, false, 0) {
				room(slipLabel)
				p.Text(false, slipSmall, pdf.Margin, y, label)
				y -= slipLabel
			}
			for _, v := range pdf.MonoLines(ln.value, width, slipValue) {
				room(0)
				if ln.unreadable {
					p.Text(false, 11, pdf.Margin, y, i18n.T(l, i18n.LoginSlipUnreadable, nil))
				} else {
					p.Mono(slipValue, pdf.Margin, y, v)
				}
				y -= slipLine
			}
		}
		y -= slipGap
	}
	return pages
}
