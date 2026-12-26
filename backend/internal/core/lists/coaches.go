package lists

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The coach list *Mein Coach ist:* (REQ-CUST-GOV-065, slice 9B.7; UJ-17.S128, S129, E128, E129): the children of a school year under their coach. It
// holds first names, initials and classes, so its printout can hang on a wall. A coach is changed by people.MoveCoach.

// CoachChild is a child of the coach list. Name is her first name with the initial of her last name, or the whole last name where two children of a class
// would read the same.
type CoachChild struct {
	people.ListedStudent
	Name string
}

// Coach is a heading of the list: her first name, with the initial of the last name where two coaches of the list share it.
type Coach struct {
	people.CoachPlaces
	Heading string
}

func initial(name string) string {
	for _, r := range name {
		return " " + string(r) + "."
	}
	return ""
}

// Coaches is the coach list of the year: the coaches by first name, the children by class and then first name. With choice also those who could be a coach
// are there.
func (r Reader) Coaches(ctx context.Context, db people.Querier, v Viewer, y Year, choice bool) ([]Coach, []CoachChild, Seen, error) {
	if y.ID == "" {
		return nil, nil, Seen{}, nil
	}
	seen, err := r.ofYear(ctx, db, y, v, authz.ActionCoachList)
	if err != nil {
		return nil, nil, seen, err
	}
	names := people.ShortNames(seen.List)
	children := make([]CoachChild, len(seen.List))
	for i, s := range seen.List {
		children[i] = CoachChild{ListedStudent: s, Name: names[s.ID]}
	}
	// EnrolledStudents sorts by last name; the stable sort keeps that among equal first names.
	slices.SortStableFunc(children, func(a, b CoachChild) int {
		return cmp.Or(people.Naturally(a.ClassName, b.ClassName), strings.Compare(strings.ToLower(a.FirstName), strings.ToLower(b.FirstName)))
	})
	places, err := r.coachesOf(ctx, db, y, seen.List, choice)
	if err != nil {
		return nil, nil, seen, err
	}
	shared := map[string]int{}
	for _, p := range places {
		shared[strings.ToLower(p.FirstName)]++
	}
	coaches := make([]Coach, len(places))
	for i, p := range places {
		coaches[i] = Coach{CoachPlaces: p, Heading: p.FirstName}
		if shared[strings.ToLower(p.FirstName)] > 1 {
			coaches[i].Heading += initial(p.LastName)
		}
	}
	return coaches, children, seen, nil
}

// GetCoachList reads the coach list. See the contract in lists.proto.
func (s *Service) GetCoachList(req *corev1.GetCoachListRequest, stream grpc.ServerStreamingServer[corev1.GetCoachListResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionCoachList)
	if err != nil {
		return err
	}
	var list []CoachChild
	lastNames := map[string]string{}
	first := &corev1.GetCoachListResponse{}
	if err := s.read(ctx, func(tx pgx.Tx, r Reader) error {
		years, err := r.Years(ctx, tx, viewer(p), yearparts.Coaches)
		if err != nil {
			return err
		}
		y, err := yearOf(years, req.GetYearId())
		if err != nil {
			return err
		}
		for _, x := range years {
			first.Years = append(first.Years, &corev1.ListPlace{Id: x.ID, Name: x.Name})
			if x.Prepared {
				first.PreparedYearId = x.ID
			}
		}
		first.YearId = y.ID
		// The office changes a coach in the running year (people.MoveCoach) and in the one in preparation (schoolyear.SaveStudents); a former one is over.
		first.CanChange = (y.Running || y.Prepared) && authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPeople)
		coaches, children, seen, err := r.Coaches(ctx, tx, viewer(p), y, first.CanChange)
		if err != nil {
			return err
		}
		list = children
		// The last name is for whoever reads it on the class list too, child by child; the care staff have no such list and search by the initial.
		if y.ID != "" {
			full, err := r.ofYear(ctx, tx, y, viewer(p), authz.ActionContactLists)
			if err != nil {
				return err
			}
			for _, x := range full.List {
				lastNames[x.ID] = x.LastName
			}
		}
		for _, c := range coaches {
			first.Coaches = append(first.Coaches, &corev1.ListCoach{UserId: c.UserID, Heading: c.Heading, Name: c.FirstName + " " + c.LastName, SiteIds: c.Sites,
				MayCoach: c.MayCoach})
		}
		first.Head, err = r.head(ctx, tx, p.UserID, ListCoaches, seen)
		return err
	}); err != nil {
		return s.done("the coach list", err)
	}
	piece := first
	for {
		n := min(childrenPerPiece, len(list))
		for _, c := range list[:n] {
			piece.Children = append(piece.Children, &corev1.CoachListChild{StudentId: c.ID, Name: c.Name, ClassName: c.ClassName, SiteId: c.SiteID, LevelId: c.LevelID,
				CoachUserId: c.CoachID, LastName: lastNames[c.ID]})
		}
		if err := stream.Send(piece); err != nil {
			return err
		}
		if list = list[n:]; len(list) == 0 {
			return nil
		}
		piece = &corev1.GetCoachListResponse{}
	}
}

