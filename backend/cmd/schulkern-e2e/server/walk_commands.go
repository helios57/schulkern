//go:build e2e

package server

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The commands of the walk that are really carried out. A request that names one ID and nothing else is refused by most commands before they read a
// child, and what a command says after its checks (whom a change touches, whom it would leave without a coach) stays unseen. So the walk also sends
// every command a full request, with its nested messages, about the records of other children and of everybody: he may send it, and what it answers
// with, also as an error, holds no mark.

// full is a request in which every field is filled, the nested ones too, with nothing in it that is about the child alone.
func (w *walkWorld) full(input protoreflect.MessageType, version int64) proto.Message {
	m := input.New()
	w.fill(m, version, 0)
	return m.Interface()
}

func (w *walkWorld) fill(m protoreflect.Message, version int64, depth int) {
	if _, ok := m.Interface().(*commonv1.LocalDate); ok {
		proto.Merge(m.Interface(), &commonv1.LocalDate{Year: 2026, Month: 11, Day: 30}) // a Monday, a school day
		return
	}
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() && m.WhichOneof(o) != nil || fd.IsMap() || fd.Name() == "opened" {
			continue
		}
		put := func(v protoreflect.Value) {
			if fd.IsList() {
				m.Mutable(fd).List().Append(v)
			} else {
				m.Set(fd, v)
			}
		}
		name := string(fd.Name())
		switch fd.Kind() {
		case protoreflect.StringKind:
			if v := w.word(name); v != "" {
				put(protoreflect.ValueOfString(v))
			}
		case protoreflect.EnumKind:
			if name != "view" && fd.Enum().Values().Len() > 1 {
				put(protoreflect.ValueOfEnum(fd.Enum().Values().Get(1).Number()))
			}
		case protoreflect.Int32Kind:
			if v, ok := walkNumbers[name]; ok {
				put(protoreflect.ValueOfInt32(v))
			}
		case protoreflect.Int64Kind:
			if strings.HasSuffix(name, "version") {
				put(protoreflect.ValueOfInt64(version))
			}
		case protoreflect.MessageKind:
			if depth < 4 {
				var next protoreflect.Message
				if fd.IsList() {
					next = m.Mutable(fd).List().AppendMutable().Message()
				} else {
					next = m.Mutable(fd).Message()
				}
				w.fill(next, version, depth+1)
			}
		}
	}
}

// walkNumbers are the numbers of a full request that zero is wrong for.
var walkNumbers = map[string]int32{"weekday": 4, "weekdays": 4, "first_window": 1, "last_window": 1, "count": 2, "minutes": 15, "take_over_minutes": 5, "grade": 5, "grade_from": 5, "grade_to": 6,
	"position": 1, "seats": 20, "places": 10, "workload_tenths": 10, "out_weekdays": 4, "home_weekdays": 4, "min_tenths": 100, "max_tenths": 200, "days": 5, "limit": 10}

// word is what a full request says in a string field: the ID of a record that is not about the child alone, or a text.
func (w *walkWorld) word(name string) string {
	if name == "idempotency_key" {
		return uuid.New().String()
	}
	if v, ok := w.neutral[name]; ok {
		return v
	}
	if _, known := w.ids[name]; known || name == "id" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids") {
		return ""
	}
	switch {
	case name == "email" || strings.HasSuffix(name, "_email"):
		return "neu." + uuid.New().String()[:8] + "@example.ch"
	case name == "number":
		return "+41790001122"
	case name == "cutoff" || name == "remind_at":
		return "08:00"
	case name == "reference" || name == "group_name":
		return "Rundgang 1"
	case name == "locale" || name == "locales":
		return "de-CH"
	case strings.Contains(name, "starts") || name == "first" || name == "from_time":
		return "10:00"
	case strings.Contains(name, "ends") || strings.HasSuffix(name, "_time") || strings.HasSuffix(name, "s_at"):
		return "10:40"
	case strings.Contains(name, "reason") || strings.Contains(name, "text") || strings.Contains(name, "name") || strings.Contains(name, "title") || strings.Contains(name, "message") ||
		strings.Contains(name, "note") || strings.Contains(name, "description") || name == "topic" || name == "label" || name == "subject":
		return "Rundgang"
	}
	return ""
}

