package familyform

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The form as a sheet to fill in by hand (REQ-CUST-GOV-082, UJ-17.S192): A4 portrait, in the language of the guardian whose form it is, with what the school has or
// what waits for the office, room to write beside it, and the date with the signature that the button in the portal takes the place of.

// PrintFamilyForm sends the sheet. See the contract in family_form.proto.
func (s *Service) PrintFamilyForm(req *corev1.PrintFamilyFormRequest, stream grpc.ServerStreamingServer[corev1.PrintFamilyFormResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return err
	}
	x := sheet{}
	err = s.logged(ctx, "printing a form", func(tx pgx.Tx, now time.Time) error {
		w, err := s.filler(ctx, tx, now, p, student, req.GetForUserId())
		if err != nil {
			return err
		}
		if x.look, err = lists.ReadLook(ctx, tx, now, w.user); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT s.first_name || ' ' || s.last_name, u.first_name || ' ' || u.last_name, (SELECT deadline FROM family_form_open o WHERE o.student_id = s.student_id)
			FROM students s, users u WHERE s.student_id = $1::uuid AND u.user_id = $2::uuid`, student, w.user).Scan(&x.child, &x.guardian, &x.deadline); err != nil {
			return err
		}
		if x.form, err = s.form(ctx, tx, now, w, student); err != nil {
			return err
		}
		return sawAll(ctx, tx, now, p, student, slices.Concat(x.form.items...))
	})
	if err != nil {
		return err
	}
	name := x.t("file", "") + "-" + lists.FileWord(x.child) + "-" + x.look.Now.Format(time.DateOnly) + ".pdf"
	return lists.Pieces(x.render(), func(b []byte) error {
		err := stream.Send(&corev1.PrintFamilyFormResponse{FileName: name, Data: b})
		name = ""
		return err
	})
}

// sheet is the form on paper.
type sheet struct {
	look            lists.Look
	child, guardian string
	deadline        *time.Time
	form            form

	head  pdf.Letterhead
	pages []*pdf.Page
	page  *pdf.Page
	y     float64
}

const (
	paperSize  = 10.0
	paperLead  = 13.0
	paperWrite = 20.0 // the height of a line to write on
	paperFoot  = 48.0
	paperWidth = pdf.PageWidth - 2*pdf.Margin
	paperTick  = 9.0
)

// t is a text of the sheet; value fills in "{name}", "{date}" and "{value}".
func (x *sheet) t(key, value string) string {
	return i18n.T(x.look.Locale, i18n.FormPaper(key), map[string]string{"name": value, "date": value, "value": value})
}

func (x *sheet) render() []byte {
	x.head = x.look.Letterhead()
	x.turn()
	sub := []string{x.look.School.Name, x.t("for", x.guardian)}
	x.y = x.page.Header(x.t("title.of", x.child), strings.Join(sub, " · "), x.head)
	if x.deadline != nil {
		x.text(true, 0, x.t("back", x.deadline.Format(dayShown)))
	}
	x.text(false, 0, x.t("lead", ""))
	for i, sec := range x.form.sections {
		x.section(sec, x.form.items[i])
	}
	x.need(4*paperLead + 2*paperWrite)
	x.y -= paperLead
	x.text(false, 0, x.t("right", ""))
	x.y -= paperWrite
	x.page.Line(pdf.Margin, x.y, pdf.Margin+paperWidth*.6, x.y, .6)
	x.text(false, 0, x.t("signature", ""))
	for i, p := range x.pages {
		p.Footer(x.head, i+1, len(x.pages))
	}
	return pdf.Compose(x.pages)
}

func (x *sheet) turn() {
	x.page = pdf.NewPage()
	x.pages, x.y = append(x.pages, x.page), pdf.PageHeight-pdf.Margin
}

// need begins a new page when less than the height is left.
func (x *sheet) need(height float64) {
	if x.y-height < paperFoot {
		x.turn()
	}
}

// text sets a text of several lines.
func (x *sheet) text(bold bool, indent float64, s string) {
	for _, line := range strings.Split(s, "\n") {
		for _, t := range pdf.Wrap(line, paperWidth-indent, paperSize, bold, 0) {
			x.need(paperLead)
			x.y -= paperLead
			x.page.TextIn(bold, paperSize, pdf.Margin+indent, x.y+3, paperWidth-indent, t)
		}
	}
}

// ticks sets boxes with their names in a row, as many as fit; a chosen one has its cross.
func (x *sheet) ticks(names []string, on func(i int) bool) {
	left := pdf.Margin
	x.need(paperWrite)
	x.y -= paperWrite
	for i, name := range names {
		width := paperTick + 5 + pdf.Measure(name, paperSize, false) + 16
		if left+width > pdf.Margin+paperWidth && left > pdf.Margin {
			x.need(paperWrite)
			x.y -= paperWrite
			left = pdf.Margin
		}
		x.tick(left, on(i))
		x.page.TextIn(false, paperSize, left+paperTick+5, x.y+5, pdf.Margin+paperWidth-left-paperTick-5, name)
		left += width
	}
}

func (x *sheet) tick(left float64, on bool) {
	x.page.Box(left, x.y+4, paperTick, paperTick, .7)
	if on {
		x.page.Line(left+2, x.y+6, left+paperTick-2, x.y+2+paperTick, 1)
		x.page.Line(left+2, x.y+2+paperTick, left+paperTick-2, x.y+6, 1)
	}
}

// write leaves lines to write on.
func (x *sheet) write(lines int) {
	for i := range lines {
		x.need(paperWrite)
		x.y -= paperWrite
		if i == 0 {
			x.page.TextIn(false, paperSize, pdf.Margin, x.y+3, 40, x.t("change", ""))
		}
		x.page.Line(pdf.Margin+44, x.y, pdf.Margin+paperWidth, x.y, .4)
	}
}

func (x *sheet) section(sec section, items []item) {
	x.need(3*paperLead + 4*paperWrite) // the title never stands alone below, not above the table of the week either
	x.y -= paperLead + 8
	x.page.Fill(pdf.RGB{R: .9, G: .9, B: .9}, pdf.Margin, x.y-3, paperWidth, paperLead+4)
	title := sec.title
	if title == "" {
		title = x.t("block."+sec.builtin, "")
	}
	x.page.TextIn(true, paperSize+1, pdf.Margin+4, x.y+1, paperWidth-8, title)
	x.y -= 5
	if sec.note != "" {
		x.text(false, 0, sec.note)
	}
	for _, it := range items {
		x.need(3 * paperLead)
		if name := x.name(it.field); name != "" && name != title {
			x.y -= 4
			x.text(true, 0, name)
		}
		x.item(it)
	}
}

// fieldNames are the fields of the program whose name is not that of their block.
var fieldNames = map[string]string{"core.birth_date": "field.birthDate", "core.ahv_number": "field.ahv", "core.nationalities": "field.nationalities", "core.languages": "field.languages"}

func (x *sheet) name(f childdata.Field) string {
	if key := fieldNames[f.Key]; f.Name == "" && key != "" {
		return x.t(key, "")
	}
	return f.Name
}

func (x *sheet) item(it item) {
	if it.unreadable {
		x.text(false, 0, x.t("unreadable", ""))
		return
	}
	v := it.stands()
	switch it.field.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO:
		x.ticks([]string{x.t("yes", ""), x.t("no", "")}, func(i int) bool { return !childdata.Empty(v) && v.GetYesNo() == (i == 0) })
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE:
		var names []string
		for _, o := range it.field.Options {
			names = append(names, x.option(o))
		}
		x.ticks(names, func(i int) bool { return v.GetText() == it.field.Options[i].Id })
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK:
		x.week(v.GetWeek())
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH:
		x.ticks(x.weekdays(), func(i int) bool { return slices.Contains(v.GetLunch().GetWeekdays(), int32(i+1)) })
		menus := []string{"STANDARD", "VEGETARIAN", "VEGAN"}
		var names []string
		for _, m := range menus {
			names = append(names, x.t("menu."+m, ""))
		}
		x.ticks(names, func(i int) bool { return v.GetLunch().GetMenu() == menus[i] })
	default:
		lines, room := x.lines(it.field, v)
		if len(lines) == 0 {
			lines = []string{x.t("none", "")}
		}
		x.text(false, 0, x.t("now", strings.Join(lines, "\n")))
		if it.field.Kind == corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES {
			for _, o := range it.field.Options {
				x.text(false, 0, x.t("agree", "")+" "+x.t("phones."+strings.ToLower(o.Builtin), ""))
			}
		}
		x.write(room)
	}
}

func (x *sheet) option(o *corev1.ChildFieldOption) string {
	if o.Name != "" {
		return o.Name
	}
	return x.t("option."+o.Builtin, "")
}

func (x *sheet) weekdays() []string {
	var out []string
	for d := time.Monday; d <= time.Friday; d++ {
		out = append(out, i18n.T(x.look.Locale, i18n.DateDay(d), nil))
	}
	return out
}

// week draws the half-days as a table: the parts of the day below each other, the weekdays beside.
func (x *sheet) week(w *corev1.ChildWeek) {
	const name, day = 90.0, 45.0
	bit := func(s string, i int) bool { return i < len(s) && s[i] == '1' }
	x.need(4 * paperWrite)
	x.y -= paperLead
	for i, d := range x.weekdays() {
		x.page.TextIn(true, paperSize, pdf.Margin+name+float64(i)*day, x.y+3, day, d)
	}
	for _, part := range []struct {
		key string
		on  func(d int) bool
	}{
		{"week.morning", func(d int) bool { return bit(w.GetHalfDays(), d) }},
		{"week.midday", func(d int) bool {
			return bit(w.GetHalfDays(), d) && bit(w.GetHalfDays(), d+5) || bit(w.GetMiddays(), d)
		}},
		{"week.afternoon", func(d int) bool { return bit(w.GetHalfDays(), d+5) }},
	} {
		if part.key == "week.midday" && w.GetMiddays() == "" {
			continue
		}
		x.y -= paperWrite
		x.page.TextIn(false, paperSize, pdf.Margin, x.y+5, name, x.t(part.key, ""))
		for d := range 5 {
			x.tick(pdf.Margin+name+float64(d)*day, part.on(d))
		}
	}
}

// lines are a value in words, and how many lines the family gets to write on.
func (x *sheet) lines(f childdata.Field, v *corev1.ChildValue) (lines []string, room int) {
	switch f.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		if day, ok := command.Day(v.GetDay()); ok {
			lines = append(lines, day.Format(dayShown))
		}
		return lines, 1
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES:
		var names []string
		for _, c := range v.GetCodes().GetCodes() {
			names = append(names, i18n.FormCode(x.look.Locale, c))
		}
		if len(names) > 0 {
			lines = append(lines, strings.Join(names, ", "))
		}
		return lines, 1
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CONTACTS:
		for i, c := range v.GetContacts().GetContacts() {
			who := c.GetRelationship()
			if who == "" && c.GetGuardian() {
				who = x.t("contact.guardian", "")
			}
			parts := []string{strconv.Itoa(i+1) + ". " + c.GetName(), who}
			for _, n := range c.GetPhones() {
				parts = append(parts, lists.FormatPhone(n))
			}
			parts = append(parts, c.GetEmail())
			if c.GetPickup() {
				parts = append(parts, x.t("contact.pickup", ""))
			}
			lines = append(lines, joined(" · ", parts...))
		}
		return lines, 3
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_OWN_CONTACT:
		a := v.GetOwnContact().GetAddress()
		lines = append(lines, joined(", ", joined(" ", a.GetStreet(), a.GetBuildingNumber()), joined(" ", a.GetPostalCode(), a.GetTown()), a.GetCountryCode()))
		for _, n := range v.GetOwnContact().GetPhones() {
			kind := strings.TrimPrefix(n.GetKind().String(), "PHONE_KIND_")
			lines = append(lines, x.t("phone."+kind, "")+": "+lists.FormatPhone(n.GetNumber()))
		}
		return slices.DeleteFunc(lines, func(s string) bool { return s == "" }), 3
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES:
		for _, n := range v.GetPhones().GetPhones() {
			lines = append(lines, n.GetLabel()+": "+lists.FormatPhone(n.GetNumber()))
		}
		return lines, 2
	}
	if v.GetText() != "" {
		lines = strings.Split(v.GetText(), "\n")
	}
	if f.Kind == corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER {
		return lines, 1
	}
	return lines, 2
}

func joined(by string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), by)
}