// ExportCoachListPdf sends the coach list as a PDF for the wall. See the contract in lists.proto.
func (s *Service) ExportCoachListPdf(req *corev1.ExportCoachListPdfRequest, stream grpc.ServerStreamingServer[corev1.ExportCoachListPdfResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionCoachList)
	if err != nil {
		return err
	}
	if req.GetCoachUserId() != "" && !isUUID(req.GetCoachUserId()) {
		return invalid("coach_user_id")
	}
	search, err := ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	var name string
	data, err := s.export(ctx, p, audit.CoachListPrinted, "coach_list_pdf", func(tx pgx.Tx, r Reader, look Look) ([]byte, Export, error) {
		what := Export{search: search}
		var err error
		if what.Site, err = place(ctx, tx, "site", req.GetSiteId(), false); err != nil {
			return nil, what, err
		}
		if what.Level, err = place(ctx, tx, "level", req.GetLevelId(), false); err != nil {
			return nil, what, err
		}
		years, err := r.Years(ctx, tx, viewer(p), yearparts.Coaches)
		if err != nil {
			return nil, what, err
		}
		y, err := yearOf(years, req.GetYearId())
		if err != nil {
			return nil, what, err
		}
		what.Year, what.prepared = y.Name, y.Prepared
		coaches, children, seen, err := r.Coaches(ctx, tx, viewer(p), y, false)
		if err != nil {
			return nil, what, err
		}
		sites, levels, err := places(ctx, tx, seen.List)
		if err != nil {
			return nil, what, err
		}
		what.bySite, what.byLevel = len(sites) > 1, len(levels) > 1
		of := map[string][]CoachChild{}
		for _, c := range children {
			if c.CoachID == "" || (req.GetSiteId() != "" && c.SiteID != req.GetSiteId()) || (req.GetLevelId() != "" && c.LevelID != req.GetLevelId()) {
				continue
			}
			what.Of++
			if (req.GetCoachUserId() == "" || c.CoachID == req.GetCoachUserId()) && search.Has(c.ID) {
				what.Children++
				of[c.CoachID] = append(of[c.CoachID], c)
			}
		}
		if what.Children == 0 {
			return nil, what, invalid("coach_user_id")
		}
		name = look.t(i18n.ListCoachesFile, nil) + "-" + inFile(y.Name) + ".pdf"
		return look.coaches(coaches, of, what, req.GetPagePerCoach()), what, nil
	})
	if err != nil {
		return s.done("exporting the coach list", err)
	}
	return Pieces(data, func(b []byte) error {
		return stream.Send(&corev1.ExportCoachListPdfResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// coaches renders the coach list for a wall: each coach as a wide heading in the colour of the school, below it her children in two columns, read from a step
// away. With paged each coach begins on a page of her own.
func (l Look) coaches(coaches []Coach, of map[string][]CoachChild, what Export, paged bool) []byte {
	const band, lead, size, gap = 26.0, 19.0, 13.0, 14.0
	lh := l.Letterhead()
	title := l.t(i18n.ListCoachesTitle, nil)
	line := strings.Join(slices.DeleteFunc([]string{l.School.Name, what.Year, l.asOf(what), l.narrowed(what), what.search.Line(l.Locale)},
		func(s string) bool { return s == "" }), " · ")
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	turn := func(titled bool) {
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if titled {
			y = l.titled(page, title, line, lh)
		}
	}
	half := (listWidth - gap) / 2
	for _, c := range coaches {
		children := of[c.UserID]
		if len(children) == 0 {
			continue
		}
		// A heading keeps three rows of its children, or all when there are fewer.
		rows := (len(children) + 1) / 2
		if page == nil || paged {
			turn(true)
		} else if y-band-6-float64(min(rows, 3))*lead < pdf.Margin {
			turn(false)
		}
		heading := func() {
			page.Fill(lh.Accent, pdf.Margin, y-band, listWidth, band)
			page.TextColoured(pdf.RGB{R: 1, G: 1, B: 1}, true, 17, pdf.Margin+10, y-band+8, listWidth-20, c.Heading)
			y -= band + 6
		}
		heading()
		// The rows are read down the first column, then the second, within what fits on the page.
		for len(children) > 0 {
			fit := max(1, int((y-pdf.Margin)/lead))
			n := min((len(children)+1)/2, fit)
			for i, x := range children[:min(2*n, len(children))] {
				left, top := pdf.Margin+4, y-float64(i%n+1)*lead+5
				if i >= n {
					left += half + gap
				}
				room := half - 8
				page.TextIn(true, size, left, top, room, x.Name)
				used := min(room, pdf.Measure(x.Name, size, true)) + 7
				page.TextColoured(pdf.RGB{R: .35, G: .35, B: .35}, false, size-3, left+used, top, room-used, x.ClassName)
			}
			y -= float64(n) * lead
			if children = children[min(2*n, len(children)):]; len(children) > 0 {
				turn(false)
				heading()
			}
		}
		y -= gap
	}
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
