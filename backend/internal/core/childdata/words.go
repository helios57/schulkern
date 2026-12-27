package childdata

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Words writes the fields and their values in a language, for paper and for a list that the server puts together.
type Words struct{ Locale i18n.Locale }

func (w Words) t(key string) string { return i18n.T(w.Locale, i18n.FormPaper(key), nil) }

// fieldNames are the fields of the program whose name is not that of their block.
var fieldNames = map[string]string{"core.birth_date": "field.birthDate", "core.ahv_number": "field.ahv", "core.nationalities": "field.nationalities", "core.languages": "field.languages", "core.commune": "field.commune",
	KeyClass: "field.class", KeyLevel: "field.level", KeySite: "field.site", KeyCoach: "field.coach", "core.grade": "field.grade"}

// Block is the title of the block of a field.
func (w Words) Block(f Field) string {
	if f.Title != "" {
		return f.Title
	}
	return w.t("block." + f.Block)
}

// Name is the name of a field, "" for one that has none but that of its block.
func (w Words) Name(f Field) string {
	if key := fieldNames[f.Key]; f.Name == "" && key != "" {
		return w.t(key)
	}
	if f.Photo {
		return i18n.T(w.Locale, i18n.PermissionPhotos, map[string]string{"audience": f.Name})
	}
	return f.Name
}

// Heading is the name of a field that stands without its block.
func (w Words) Heading(f Field) string {
	if name := w.Name(f); name != "" {
		return name
	}
	return w.Block(f)
}

// Option is the name of an option.
func (w Words) Option(o *corev1.ChildFieldOption) string {
	if o.GetName() != "" {
		return o.GetName()
	}
	if grade, ok := strings.CutPrefix(o.GetBuiltin(), "GRADE_"); ok {
		return i18n.GradeName(w.Locale, grade)
	}
	switch o.GetBuiltin() {
	case "ALLOWED":
		return i18n.T(w.Locale, i18n.AllowedYes, nil)
	case "FORBIDDEN":
		return i18n.T(w.Locale, i18n.AllowedNo, nil)
	}
	return w.t("option." + o.GetBuiltin())
}

// Day is the short name of a school day, 1 for Monday.
func (w Words) Day(day int) string { return i18n.T(w.Locale, i18n.DateDay(time.Weekday(day)), nil) }

// Menu is the name of a menu of the lunch.
func (w Words) Menu(code string) string { return w.t("menu." + code) }

func joined(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

// Lines are a value in words; none for nothing.
func (w Words) Lines(f Field, v *corev1.ChildValue) (lines []string) {
	if Empty(v) {
		return nil
	}
	add := func(s string) {
		if s != "" {
			lines = append(lines, s)
		}
	}
	switch f.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO:
		if v.GetYesNo() {
			return []string{w.t("yes")}
		}
		return []string{w.t("no")}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE:
		return []string{w.Choice(f, v.GetText())}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		if day, ok := command.Day(v.GetDay()); ok {
			add(day.Format("02.01.2006"))
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES:
		var names []string
		for _, c := range v.GetCodes().GetCodes() {
			names = append(names, i18n.FormCode(w.Locale, c))
		}
		add(strings.Join(names, ", "))
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CONTACTS:
		for i, c := range v.GetContacts().GetContacts() {
			who := c.GetRelationship()
			if who == "" && c.GetGuardian() {
				who = w.t("contact.guardian")
			}
			parts := []string{strconv.Itoa(i+1) + ". " + c.GetName(), who}
			for _, n := range c.GetPhones() {
				parts = append(parts, lists.FormatPhone(n))
			}
			parts = append(parts, c.GetEmail())
			if c.GetPickup() {
				parts = append(parts, w.t("contact.pickup"))
			}
			add(joined(" · ", parts...))
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_OWN_CONTACT:
		a := v.GetOwnContact().GetAddress()
		add(joined(", ", joined(" ", a.GetStreet(), a.GetBuildingNumber()), joined(" ", a.GetPostalCode(), a.GetTown()), a.GetCountryCode()))
		for _, n := range v.GetOwnContact().GetPhones() {
			add(w.t("phone."+strings.TrimPrefix(n.GetKind().String(), "PHONE_KIND_")) + ": " + lists.FormatPhone(n.GetNumber()))
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES:
		for _, n := range v.GetPhones().GetPhones() {
			add(n.GetLabel() + ": " + lists.FormatPhone(n.GetNumber()))
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK:
		add(w.week(v.GetWeek()))
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH:
		var days []string
		for _, d := range v.GetLunch().GetWeekdays() {
			days = append(days, w.Day(int(d)))
		}
		add(strings.Join(days, ", ") + " (" + w.Menu(v.GetLunch().GetMenu()) + ")")
	default:
		return strings.Split(v.GetText(), "\n")
	}
	return lines
}

// Choice is the name of the chosen option; the class is chosen by its name.
func (w Words) Choice(f Field, id string) string {
	for _, o := range f.Options {
		if o.GetId() == id {
			return w.Option(o)
		}
	}
	return id
}

// Half says whether a half-day of the week is one on which the child is there: 0 to 4 the mornings from Monday on, 5 to 9 the afternoons.
func Half(v *corev1.ChildWeek, i int) bool {
	return i < len(v.GetHalfDays()) && v.GetHalfDays()[i] == '1'
}

// week writes the half-days: a weekday alone is the whole day.
func (w Words) week(v *corev1.ChildWeek) string {
	var out []string
	for d := range 5 {
		midday := d < len(v.GetMiddays()) && v.GetMiddays()[d] == '1'
		var parts []string
		switch am, pm := Half(v, d), Half(v, d+5); {
		case am && pm:
			out = append(out, w.Day(d+1))
			continue
		case am:
			parts = append(parts, w.t("week.am"))
		case pm:
			parts = append(parts, w.t("week.pm"))
		}
		if midday {
			parts = append(parts, w.t("week.midday"))
		}
		if len(parts) > 0 {
			out = append(out, w.Day(d+1)+" "+strings.Join(parts, "+"))
		}
	}
	return strings.Join(out, ", ")
}