// commandsToCarryOut are the commands with a nested message or a version: those a request with one ID says nothing about.
func commandsToCarryOut(methods map[string]walkedMethod) []string {
	var out []string
	for name, m := range methods {
		if authz.Reads(name) || notWalked[name] != "" || authz.ClosedToNamed(name) {
			continue
		}
		fields := m.input.Zero().Descriptor().Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			if fd.Kind() == protoreflect.MessageKind && fd.Message().FullName() != "schulkern.common.v1.LocalDate" || strings.HasSuffix(string(fd.Name()), "version") {
				out = append(out, name)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// Every command with a nested message or a version answers at least one request of the walk in the school without the restriction, or stands in
// notCarriedOut with the reason why its answer can name no child. A new one fails here until somebody has written its request.
func walkTheCommandsAreCarriedOut(t *testing.T, schools *walkSchools) {
	methods := walkedMethods(t)
	w := schools.world(t, noBan)
	w.setClock(zurich(2026, 11, 16, 0))
	roles := authz.RoleSchoolAdmin | authz.RoleTeacher | authz.RoleGuardian | authz.RoleFinanceAdmin | authz.RoleKitchenStaff
	him := w.as(roles)
	todo := commandsToCarryOut(methods)
	for _, name := range todo {
		said := map[string]bool{}
		done := false
		for _, req := range w.carriedOut(him, name, methods[name].input) {
			code, msg, _ := ask(him, name, req, methods[name].output)
			if code == codeUnauthenticated {
				him = w.as(roles)
				code, msg, _ = ask(him, name, req, methods[name].output)
			}
			done = done || code == 0
			said[msg] = true
		}
		why := notCarriedOut[name]
		switch {
		case !done && why == "":
			t.Errorf("%s is never carried out: %q", name, slices.Sorted(maps.Keys(said)))
		case done && why != "":
			t.Errorf("%s is carried out: take it out of notCarriedOut", name)
		}
	}
	for name := range notCarriedOut {
		if !slices.Contains(todo, name) {
			t.Errorf("%s in notCarriedOut is no such command", name)
		}
	}
}

// notCarriedOut are the commands the walk only sends without success, with the reason why nothing they say can be about a child.
var notCarriedOut = map[string]string{
	"/schulkern.absences.v1.AbsenceService/CancelAbsence":                           aboutOne,
	"/schulkern.absences.v1.AbsenceService/ChangeAbsence":                           aboutOne,
	"/schulkern.absences.v1.AbsenceService/ReportAbsence":                           aboutOne,
	"/schulkern.account.v1.AccountService/RenewPush":                                aboutThem,
	"/schulkern.account.v1.AccountService/SetAppearance":                            aboutThem,
	"/schulkern.account.v1.AccountService/SetPush":                                  aboutThem,
	"/schulkern.care.v1.CareOfferService/RemoveCareOffer":                           aSetting,
	"/schulkern.comm.v1.AnnouncementService/DeleteAnnouncement":                     aSetting,
	"/schulkern.comm.v1.CommSettingsService/SaveCommSettings":                       aSetting,
	"/schulkern.comm.v1.ConsentService/AnswerConsent":                               aboutOne,
	"/schulkern.comm.v1.ConsentService/SetPhotoConsent":                             aboutOne,
	"/schulkern.comm.v1.ListRequestService/AnswerListQuestions":                     aboutOne,
	"/schulkern.comm.v1.MessageService/StartThread":                                 aboutOne,
	"/schulkern.comm.v1.PhoneListService/ConfirmPhoneEntries":                       aboutOne,
	"/schulkern.comm.v1.PhoneListService/SavePhoneEntry":                            aboutOne,
	"/schulkern.core.v1.EmergencyContactService/MoveEmergencyContact":               aboutOne,
	"/schulkern.core.v1.EmergencyContactService/RemoveEmergencyContact":             aboutOne,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormAnswer":                     aboutOne,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormCheck":                      aSetting,
	"/schulkern.core.v1.EmergencyContactService/SaveEmergencyContact":               aboutOne,
	"/schulkern.core.v1.PermissionService/SavePermissionTopic":                      aSetting,
	"/schulkern.core.v1.PermissionService/AnswerPermission":                         aboutOne,
	"/schulkern.core.v1.FeedbackService/Send":                                       aboutThem,
	letterService + "SaveLetterTemplate":                                            aSetting,
	letterService + "SaveLetterRules":                                               aSetting,
	communeService + "SettleConfirmation":                                           aboutOne,
	"/schulkern.core.v1.MasterDataService/SetRoles":                                 aboutThem,
	"/schulkern.core.v1.MasterDataService/UpdateGuardianContact":                    aboutOne,
	"/schulkern.core.v1.MasterDataService/UpdateStudent":                            aboutOne,
	"/schulkern.core.v1.PickupService/EndPickupRestriction":                         aboutOne,
	"/schulkern.core.v1.SchoolDatesService/RemoveSchoolDate":                        aSetting,
	"/schulkern.core.v1.YearPartService/SaveYearPart":                               aSetting,
	"/schulkern.core.v1.SchoolYearService/SaveYearSettings":                         aSetting,
	"/schulkern.core.v1.YearPartService/SendYearPartNews":                           aSetting,
	"/schulkern.core.v1.YearPartService/WithdrawYearPart":                           aSetting,
	"/schulkern.core.v1.SettingsService/DeleteTimeGrid":                             aSetting,
	"/schulkern.safety.v1.AttendanceService/MarkEvacuation":                         "it answers with the IDs of the caller's own ticks",
	"/schulkern.safety.v1.RollCallService/MarkRollCall":                             "it answers with the IDs of the caller's own ticks",
	"/schulkern.safety.v1.RollCallService/SaveRollCallSettings":                     aSetting,
	"/schulkern.core.v1.SettingsService/SetTheme":                                   aSetting,
	"/schulkern.core.v1.StaffPlanService/RemoveStaffAbsence":                        aboutThem,
	"/schulkern.core.v1.StaffPlanService/SaveStaffPlan":                             aboutThem,
	"/schulkern.core.v1.StaffService/CompleteStaffHandover":                         aboutThem,
	"/schulkern.core.v1.StaffService/LiftStaffExit":                                 aboutThem,
	"/schulkern.epochs.v1.CatalogService/SaveLevelWorkloadBands":                    aSetting,
	"/schulkern.epochs.v1.CatalogService/SaveWeekProgramme":                         aSetting,
	"/schulkern.epochs.v1.CoachService/SetTargetBand":                               aboutOne,
	"/schulkern.epochs.v1.CompletionService/SavePlanReflection":                     aboutOne,
	"/schulkern.epochs.v1.CompletionService/SaveSelfReflection":                     aboutOne,
	"/schulkern.epochs.v1.EvaluationService/SaveYearSummary":                        aSetting,
	"/schulkern.epochs.v1.ReflectionCatalogService/SaveReflectionCatalog":           aSetting,
	"/schulkern.epochs.v1.ReportService/SaveOverviewSettings":                       aSetting,
	"/schulkern.epochs.v1.SelfModuleService/ProposeSelfModule":                      aboutOne,
	"/schulkern.epochs.v1.SelfModuleService/ResubmitSelfModule":                     aboutOne,
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey":                               aboutOne,
	"/schulkern.epochs.v1.SurveyService/SaveSurveySettings":                         aSetting,
	"/schulkern.epochs.v1.SurveyService/WithdrawSurvey":                             aSetting,
	"/schulkern.health.v1.EmergencyListService/ReportImportantInfo":                 aboutOne,
	"/schulkern.health.v1.HealthService/SaveHealthData":                             aboutOne,
	"/schulkern.learning.v1.YearReportService/RemindYearReportField":                aboutOne,
	"/schulkern.learning.v1.YearReportService/SaveYearReportField":                  aboutOne,
	"/schulkern.learning.v1.YearReportTemplateService/MoveYearReportPart":           aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportBlock":          aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSection":        aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSentence":       aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTeam":           aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTemplate":       aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTextSuggestion": aSetting,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTimeline":       aSetting,
	"/schulkern.meals.v1.MealService/ChangeMeals":                                   aboutOne,
	"/schulkern.meals.v1.MealService/SaveMealSettings":                              aSetting,
	"/schulkern.meals.v1.MealService/SubscribeMeals":                                aboutOne,
	"/schulkern.schedules.v1.ScheduleService/ApproveScheduleChange":                 aboutOne,
	"/schulkern.schedules.v1.ScheduleService/SaveScheduleSettings":                  aSetting,
}

const (
	aboutOne  = "it answers about the one child or the one family the request names, and a request that names her is refused before"
	aboutThem = "it answers about the account of the caller or of a member of the staff"
	aSetting  = "it answers with a setting, a template or a text of the school, which names no child"
)

// carriedOut are the full requests of a command: with every field filled for the versions a record of the walk may have, and the ones written for it.
func (w *walkWorld) carriedOut(who *testfx.RPC, name string, input protoreflect.MessageType) []proto.Message {
	out := []proto.Message{}
	if real := realRequests[name]; real != nil {
		out = append(out, real(w, who)...)
	}
	settings, _ := strconv.ParseInt(w.text(`SELECT version::text FROM school_settings`), 10, 64)
	for _, version := range []int64{1, 0, settings} {
		out = append(out, w.full(input, version))
	}
	return out
}

// walkList is a list with every field that says who a child belongs to, grouped and counted.
func walkList() *corev1.ChildListDefinition {
	d := &corev1.ChildListDefinition{Title: "Rundgang", GroupKey: "core.coach", SortKey: "core.birth_date", Shows: corev1.ChildListShows_CHILD_LIST_SHOWS_BOTH}
	for _, key := range []string{"core.coach", "core.birth_date", "core.contacts", "comm.phones", "schedules.week", "core.level", "core.site", "permissions.class"} {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: key})
	}
	return d
}

// freshList is a list of his with a question to every family and one about every child; asked: its parents have it already.
func freshList(w *walkWorld, who *testfx.RPC, asked bool) (list, perChild, announcement string) {
	d := walkList()
	d.Fields = []*corev1.ChildListOwnField{{Id: uuid.New().String(), Name: "Anzahl Personen", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER, PerFamily: true},
		{Id: uuid.New().String(), Name: "Bemerkung", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT}}
	for _, f := range d.Fields {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: "own." + f.Id})
	}
	var saved corev1.SaveChildListResponse
	if code, msg := who.Unary("/schulkern.core.v1.ChildListService/SaveChildList", &corev1.SaveChildListRequest{IdempotencyKey: uuid.New().String(), Definition: d}, &saved); code != 0 {
		w.t.Logf("a list of the walk: %d %s", code, msg)
		return "", "", ""
	}
	if asked {
		var sent commv1.SendListRequestResponse
		if code, msg := who.Unary("/schulkern.comm.v1.ListRequestService/SendListRequest", walkAsk(saved.ListId), &sent); code != 0 {
			w.t.Logf("a request of the walk: %d %s", code, msg)
		}
		announcement = sent.GetRequest().GetAnnouncementId()
	}
	return saved.ListId, w.text(`SELECT field_id::text FROM child_list_fields WHERE list_id = $1::uuid AND NOT per_family`, saved.ListId), announcement
}

