package lists

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// What the emergency list to hang up takes from the telephone list (feature health, slice 9B.16; REQ-CUST-GOV-071): the children with whom to call, and
// the page.

// ToCall returns the children the viewer finds on a list with the action, each with whom to call about her: like the telephone list, but without the
// dates of birth and the addresses, and without those who have no number.
func (r Reader) ToCall(ctx context.Context, db people.Querier, v Viewer, action authz.Action) ([]Child, Seen, error) {
	seen, err := r.Enrolled(ctx, db, v, action)
	if err != nil {
		return nil, seen, err
	}
	list, err := r.children(ctx, db, v, seen.List, false)
	if err != nil {
		return nil, seen, err
	}
	for i := range list {
		c := &list[i]
		c.BirthDate, c.Emails = nil, nil
		c.Homes = slices.DeleteFunc(c.Homes, func(h Home) bool { return len(h.Phones) == 0 })
		for j := range c.Homes {
			c.Homes[j].Address = people.Address{}
		}
		c.Persons = slices.DeleteFunc(c.Persons, func(p Person) bool { return len(p.Phones) == 0 })
		for j := range c.Persons {
			c.Persons[j].Email = ""
		}
	}
	return list, seen, nil
}

// Everybody reads the lists as the school has them, whoever looks: no child is anybody's own.
var Everybody = Viewer{UserID: "00000000-0000-0000-0000-000000000000", Roles: authz.RoleSchoolAdmin}

// Proto is the child as the pages get her.
func (c Child) Proto() *corev1.PhoneListChild { return c.proto() }

// EmergencyRow is a child of the emergency list.
type EmergencyRow struct {
	Child
	// Important: there is important information about her; Text is it, "" when it may not stand on the list.
	Important bool
	Text      string
	// Version tells one text from another without saying it; it goes into the digest alone, and only when the text is printed.
	Version int64
	// NameOnly: whoever prints reads about her only as a guardian does. The page says her name and to ask in the office.
	NameOnly bool
}

