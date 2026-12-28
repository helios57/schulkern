package notify

import (
	"slices"
	"strings"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// lead is a page of the app that a notice leads to. of is the text about a student who is not the reader herself, "" for a page that is about no one child.
type lead struct {
	path     string
	text, of i18n.Key
}

// leads are the pages notices lead to, by their address (the routes of the app); the longest address that fits a link wins. One ending in "/" is
// that of a single thing. A link of a new kind that is missing here fails the test over all kinds (internal/app, UJ-11.S70).
var leads = byLength([]lead{
	{"/overview", i18n.NoticeToOverview, ""},
	{"/account", i18n.NoticeToAccount, ""},
	{"/account/appearance", i18n.NoticeToAppearance, ""},
	{"/account/api", i18n.NoticeToAPIKeys, ""},
	{"/people/classes", i18n.NoticeToClasses, ""},
	{"/people/staff-plan", i18n.NoticeToStaffPlan, ""},
	{"/my-staff-week", i18n.NoticeToMyStaffWeek, ""},
	{"/people/", i18n.NoticeToPerson, i18n.NoticeToPersonOf},
	{"/student/", i18n.NoticeToStudent, i18n.NoticeToStudentOf},
	{"/visits", i18n.NoticeToVisits, ""},
	{"/chores", i18n.NoticeToChores, ""},
	{"/chores/mine", i18n.NoticeToOwnChores, i18n.NoticeToOwnChoresOf},
	{"/dates", i18n.NoticeToDates, ""},
	{"/dates/preview", i18n.NoticeToDatesPreview, ""},
	{"/family-form/changes", i18n.NoticeToFormChanges, i18n.NoticeToFormChangesOf},
	{"/family-form/", i18n.NoticeToForm, i18n.NoticeToFormOf},
	{"/permissions", i18n.NoticeToPermissions, ""},
	{"/lists/allowed", i18n.NoticeToAllowed, ""},
	{"/letters/mine", i18n.NoticeToLetters, ""},
	{"/letters/confirmations", i18n.NoticeToConfirmations, ""},
	{"/papers", i18n.NoticeToPapers, ""},
	{"/papers/of/", i18n.NoticeToPapersOfChild, i18n.NoticeToPapersOf},
	{"/papers/list", i18n.NoticeToPaperList, ""},
	{"/absences", i18n.NoticeToAbsences, ""},
	{"/bus", i18n.NoticeToBus, ""},
	{"/post/messages/", i18n.NoticeToMessage, ""},
	{"/post/messages", i18n.NoticeToMessages, ""},
	{"/post/announcements/", i18n.NoticeToAnnouncement, ""},
	{"/post/conferences", i18n.NoticeToConferences, ""},
	{"/post/consents", i18n.NoticeToConsents, ""},
	{"/post/phones", i18n.NoticeToPhones, ""},
	{"/requests", i18n.NoticeToRequests, ""},
	{"/plan/completions", i18n.NoticeToCompletions, i18n.NoticeToCompletionsOf},
	{"/plan/report", i18n.NoticeToReport, i18n.NoticeToReportOf},
	{"/plan/self-module/", i18n.NoticeToOwnSelfModule, ""},
	{"/plan", i18n.NoticeToPlan, i18n.NoticeToPlanOf},
	{"/coachees/self-modules/", i18n.NoticeToSelfModule, ""},
	{"/coachees", i18n.NoticeToCoachees, i18n.NoticeToCoacheesOf},
	{"/modules/offering/", i18n.NoticeToOffering, ""},
	{"/modules/enrolments", i18n.NoticeToEnrolments, ""},
	{"/modules", i18n.NoticeToModules, ""},
	{"/modules/special", i18n.NoticeToSpecialDays, ""},
	{"/modules/special/", i18n.NoticeToSpecialDay, ""},
	{"/surveys", i18n.NoticeToSurveys, ""},
	{"/health", i18n.NoticeToHealth, i18n.NoticeToHealthOf},
	{"/lists/classes", i18n.NoticeToClassList, ""},
	{"/lists/coaches", i18n.NoticeToCoachList, ""},
	{"/lists/own", i18n.NoticeToOwnLists, ""},
	{"/school-year/team/classes", i18n.NoticeToEarlyClasses, ""},
	{"/school-year/team/coaches", i18n.NoticeToEarlyCoaches, ""},
	{"/lists/diagnoses/", i18n.NoticeToDiagnosis, i18n.NoticeToDiagnosisOf},
	{"/documents/year-reports/", i18n.NoticeToFamilyYearReport, i18n.NoticeToFamilyYearReportOf},
	{"/year-reports/open", i18n.NoticeToOpenFields, ""},
	{"/year-reports", i18n.NoticeToYearReports, ""},
	{"/logins", i18n.NoticeToLogins, ""},
	{"/meals/staff", i18n.NoticeToOwnMeal, ""},
	{"/meals", i18n.NoticeToMeals, ""},
	{"/half-days/requests", i18n.NoticeToHalfDayRequests, ""},
	{"/half-days", i18n.NoticeToHalfDays, i18n.NoticeToHalfDaysOf},
	{"/attendance", i18n.NoticeToAttendance, ""},
	{"/attendance/assembly/", i18n.NoticeToAssembly, ""},
	{"/missing/", i18n.NoticeToMissing, ""},
})

func byLength(list []lead) []lead {
	slices.SortStableFunc(list, func(a, b lead) int { return len(b.path) - len(a.path) })
	return list
}

func (x lead) fits(path string) bool {
	return strings.HasPrefix(path, x.path) && (len(path) == len(x.path) || strings.HasSuffix(x.path, "/") || path[len(x.path)] == '/')
}

// Render is the text of an entry with the page it leads to and what the button says; false for a kind without a renderer.
func (r *Registry) Render(l i18n.Locale, v View) (Text, bool) {
	renderer, ok := r.lookup(v.Kind)
	if !ok {
		return Text{}, false
	}
	t := renderer.Render(l, v)
	t.Link, t.Button = r.button(l, t.Link, v)
	return t, true
}

// said stands for the message while Message looks whether a text holds it; nobody can write it.
const said = "\x00message\x00"

// Message is what the person who made the change wrote, to stand below the text; "" when the text says it itself (a note in the sentence, the name of the
// coach, a number), so it never stands there a second time as if somebody had written it.
func (r *Registry) Message(l i18n.Locale, v View) string {
	renderer, ok := r.lookup(v.Kind)
	message := v.Params.Message
	if !ok || message == "" || renderer.MessageInText {
		return ""
	}
	v.Params.Message = said
	if strings.Contains(renderer.Render(l, v).What, said) {
		return ""
	}
	return message
}

// button completes the link of an entry and says where it leads: "Zur Woche von Leo". A family's start page is the week of a child where a feature shows it
// (Registry.FamilyWeek), so the link names the child. "" is an entry that leads nowhere else than to the list.
func (r *Registry) button(l i18n.Locale, link string, v View) (to, text string) {
	path, query, _ := strings.Cut(link, "?")
	if path == "" || path == NotificationsPath {
		return link, ""
	}
	x := lead{text: i18n.NoticeToPage}
	switch {
	case path == "/" && r.week && v.family():
		x = lead{"/", i18n.NoticeToWeek, i18n.NoticeToWeekOf}
		if !v.Student.Sight.Own && !strings.Contains(query, "student=") {
			link = "/?" + strings.TrimPrefix(query+"&student="+v.Student.ID, "&")
		}
	case path == "/":
		x.text = i18n.NoticeToStart
	default:
		if i := slices.IndexFunc(leads, func(x lead) bool { return x.fits(path) }); i >= 0 {
			x = leads[i]
		}
	}
	if x.of != "" && v.Student != nil && !v.Student.Sight.Own {
		return link, i18n.T(l, x.of, map[string]string{"student": v.Student.FirstName})
	}
	return link, i18n.T(l, x.text, nil)
}