func walkAsk(list string) *commv1.SendListRequestRequest {
	return &commv1.SendListRequestRequest{OpeningId: uuid.New().String(), IdempotencyKey: uuid.New().String(), ListId: list, AnswerUntil: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 14}, HintDays: 3}
}

// realRequests are the requests written by hand, for the commands whose answer or refusal can name children or that need more than one filled record.
// They are made when the walk comes to the command and read the records as they are then, as the caller finds them.
var realRequests = map[string]func(w *walkWorld, who *testfx.RPC) []proto.Message{
	"/schulkern.core.v1.ChildListService/SaveChildList": func(_ *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SaveChildListRequest{IdempotencyKey: uuid.New().String(), Definition: walkList()}}
	},
	"/schulkern.core.v1.ChoreService/ChangeChore": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		version, _ := strconv.ParseInt(w.text(`SELECT coalesce((SELECT row_version::text FROM chores WHERE chore_id = $1::uuid), '0')`, w.neutral["chore_id"]), 10, 64)
		return []proto.Message{&corev1.ChangeChoreRequest{IdempotencyKey: uuid.New().String(), Chore: &corev1.Chore{Id: w.neutral["chore_id"], Name: "Garderobe unten", Seats: 1, Version: version}}}
	},
	"/schulkern.core.v1.ChildListService/ReadChildList": func(_ *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.ReadChildListRequest{OpeningId: uuid.New().String(), Definition: walkList()}}
	},
	"/schulkern.core.v1.ChildListService/PrintChildList": func(_ *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.PrintChildListRequest{List: &corev1.ReadChildListRequest{Definition: walkList()}}}
	},
	"/schulkern.core.v1.ChildListService/DeleteChildList": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, _, _ := freshList(w, who, true)
		version := w.text(`SELECT coalesce((SELECT row_version::text FROM child_lists WHERE list_id = NULLIF($1, '')::uuid), '0')`, list)
		n, _ := strconv.ParseInt(version, 10, 64)
		return []proto.Message{&corev1.DeleteChildListRequest{IdempotencyKey: uuid.New().String(), ListId: list, RowVersion: n}}
	},
	"/schulkern.core.v1.ChildListService/ShareChildList": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, _, _ := freshList(w, who, false)
		return []proto.Message{&corev1.ShareChildListRequest{IdempotencyKey: uuid.New().String(), ListId: list, UserIds: []string{w.neutral["user_id"]}}}
	},
	"/schulkern.core.v1.ChildListService/FillChildList": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, field, _ := freshList(w, who, true)
		leo := w.neutral["student_id"]
		return []proto.Message{&corev1.FillChildListRequest{IdempotencyKey: uuid.New().String(), ListId: list, FieldId: field, StudentId: leo, UnitId: leo, Value: &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: "Rundgang"}}}}
	},
	"/schulkern.comm.v1.ListRequestService/GetListRequest": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, _, _ := freshList(w, who, false)
		sent, _, _ := freshList(w, who, true)
		return []proto.Message{&commv1.GetListRequestRequest{OpeningId: uuid.New().String(), ListId: list}, &commv1.GetListRequestRequest{OpeningId: uuid.New().String(), ListId: sent}}
	},
	"/schulkern.comm.v1.ListRequestService/SendListRequest": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, _, _ := freshList(w, who, false)
		return []proto.Message{walkAsk(list)}
	},
	"/schulkern.comm.v1.ListRequestService/ExtendListRequest": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		list, _, id := freshList(w, who, true)
		if id != "" { // as if Leo had come to the list since
			w.exec(`DELETE FROM announcement_students WHERE announcement_id = $1::uuid AND student_id = $2::uuid`, id, w.neutral["student_id"])
		}
		return []proto.Message{&commv1.ExtendListRequestRequest{OpeningId: uuid.New().String(), IdempotencyKey: uuid.New().String(), ListId: list}}
	},
	"/schulkern.comm.v1.ListRequestService/ChangeListRequest": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		_, _, id := freshList(w, who, true)
		return []proto.Message{&commv1.ChangeListRequestRequest{IdempotencyKey: uuid.New().String(), AnnouncementId: id, Version: 1, AnswerUntil: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 17}, HintDays: 2}}
	},
	communeService + "RemoveCommune": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.RemoveCommuneRequest{IdempotencyKey: uuid.New().String(), Version: 1, Id: w.text(`INSERT INTO communes (name) VALUES (gen_random_uuid()::text) RETURNING commune_id::text`)}}
	},
	communeService + "FinishConfirmations": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		return []proto.Message{confirmationOf(w, who, w.neutral["student_id"], w.neutral["commune_id"])}
	},
	communeService + "MarkConfirmationsSent": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.MarkConfirmationsSentRequest{IdempotencyKey: uuid.New().String(), SendingId: finishConfirmation(w, who, w.neutral["student_id"], w.neutral["commune_id"])}}
	},
	// A letter about somebody else's child, with everything typed that the school does not know.
	letterService + "WriteLetter": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		place, address := "Spielwil", "Mirjam Keller"
		letter := &corev1.GetLetterDraftRequest{StudentId: w.neutral["student_id"], SignerUserId: w.neutral["signer_user_id"], TemplateId: w.neutral["template_id"], Place: &place, Address: &address,
			Values: []*corev1.LetterValue{{Placeholder: "Geburtsdatum", Value: "1. Mai 2016"}, {Placeholder: "Eintrittsdatum", Value: "17. August 2026"}}}
		var draft corev1.GetLetterDraftResponse
		if code, msg := who.Unary(letterService+"GetLetterDraft", letter, &draft); code != 0 {
			w.t.Logf("a letter of the walk: %d %s", code, msg)
		}
		return []proto.Message{&corev1.WriteLetterRequest{IdempotencyKey: uuid.New().String(), Letter: letter, Fingerprint: draft.Fingerprint}}
	},
	letterService + "RemoveLetterTemplate": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.RemoveLetterTemplateRequest{IdempotencyKey: uuid.New().String(), Version: 1,
			Id: w.text(`INSERT INTO letter_templates (name) VALUES (gen_random_uuid()::text) RETURNING template_id::text`)}}
	},
	letterService + "RemoveTrialChild": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.RemoveTrialChildRequest{IdempotencyKey: uuid.New().String(), Version: 1,
			Id: w.text(`INSERT INTO trial_children (first_name, last_name, first_day, last_day, entered_at) VALUES ('Lina', 'Baumann', '2026-12-02', '2026-12-02', '2026-11-16') RETURNING trial_child_id::text`)}}
	},
	letterService + "SaveTrialChild": func(_ *walkWorld, _ *testfx.RPC) []proto.Message {
		day := &commonv1.LocalDate{Year: 2026, Month: 12, Day: 2}
		return []proto.Message{&corev1.SaveTrialChildRequest{IdempotencyKey: uuid.New().String(), Child: &corev1.TrialChild{FirstName: "Lina", LastName: "Baumann", FirstDay: day, LastDay: day}}}
	},
	// A kind for one child: the kinds of the other records are those of the dates.
	"/schulkern.core.v1.DocumentService/SaveDocumentKind": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SaveDocumentKindRequest{IdempotencyKey: uuid.New().String(), Kind: &corev1.DocumentKind{Name: "Rundgang", Required: true, WarnDays: 60,
			Frequency: corev1.DocumentFrequency_DOCUMENT_FREQUENCY_ONCE, Office: corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS,
			Scope: &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{w.neutral["student_id"]}}}}}
	},
	// Her class loses its class teacher: the refusal names who would have no coach.
	"/schulkern.core.v1.MasterDataService/SaveClass": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		class := w.neutral["class_id"]
		name := w.text(`SELECT name FROM classes WHERE class_id = $1::uuid`, class)
		w.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE class_id = $1::uuid`, class)
		return []proto.Message{
			&corev1.SaveClassRequest{IdempotencyKey: uuid.New().String(), ClassId: class, Name: name},
			&corev1.SaveClassRequest{IdempotencyKey: uuid.New().String(), ClassId: class, Name: name, ConfirmNoCoach: true},
		}
	},
	// Two epochs of a school year never overlap: one that is there is saved with its own days.
	"/schulkern.epochs.v1.CatalogService/SaveEpoch": func(_ *walkWorld, who *testfx.RPC) []proto.Message {
		var list epochsv1.ListEpochsResponse
		who.Unary("/schulkern.epochs.v1.CatalogService/ListEpochs", &epochsv1.ListEpochsRequest{}, &list)
		var out []proto.Message
		for _, e := range list.Epochs {
			out = append(out, &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), Id: e.Id, Dates: e.Dates, OverrideReason: "x"})
		}
		return out
	},
	// The rules of a grid answer with the names of the children who see it by them.
	"/schulkern.epochs.v1.CatalogService/SaveGridGradeRules": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		grid := w.text(`WITH s AS (INSERT INTO sites (name) SELECT 'Rundgang Ost ' || count(*) FROM sites RETURNING site_id, name) INSERT INTO time_grids (name, site_id) SELECT name, site_id FROM s RETURNING time_grid_id::text`)
		grade := w.text(`SELECT grade::text FROM student_enrollments WHERE student_id = $1::uuid ORDER BY active_period LIMIT 1`, w.neutral["student_id"])
		n, _ := strconv.Atoi(grade)
		return []proto.Message{&epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: uuid.New().String(), GridId: grid, Rules: []*epochsv1.GridGradeRule{{Grade: int32(n)}}}}
	},
	"/schulkern.epochs.v1.CoachingService/SaveCoachingAppointment": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		w.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, notify_guardians, updated_at) SELECT time_grid_id, true, true, '2026-10-01' FROM time_grids
			ON CONFLICT (grid_id) DO UPDATE SET enabled = true`)
		return []proto.Message{&epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: uuid.New().String(), OverrideReason: "x", Appointment: &epochsv1.CoachingAppointment{
			CoachUserId: w.neutral["coach_user_id"], Weekday: 2, StartsAt: "10:10", EndsAt: "10:20", Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY, // at the time of hers
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 24}, StudentIds: []string{w.neutral["student_id"]}}}}
	},
	"/schulkern.epochs.v1.EvaluationService/SaveOfferingFeedback": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		w.exec(`INSERT INTO level_evaluations (level_id, mode, updated_at) SELECT level_id, 'FEEDBACK', '2026-10-01' FROM school_levels ON CONFLICT (level_id) DO UPDATE SET mode = 'FEEDBACK'`)
		general := "Rundgang"
		return []proto.Message{&epochsv1.SaveOfferingFeedbackRequest{IdempotencyKey: uuid.New().String(), OfferingId: w.neutral["offering_id"], GeneralText: &general}}
	},
	"/schulkern.comm.v1.AnnouncementService/SaveAnnouncement": func(w *walkWorld, _ *testfx.RPC) []proto.Message { return []proto.Message{letterToTheClass(w)} },
	"/schulkern.comm.v1.AnnouncementService/CancelAnnouncement": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		var saved commv1.SaveAnnouncementResponse
		event := letterToTheClass(w)
		event.Content.Kind = commv1.AnnouncementKind_ANNOUNCEMENT_KIND_EVENT
		event.Content.Event = &commv1.EventDetails{Day: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 14}, StartsAt: "08:30", EndsAt: "11:30", Place: "Aula"}
		if code, _ := who.Unary(postService+"SaveAnnouncement", event, &saved); code != 0 {
			return nil
		}
		return []proto.Message{&commv1.CancelAnnouncementRequest{IdempotencyKey: uuid.New().String(), AnnouncementId: saved.Announcement.Id, Version: saved.Announcement.Version}}
	},
	"/schulkern.epochs.v1.TeamDayService/RemoveTeamMeeting": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		var made epochsv1.SaveTeamMeetingResponse
		who.Unary("/schulkern.epochs.v1.TeamDayService/SaveTeamMeeting", &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: uuid.New().String(), Date: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 23},
			Title: "Rundgang", StartsAt: "16:00", UserIds: []string{w.neutral["user_id"]}, Anyway: true}, &made)
		return []proto.Message{&epochsv1.RemoveTeamMeetingRequest{IdempotencyKey: uuid.New().String(), MeetingId: made.Id, ExpectedVersion: made.Version}}
	},
	"/schulkern.comm.v1.ConferenceService/PublishConferences": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&commv1.PublishConferencesRequest{IdempotencyKey: uuid.New().String(), TeacherId: w.neutral["teacher_id"],
			Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_CLASSES, Ids: []string{w.neutral["class_id"]}}, Day: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 11},
			First: "17:00", Count: 4, Minutes: 15, SeparateParents: true}}
	},
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRound": func(w *walkWorld, _ *testfx.RPC) []proto.Message { return []proto.Message{walkRound(w)} },
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferencePlan": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&commv1.SaveConferencePlanRequest{IdempotencyKey: uuid.New().String(), Plan: &commv1.ConferencePlan{Name: "Rundgang " + w.text(`SELECT count(*)::text FROM conference_plans`), Groups: []*commv1.ConferenceSettings{walkSettings()}}}}
	},
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferencePlan": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&commv1.RemoveConferencePlanRequest{IdempotencyKey: uuid.New().String(), Version: 1, PlanId: w.text(`INSERT INTO conference_plans (name) VALUES (gen_random_uuid()::text) RETURNING plan_id::text`)}}
	},
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferenceRound": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		id := freshRound(w, who)
		return []proto.Message{&commv1.RemoveConferenceRoundRequest{IdempotencyKey: uuid.New().String(), RoundId: id, Version: 1}}
	},
	"/schulkern.comm.v1.ConferenceRoundService/OpenConferenceRound": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		id := freshRound(w, who)
		return []proto.Message{&commv1.OpenConferenceRoundRequest{IdempotencyKey: uuid.New().String(), RoundId: id, Version: 1}}
	},
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceChild": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		version, err := strconv.ParseInt(w.text(`SELECT row_version::text FROM conference_round_students WHERE round_id = $1::uuid AND student_id = $2::uuid`, w.neutral["round_id"], w.neutral["student_id"]), 10, 64)
		if err != nil {
			w.t.Fatal(err)
		}
		return []proto.Message{&commv1.SaveConferenceChildRequest{IdempotencyKey: uuid.New().String(), RoundId: w.neutral["round_id"], StudentId: w.neutral["student_id"], Version: version, Team: []string{w.neutral["user_id"]}}}
	},
	"/schulkern.comm.v1.ConferenceNoteService/SaveShortTalk": func(w *walkWorld, _ *testfx.RPC) []proto.Message { return []proto.Message{walkTalk(w)} },
	"/schulkern.comm.v1.ConferenceNoteService/RemoveShortTalk": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		talk, _ := freshTalk(w, who, false)
		return []proto.Message{&commv1.RemoveShortTalkRequest{IdempotencyKey: uuid.New().String(), TalkId: talk.GetTalkId(), RowVersion: talk.GetDraft().GetRowVersion()}}
	},
	"/schulkern.comm.v1.ConferenceNoteService/ShareConferenceNote": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		_, share := freshTalk(w, who, false)
		return []proto.Message{share}
	},
	"/schulkern.comm.v1.ConferenceNoteService/SaveConferenceNote": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		talk, _ := freshTalk(w, who, true)
		return []proto.Message{&commv1.SaveConferenceNoteRequest{IdempotencyKey: uuid.New().String(), TalkId: talk.GetTalkId(), Kind: commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS, Text: "Rundgang"}}
	},
	// The windows as they are, one of them at another time: whom it touches is asked before it is saved.
	"/schulkern.core.v1.SettingsService/SaveTimeWindows": func(w *walkWorld, who *testfx.RPC) []proto.Message {
		var out []proto.Message
		more := int64(0) // what is saved before these
		// In the grid where only the child of the walk of the commands has something: the window goes, and it gets another time without a reason.
		for _, windows := range [][]*corev1.TimeWindow{nil, {{Id: w.text(`SELECT coalesce((SELECT time_window_id::text FROM time_windows JOIN time_grids g ON g.time_grid_id = grid_id WHERE g.name = 'Nur hier'), '')`),
			Weekday: 1, Position: 1, StartsAt: "08:05", EndsAt: "09:00", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}}} {
			if grid := w.text(`SELECT coalesce((SELECT time_grid_id::text FROM time_grids WHERE name = 'Nur hier'), '')`); grid != "" {
				version, _ := strconv.ParseInt(w.text(`SELECT version::text FROM school_settings`), 10, 64)
				out, more = append(out, &corev1.SaveTimeWindowsRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: version, GridId: grid, TimeWindows: windows}), 1
			}
		}
		for _, reason := range []string{"", "Rundgang"} {
			var now corev1.GetSchoolSettingsResponse
			if code, _ := who.Unary(settingsService+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now); code != 0 {
				return nil
			}
			req := &corev1.SaveTimeWindowsRequest{IdempotencyKey: uuid.New().String(), ExpectedVersion: now.Settings.Version + more, OverrideReason: reason}
			for _, x := range now.Settings.TimeWindows {
				if x.GridId == "" || x.GridId == w.neutral["grid_id"] {
					switch {
					case x.StartsAt == "13:30":
						x.StartsAt = "13:35"
					case x.Position == 1 && x.StartsAt > "07:55":
						x.StartsAt = "07:55"
					}
					req.TimeWindows = append(req.TimeWindows, x)
				}
			}
			out = append(out, req)
		}
		return out
	},
	// The open report about another child, confirmed.
	emergencyService + "DecideImportantInfoReport": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		leo := w.neutral["student_id"]
		version := func(table string) int64 {
			n, _ := strconv.ParseInt(w.text(`SELECT coalesce(max(row_version), 0)::text FROM `+table+` WHERE student_id = $1::uuid`, leo), 10, 64)
			return n
		}
		return []proto.Message{&healthv1.DecideImportantInfoReportRequest{IdempotencyKey: uuid.New().String(), StudentId: leo, Confirm: true,
			RowVersion: version("student_important_infos"), ReportVersion: version("student_important_info_reports")}}
	},
	weekPlanService + "AddTaskToWeekPlans": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: uuid.New().String(), PlanIds: []string{w.neutral["plan_id"]}, Area: "Lesen", Task: &weekplansv1.NewWeekPlanTask{Text: "Rundgang"}}}
	},
	weekPlanService + "AddWeekPlanPicture": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: uuid.New().String(), Data: w.picture}}
	},
	weekPlanService + "PrintWeekPlans": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{w.neutral["plan_id"]}, Paper: weekplansv1.WeekPlanPaper_WEEK_PLAN_PAPER_COMPACT}}
	},
	"/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanSettings": func(*walkWorld, *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.SaveWeekPlanSettingsRequest{IdempotencyKey: uuid.New().String(), KeepYears: 2, RowVersion: 1}}
	},
	weekPlanService + "SaveWeekPlan": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.SaveWeekPlanRequest{IdempotencyKey: uuid.New().String(), StudentId: w.neutral["student_id"], FirstDay: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 7},
			LastDay: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 11}, Areas: []*weekplansv1.NewWeekPlanArea{{Name: "Lesen"}}}}
	},
	weekPlanService + "DeleteWeekPlan": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&weekplansv1.DeleteWeekPlanRequest{IdempotencyKey: uuid.New().String(), PlanId: w.leosDraft, RowVersion: 1}}
	},
	"/schulkern.core.v1.PickupService/SavePickupRestriction": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SavePickupRestrictionRequest{IdempotencyKey: uuid.New().String(), StudentId: w.neutral["student_id"], PersonName: "Karl Rundgang", Reference: "KESB 2026-115"}}
	},
	"/schulkern.core.v1.VisitService/SaveVisit": func(*walkWorld, *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SaveVisitRequest{IdempotencyKey: uuid.New().String(), Visit: &corev1.Visit{Day: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 17}, Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_MORNING},
			FirstName: "Karl", LastName: "Rundgang", Remark: "Rundgang"}}}
	},
	yearService + "SaveYearStudents": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		version, _ := strconv.ParseInt(w.text(`SELECT coalesce((SELECT row_version FROM year_student_choices WHERE student_id = $1::uuid), 0)::text`, w.neutral["student_id"]), 10, 64)
		grade := int32(5)
		return []proto.Message{&corev1.SaveYearStudentsRequest{IdempotencyKey: uuid.New().String(), YearId: w.prepared(), Students: []*corev1.YearStudentSave{
			{StudentId: w.neutral["student_id"], Version: version, Choice: &corev1.YearChoice{Grade: &grade}}}}}
	},
	yearService + "SetYearClassMove": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		grade, _ := strconv.Atoi(w.text(`SELECT max(new_grade)::text FROM year_class_moves WHERE from_class_id = $1::uuid`, w.neutral["class_id"]))
		version, _ := strconv.ParseInt(w.text(`SELECT row_version::text FROM year_class_moves WHERE from_class_id = $1::uuid AND new_grade = $2`, w.neutral["class_id"], grade), 10, 64)
		return []proto.Message{&corev1.SetYearClassMoveRequest{IdempotencyKey: uuid.New().String(), YearId: w.prepared(), FromClassId: w.neutral["class_id"], Grade: int32(grade), Version: version}}
	},
	yearService + "SaveYearClass": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SaveYearClassRequest{IdempotencyKey: uuid.New().String(), YearId: w.prepared(), Fields: &corev1.YearClassFields{Name: "Rundgang"}}}
	},
	"/schulkern.core.v1.SchoolDatesService/ImportHolidayFile": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		file := []byte("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:rundgang\nSUMMARY:Rundgang\nDTSTART;VALUE=DATE:20270615\nEND:VEVENT\nEND:VCALENDAR\n")
		return []proto.Message{&corev1.ImportHolidayFileRequest{IdempotencyKey: uuid.New().String(), YearId: w.neutral["year_id"], File: file,
			Choices: []*corev1.HolidayFileChoice{{Key: "rundgang", State: corev1.HolidayFileState_HOLIDAY_FILE_STATE_NEW}}}}
	},
	"/schulkern.core.v1.SchoolDatesService/SaveSchoolDate": func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&corev1.SaveSchoolDateRequest{IdempotencyKey: uuid.New().String(), YearId: w.neutral["year_id"], Date: &corev1.SchoolDate{KindId: w.neutral["kind_id"], Title: "Rundgang",
			FirstDay: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 3}, LastDay: &commonv1.LocalDate{Year: 2026, Month: 12, Day: 3}}}}
	},
}