// Digest is what a printed list says, as 32 bytes that name nobody: the places, the foot, the children with their classes, the roles, the names and the
// numbers of whom to call, whom she is not handed over to and which version of the important information stands there. The order of the children does
// not count, nor who prints: a foot with the wording the list starts with is "" here.
func Digest(s EmergencySheet) ([]byte, error) {
	type person struct {
		Role, Name string
		Phones     []string
	}
	type child struct {
		ID, Name, Class, Mobile string
		Homes                   [][]string
		Persons                 []person
		NotTo                   []string
		// Version is that of the printed text, -1 when the list only says that there is one.
		Version int64
		Shown   bool
	}
	out := make([]child, len(s.Rows))
	for i, r := range s.Rows {
		c := child{ID: r.ID, Name: r.LastName + " " + r.FirstName, Class: r.ClassName, Mobile: r.Mobile, NotTo: r.NotTo}
		if r.Text != "" {
			c.Version, c.Shown = r.Version, true
		} else if r.Important {
			c.Version = -1
		}
		for _, h := range r.Homes {
			c.Homes = append(c.Homes, h.Phones)
		}
		for _, p := range r.Persons {
			x := person{Role: p.Role, Name: p.Name()}
			for _, n := range p.Phones {
				x.Phones = append(x.Phones, n.Kind+n.Number)
			}
			c.Persons = append(c.Persons, x)
		}
		out[i] = c
	}
	slices.SortFunc(out, func(a, b child) int { return strings.Compare(a.ID, b.ID) })
	b, err := json.Marshal(struct {
		Places                 []string
		Phone, Numbers, Phrase string
		Children               []child
	}{s.Places, s.SchoolPhone, s.Numbers, s.Sentence, out})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// EmergencySheet is what is printed.
type EmergencySheet struct {
	Rows []EmergencyRow
	// Places are the site, the level and the class it was narrowed to; Only: it holds the children with important information alone.
	Places []string
	Only   bool
	// Search is what the page was searched for; such a print is no list to hang up.
	Search Search
	// SchoolPhone, Numbers and Sentence are the foot; "" for no phone and for the wording the list starts with.
	SchoolPhone, Numbers, Sentence string
}

// EmergencyFoot fills in the wording the list starts with, in the language of the reader.
func EmergencyFoot(l i18n.Locale, numbers, sentence string) (string, string) {
	if numbers == "" {
		numbers = i18n.T(l, i18n.ListEmergencyNumbers, nil)
	}
	if sentence == "" {
		sentence = i18n.T(l, i18n.ListEmergencySentence, nil)
	}
	return numbers, sentence
}

// EmergencyPDF renders the list in the language of the reader and returns it with its file name.
func EmergencyPDF(ctx context.Context, tx pgx.Tx, now time.Time, userID string, s EmergencySheet) (name string, data []byte, err error) {
	l, err := ReadLook(ctx, tx, now, userID)
	if err != nil {
		return "", nil, err
	}
	return l.t(i18n.ListEmergencyFile, nil) + "-" + l.Now.Format(time.DateOnly) + ".pdf", l.emergency(s), nil
}

// The measures of the page that hangs on the wall: larger than a list to hold in the hand.
const (
	wallName = 12.0
	wallText = 9.5
	wallLead = 12.0
	wallPad  = 4.0
	// wallFoot is the line with the print time, wallGap what stays free above the foot.
	wallFoot = 34.0
	wallGap  = 6.5
)

// The columns of whom to call: role, name and the three kinds of numbers.
var wallColumns = [...]float64{104, 149.28, 87, 87, 88}

// alarm is the ground of the important information; the frame, the sign and the bold letters say it on a black and white print too.
var alarm = pdf.RGB{R: 1, G: .93, B: .88}

type wallBlock struct {
	row EmergencyRow
	// private are the numbers of her homes, in the column of the private numbers.
	private []string
	info    []string // the lines of the box, none without important information
	notTo   []string
	persons [][len(wallColumns)][]string
	note    string
}

func (l Look) wall(r EmergencyRow) wallBlock {
	b := wallBlock{row: r}
	if r.NameOnly {
		b.note = l.t(i18n.ListEmergencyAsk, nil)
		return b
	}
	for _, h := range r.Homes {
		for _, n := range h.Phones {
			b.private = append(b.private, FormatPhone(n))
		}
	}
	if r.Important {
		text := r.Text
		if text == "" {
			text = l.t(i18n.ListEmergencyAsk, nil)
		}
		b.info = pdf.Wrap("! "+l.t(i18n.ListEmergencyInfo, nil)+": "+text, listWidth-14, wallText+1, true, 0)
	}
	for _, n := range r.NotTo {
		b.notTo = append(b.notTo, pdf.Wrap("! "+l.t(i18n.ListNotTo, map[string]string{"name": n}), listWidth-8, wallText, true, 0)...)
	}
	for _, p := range r.Persons {
		var cells [len(wallColumns)][]string
		for i, text := range []string{p.Role, p.shown(r.LastName), l.numbers(p, people.PhonePrivate), l.numbers(p, people.PhoneWork), l.numbers(p, people.PhoneMobile)} {
			if text != "" {
				cells[i] = pdf.Wrap(text, wallColumns[i]-5, wallText, i == 1, 0)
			}
		}
		b.persons = append(b.persons, cells)
	}
	if len(r.Persons) == 0 && len(r.Homes) == 0 && r.Mobile == "" {
		b.note = l.t(i18n.ListEmergencyNoPhone, nil)
	}
	return b
}

func wallLines(cells [len(wallColumns)][]string) float64 {
	n := 1
	for _, c := range cells {
		n = max(n, len(c))
	}
	return float64(n)
}

// head is the height of the line with her name and her own numbers.
func (b wallBlock) head() float64 {
	return wallName + wallPad + 4 + float64(max(0, len(b.private)-1))*wallLead
}

func (b wallBlock) height() float64 {
	h := b.head()
	if n := len(b.info); n > 0 {
		h += float64(n)*(wallLead+1) + 2*wallPad + 2
	}
	h += float64(len(b.notTo)) * wallLead
	for _, p := range b.persons {
		h += wallLines(p) * wallLead
	}
	if b.note != "" {
		h += wallLead
	}
	return h + 8
}

// emergency renders the sheet: a block per child that is never torn over two pages, and the foot on every page.
func (l Look) emergency(s EmergencySheet) []byte {
	lh := l.Letterhead()
	// The foot stands whole on every page: a number that is cut off helps nobody. The children get the room above it.
	numbers, sentence := EmergencyFoot(l.Locale, s.Numbers, s.Sentence)
	if s.SchoolPhone != "" {
		numbers = l.t(i18n.ListEmergencySchool, map[string]string{"phone": FormatPhone(s.SchoolPhone)}) + " · " + numbers
	}
	foot, words := pdf.Wrap(numbers, listWidth, wallText, true, 0), pdf.Wrap(sentence, listWidth, listSize, false, 0)
	top := wallFoot + float64(len(words)-1)*listLead + float64(len(foot))*(wallLead-1)
	bottom := top + wallText + 1 + wallGap
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	turn := func() {
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			line := append([]string{l.School.Name}, s.Places...)
			if s.Only {
				line = append(line, l.t(i18n.ListEmergencyOnly, nil))
			}
			y = page.Header(l.t(i18n.ListEmergencyTitle, map[string]string{"date": l.day()}), strings.TrimSuffix(strings.Join(append(line, l.children(len(s.Rows)), s.Search.Line(l.Locale)), " · "), " · "), lh)
		}
		page.Fill(pdf.RGB{R: .9, G: .9, B: .9}, pdf.Margin, y-wallLead-wallPad, listWidth, wallLead+wallPad)
		x := pdf.Margin
		for i, col := range []i18n.Key{i18n.ListColRole, i18n.ListColName, i18n.ListColPrivate, i18n.ListColWork, i18n.ListColMobile} {
			page.TextIn(true, listSize, x+3, y-wallLead+1, wallColumns[i]-5, l.t(col, nil))
			x += wallColumns[i]
		}
		y -= wallLead + wallPad + 6
	}
	turn()
	for _, r := range s.Rows {
		b := l.wall(r)
		if y-b.height() < bottom {
			turn()
		}
		l.drawWall(page, b, y)
		y -= b.height()
	}
	for i, p := range pages {
		at := top
		p.Line(pdf.Margin, at+wallText+1, pdf.Margin+listWidth, at+wallText+1, .8)
		for _, t := range foot {
			p.TextIn(true, wallText, pdf.Margin, at, listWidth, t)
			at -= wallLead - 1
		}
		for _, t := range words {
			p.TextIn(false, listSize, pdf.Margin, at, listWidth, t)
			at -= listLead
		}
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}

func (l Look) drawWall(page *pdf.Page, b wallBlock, y float64) {
	r := b.row
	numbers := pdf.Margin + wallColumns[0] + wallColumns[1]
	class := pdf.Measure(r.ClassName, listSize, false)
	name := pdf.Cut(r.LastName+" "+r.FirstName, numbers-pdf.Margin-class-14, wallName, true)
	page.TextIn(true, wallName, pdf.Margin+3, y-wallName, numbers-pdf.Margin, name)
	page.TextIn(false, listSize, pdf.Margin+9+pdf.Measure(name, wallName, true), y-wallName, class+1, r.ClassName)
	for i, n := range b.private {
		page.TextIn(true, wallText, numbers+3, y-wallName-float64(i)*wallLead, wallColumns[2], n)
	}
	page.TextIn(true, wallText, numbers+wallColumns[2]+wallColumns[3]+3, y-wallName, wallColumns[4], FormatPhone(r.Mobile))
	y -= b.head()
	if n := len(b.info); n > 0 {
		h := float64(n)*(wallLead+1) + 2*wallPad
		page.Fill(alarm, pdf.Margin, y-h, listWidth, h)
		page.Frame(danger, pdf.Margin, y-h, listWidth, h, 1.5)
		for i, t := range b.info {
			page.TextIn(true, wallText+1, pdf.Margin+7, y-wallPad-float64(i+1)*(wallLead+1)+3, listWidth-14, t)
		}
		y -= h + 2
	}
	for _, t := range b.notTo {
		page.TextColoured(danger, true, wallText, pdf.Margin+3, y-wallLead+3, listWidth-6, t)
		y -= wallLead
	}
	for _, p := range b.persons {
		x := pdf.Margin
		for i, c := range p {
			for j, t := range c {
				page.TextIn(i == 1, wallText, x+3, y-float64(j+1)*wallLead+3, wallColumns[i]-5, t)
			}
			x += wallColumns[i]
		}
		y -= wallLines(p) * wallLead
	}
	if b.note != "" {
		page.TextColoured(danger, false, wallText, pdf.Margin+3, y-wallLead+3, listWidth-6, b.note)
		y -= wallLead
	}
	page.Line(pdf.Margin, y-3, pdf.Margin+listWidth, y-3, .4)
}