const letterService = "/schulkern.core.v1.LetterService/"

const communeService = "/schulkern.core.v1.CommuneService/"

// confirmationOf is the request that finishes what is due about a child, who has nothing finished then.
func confirmationOf(w *walkWorld, who *testfx.RPC, student, commune string) *corev1.FinishConfirmationsRequest {
	w.exec(`DELETE FROM commune_sendings WHERE sending_id IN (SELECT sending_id FROM commune_confirmations WHERE student_id = $1::uuid)`, student)
	w.exec(`DELETE FROM commune_confirmations WHERE student_id = $1::uuid`, student)
	out := &corev1.FinishConfirmationsRequest{IdempotencyKey: uuid.New().String(), CommuneId: commune}
	var list corev1.ListConfirmationsResponse
	if code, _ := who.Unary(communeService+"ListConfirmations", &corev1.ListConfirmationsRequest{}, &list); code != 0 {
		return out
	}
	for _, g := range list.Communes {
		for _, c := range g.Due {
			if c.StudentId == student {
				out.Items = append(out.Items, c)
			}
		}
	}
	return out
}

// finishConfirmation finishes it; "" when the caller may not.
func finishConfirmation(w *walkWorld, who *testfx.RPC, student, commune string) string {
	var out corev1.FinishConfirmationsResponse
	if code, msg := who.Unary(communeService+"FinishConfirmations", confirmationOf(w, who, student, commune), &out); code != 0 {
		w.t.Logf("a confirmation of the walk: %d %s", code, msg)
	}
	return out.SendingId
}

const yearService = "/schulkern.core.v1.SchoolYearService/"

// prepared is the school year in preparation, "" once the walk has removed it.
func (w *walkWorld) prepared() string {
	return w.text(`SELECT coalesce((SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)), '')`)
}

// letterToTheClass is a letter to the class she is in.
func letterToTheClass(w *walkWorld) *commv1.SaveAnnouncementRequest {
	return &commv1.SaveAnnouncementRequest{IdempotencyKey: uuid.New().String(), Publish: true, Content: &commv1.AnnouncementContent{
		Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_LETTER, Title: "Rundgang", Text: "An alle.",
		Audience: &commv1.Audience{Kind: commv1.AudienceKind_AUDIENCE_KIND_CLASSES, Ids: []string{w.neutral["class_id"]}}}}
}

func walkSettings() *commv1.ConferenceSettings {
	return &commv1.ConferenceSettings{Minutes: 20, Starts: []string{"08:00"}, ForAll: true, DeadlineDays: 7, Remind: true, RemindDays: 3, Assign: true}
}

// walkRound is a round of conferences for the whole school.
func walkRound(w *walkWorld) *commv1.SaveConferenceRoundRequest {
	return &commv1.SaveConferenceRoundRequest{IdempotencyKey: uuid.New().String(), Round: &commv1.ConferenceRound{Name: "Rundgang " + w.text(`SELECT count(*)::text FROM conference_rounds`), Groups: []*commv1.ConferenceGroup{{Settings: walkSettings(),
		DateId: w.text(`SELECT date_id::text FROM school_dates WHERE first_day = '2027-01-20' LIMIT 1`), Deadline: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 13}}}}}
}

// freshRound makes a round as the caller; "" when she may not.
func freshRound(w *walkWorld, who *testfx.RPC) string {
	var saved commv1.SaveConferenceRoundResponse
	if code, _ := who.Unary("/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRound", walkRound(w), &saved); code != 0 {
		return ""
	}
	return saved.RoundId
}

// walkTalk is a short talk about Leo with a guardian of his.
func walkTalk(w *walkWorld) *commv1.SaveShortTalkRequest {
	return &commv1.SaveShortTalkRequest{IdempotencyKey: uuid.New().String(), TalkId: uuid.New().String(), StudentId: w.neutral["student_id"], Kind: commv1.ShortTalkKind_SHORT_TALK_KIND_PHONE, Day: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2},
		StartsAt: w.text(`SELECT to_char(time '10:00' + count(*) * interval '1 minute', 'HH24:MI') FROM conference_talks`), GuardianId: w.neutral["guardian_id"], Text: "Rundgang"}
}

// freshTalk writes one down as the caller and shares it when asked; empty when she may not.
func freshTalk(w *walkWorld, who *testfx.RPC, shared bool) (*commv1.ConferenceEntry, *commv1.ShareConferenceNoteRequest) {
	const service = "/schulkern.comm.v1.ConferenceNoteService/"
	share := &commv1.ShareConferenceNoteRequest{IdempotencyKey: uuid.New().String()}
	var saved commv1.SaveShortTalkResponse
	if code, _ := who.Unary(service+"SaveShortTalk", walkTalk(w), &saved); code != 0 {
		return nil, share
	}
	var list commv1.ListConferenceNotesResponse
	if code, msg := who.Unary(service+"ListConferenceNotes", &commv1.ListConferenceNotesRequest{StudentId: w.neutral["student_id"]}, &list); code != 0 {
		w.t.Fatal(msg)
	}
	e := list.Entries[slices.IndexFunc(list.Entries, func(e *commv1.ConferenceEntry) bool { return e.TalkId == saved.TalkId })]
	share.NoteId, share.RowVersion = e.Draft.NoteId, e.Draft.RowVersion
	for _, r := range e.Readers {
		share.ReaderIds = append(share.ReaderIds, r.Id)
	}
	if shared {
		if code, msg := who.Unary(service+"ShareConferenceNote", share, &commv1.ShareConferenceNoteResponse{}); code != 0 {
			w.t.Fatal(msg)
		}
	}
	return e, share
}
