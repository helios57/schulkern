package authz

// What the API documentation says about the rights of an RPC (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6): it
// comes from here, never from a proto comment, so it cannot differ from what AllowRPC decides.

// actionRows names, per action, the row of PROFILES §3 that the action stands for (the start of the row's first cell;
// a test finds each in the document).
var actionRows = map[Action]string{
	ActionOwnSession:            "Own account and notifications",
	ActionOwnFeedback:           "Feedback on the test instance",
	ActionPeople:                "People list, manual entry, local corrections",
	ActionStaffAndLinks:         "Roles, staff lifecycle, guardian links and flags, account locks",
	ActionStaffRoles:            "Roles of a staff member: give and take, from and until a day, with a step-up",
	ActionPickupRead:            "Pickup restriction (court or KESB): record, change, end",
	ActionPickupRestrict:        "Pickup restriction (court or KESB): record, change, end",
	ActionPickupList:            "Pickup verification & restrictions",
	ActionFamilyChanges:         "Changes in a family: check the contract",
	ActionStaffRecovery:         "Roles, staff lifecycle, guardian links and flags, account locks",
	ActionRosterSync:            "Roster import/sync, exports, pupil lists",
	ActionOthersCalendars:       "Calendar links of other people",
	ActionStaffPlan:             "Staff plan",
	ActionAttendance:            "Attendance list",
	ActionRollCall:              "Check-in of a half-day",
	ActionRollCallCounts:        "Attendance overview of a class",
	ActionRollCallExport:        "Attendance overview of a class",
	ActionEvacuation:            "Evacuation, assembly point",
	ActionMissingCase:           "Case of a child missing after an alarm",
	ActionActOnMissing:          "Case of a child missing after an alarm",
	ActionTellParents:           "Case of a child missing after an alarm",
	ActionAnswerMissing:         "Roll call; missing-child case: take, call, close",
	ActionEvacuationLog:         "Log of the evacuations and drills",
	ActionVisits:                "Announced visits",
	ActionVisitSettings:         "School settings",
	ActionStaffOwn:              "Staff plan",
	ActionAuditRead:             "Administrative audit trail",
	ActionCatalogImport:         "Catalog import",
	ActionSettingsRead:          "School settings, rooms, subjects",
	ActionSettings:              "School settings, rooms, subjects",
	ActionYearPrepare:           "School year in preparation: classes",
	ActionYearDecide:            "School year: create, reset or remove the preparation",
	ActionChoresRead:            "Chore lists (Ämtli): keep chores, assign, check",
	ActionChoresWrite:           "Chore lists (Ämtli): keep chores, assign, check",
	ActionChoresTeam:            "Chore lists (Ämtli): keep chores, assign, check",
	ActionModulesRead:           "Epochs: catalog and offerings",
	ActionModulesWrite:          "Epochs: catalog and offerings",
	ActionEpochsPrepare:         "Epochs: prepare, copy, take the children along",
	ActionOfferingsRead:         "Epochs: catalog and offerings",
	ActionPlanBuild:             "Epoch plan: build and submit",
	ActionPlanOverview:          "Week plans of the coachees: overview and one file",
	ActionCoachPlans:            "Confirm an epoch plan, send it back, set the target band",
	ActionDecideEnrolment:       "Decide a pending enrolment",
	ActionStudentPlansRead:      "Plan of any student, read-only, in any epoch",
	ActionSchoolDataRead:        "Enrolment overview; reminder",
	ActionParticipantLists:      "Participant lists",
	ActionBillingExport:         "Roster import/sync, exports, pupil lists",
	ActionDevices:               "Shared devices: pair, list, revoke (step-up to pair)",
	ActionExports:               "Roster import/sync, exports, pupil lists",
	ActionPersonRead:            "A student's person page, read-only",
	ActionEnrolmentsRead:        "Enrolment overview; reminder",
	ActionEnrolmentsWrite:       "Move, add to the waitlist, cancel an offering with enrolments",
	ActionStudentLevel:          "A student's level by hand from a day of the school year on",
	ActionDaySheet:              "Day sheet Tagblatt (PDF)",
	ActionTeamDay:               "Day sheet, view Team",
	ActionModuleCheckIn:         "Check-in of a module",
	ActionNotThere:              "Marking nicht da (per child, day and window)",
	ActionCatalogScope:          "Narrow Alle Module der Schule and the offerings of an epoch to one level at one site",
	ActionCompletionRecord:      "Module completion",
	ActionReportsRead:           "Epoch and year reports",
	ActionSchoolStatistics:      "School statistics (whole school, per subject, grade filter); a teacher's students of the year",
	ActionGridUnlock:            "Unlock the offerings of another level for one student",
	ActionOverrideRequests:      "Override a soft rule",
	ActionScheduleRead:          "View child schedule & calendar",
	ActionChildCalendar:         "View child schedule & calendar",
	ActionScheduleRequest:       "Request a schedule change",
	ActionScheduleDecide:        "Request a schedule change",
	ActionSurveys:               "Surveys: open, remind, set the questions, read who has not answered",
	ActionSurveyAnswer:          "Surveys: answer an offering or coach survey",
	ActionSurveyResults:         "Survey results after closing",
	ActionRuleOwner:             "Override a soft rule",
	ActionAnnouncementsRead:     "Announcements: read",
	ActionAnnouncementsWrite:    "Announcements: read",
	ActionEventRegister:         "Register a child for an event, answer its options",
	ActionConferenceBook:        "Conference booking",
	ActionConferenceKeep:        "Conference booking",
	ActionConferenceCancel:      "Conference booking",
	ActionConferenceRounds:      "Rounds of conferences",
	ActionConferenceTeam:        "Rounds of conferences",
	ActionConferenceManage:      "Rounds of conferences",
	ActionConferenceNotes:       "Notes of a conference and short talks",
	ActionConferenceNotesShared: "Notes of a conference and short talks",
	ActionConsentsRead:          "Photo consent and consent forms",
	ActionConsentsAnswer:        "Photo consent and consent forms",
	ActionTakedowns:             "Photo consent and consent forms",
	ActionPhoneList:             "Phone numbers of the parents: read",
	ActionPhoneSchool:           "Phone numbers of the parents: read",
	ActionPhoneRead:             "Phone numbers of the parents: read",
	ActionPhoneEntries:          "Phone numbers of the parents: enter and withdraw",
	ActionMessages:              "1:1 threads",
	ActionQuietHours:            "Quiet hours and out-of-office",
	ActionMealsBook:             "Meal / bus / care bookings",
	ActionMealsOverview:         "Meal / bus / care bookings",
	ActionMealsWaive:            "Meals: percentage reduction, Kulanz",
	ActionMealsSettings:         "Meals: settings (prices, cutoff, periods, meal weekdays, who enters the weekdays, how the lunch is billed), one-time import",
	ActionMenuRead:              "Meals: weekly menu",
	ActionMenuWrite:             "Meals: weekly menu",
	ActionStaffMeals:            "Own staff meal and the meal of a guest: sign up, cancel",
	ActionLunchList:             "Lunch list, week and day",
	ActionLunchHints:            "Lunch list, week and day",
	ActionStaffMealsKeep:        "Lunch subscription of the staff: weekdays / single days",
	ActionStaffMealsOverview:    "Meals: staff and guest overview",
	ActionKitchen:               "Meal / bus / care bookings",
	ActionYearReportTemplates:   "Year report: templates, sentence lists, text suggestions, people, reading pairs, timeline, guide",
	ActionYearReportList:        "Year report, a draft",
	ActionYearReportWrite:       "Year report, a draft",
	ActionYearReportFinish:      "Year report: hand on for reading, finish, correct as a new version",
	ActionYearReportRead:        "Year report, finished",
	ActionYearReportFamily:      "Year report, finished",
	ActionYearReportPrint:       "Year report, finished",
	ActionFirstNameForm:         "Im Bericht Vorname statt sie/er",
	ActionContactsRead:          "Emergency card: allergy tag, emergency hint",
	ActionContactsWrite:         "Emergency card: allergy tag, emergency hint",
	ActionDatesRead:             "Dates of the school year",
	ActionDatesWrite:            "Dates of the school year",
	ActionDateTeam:              "Who of the team is there on a date",
	ActionYearPartRead:          "Parts of the next school year for the team",
	ActionYearPartKeep:          "Parts of the next school year for the team",
	ActionDateLetters:           "Letter with the dates",
	ActionHolidayFile:           "Holidays from a calendar file",
	ActionContactLists:          "Telephone list and class list",
	ActionCoachList:             "Coach list",
	ActionContactRoles:          "Roles of the contact persons",
	ActionHealthOwn:             "Full health profile (with the parents' note)",
	ActionDietTags:              "Diet/allergen tags (minimised)",
	ActionEmergencyCard:         "Emergency card: allergy tag, emergency hint",
	ActionParentsNote:           "Full health profile (with the parents' note)",
	ActionHealthSingleCase:      "Full health profile (with the parents' note)",
	ActionSafetyFlags:           "Close the to-do after a revoked health consent",
	ActionHealthLog:             "Health-data access log",
	ActionImportantInfo:         "Important information of a child",
	ActionImportantInfoWrite:    "Important information of a child",
	ActionImportantInfoReport:   "Important information of a child",
	ActionImportantInfoDecide:   "Important information of a child",
	ActionEmergencyList:         "Emergency list",
	ActionFamilyFormOwn:         "Form of the families",
	ActionPermissionAnswer:      "Permissions of a child",
	ActionPermissionRead:        "Permissions of a child",
	ActionPermissionDecide:      "Permissions of a child",
	ActionFamilyForm:            "Form of the families",
	ActionFamilyFormDecide:      "Form of the families",
	ActionChildData:             "Data of a child from the form",
	ActionLetterSettings:        "Letters of the school",
	ActionOwnSignature:          "Own signature",
	ActionLettersWork:           "Letters of the school",
	ActionLetterOpen:            "Letters of the school",
	ActionOwnLetters:            "Letters of the school",
	ActionDocuments:             "Documents of the school",
	ActionOwnDocuments:          "Documents of the school",
	ActionDocumentsRemove:       "Documents of the school",
	ActionDocumentsWork:         "Documents of the school",
	ActionChildLists:            "Lists of children put together",
	ActionDocumentsCorrect:      "Documents of the school",
	ActionDiagnosis:             "Diagnoses of a child",
	ActionDiagnoses:             "Diagnoses of a child",
	ActionDiagnosisWrite:        "Diagnoses of a child",
	ActionDiagnosisAgree:        "Diagnoses of a child",
	ActionDiagnosisSend:         "Documents about the diagnoses",
	ActionDiagnosisOpen:         "Documents about the diagnoses",
	ActionDiagnosesPrint:        "Diagnoses of a child",
	ActionLoginsRead:            "Logins of the children for external services",
	ActionCoachDeputy:           "Appoint a deputy for a coach for a date range",
	ActionLoginsWrite:           "Logins of the children for external services",
	ActionLoginServices:         "Logins: the services of the school",
	ActionLoginLog:              "Logins: the log",
	ActionWeekPlansRead:         "Week plan",
	ActionWeekPlansList:         "Week plan",
	ActionWeekPlansWrite:        "Week plan",
	ActionWeekPlansTick:         "Week plan",
	ActionWeekPlansOwn:          "Week plan",
	ActionWeekPlanLevels:        "Week plan: levels and template",
	ActionAbsencesFamily:        "Report / cancel absence",
	ActionAbsencesChange:        "Report / cancel absence",
	ActionAbsencesRead:          "Report / cancel absence",
	ActionDailySettings:         "Settings of absences, bus, care and roll call",
	ActionBusRoutesRead:         "Settings of absences, bus, care and roll call",
	ActionBusRides:              "Meal / bus / care bookings",
	ActionCareOffersRead:        "Meal / bus / care bookings",
}

// rowOf are the RPCs whose row of PROFILES §3 is another than the one of their action.
var rowOf = map[string]string{
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolStudents":      "Enrol several students at once",
	"/schulkern.account.v1.AccountService/CreateApiKey":             "Own API keys",
	"/schulkern.account.v1.AccountService/ListApiKeys":              "Own API keys",
	"/schulkern.account.v1.AccountService/RevokeApiKey":             "Own API keys",
	"/schulkern.core.v1.GovernanceService/ListSchoolApiKeys":        "API access of the school and every key of the school",
	"/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey":       "API access of the school and every key of the school",
	"/schulkern.core.v1.ContactListService/SaveContactListSettings": "Who sees which children on the telephone list and the class list",
	"/schulkern.core.v1.SchoolYearService/GetYearPreparation":       "School year in preparation: read",
	"/schulkern.core.v1.SchoolYearService/ListYearStudents":         "School year in preparation: read",
}

// stepUp are the RPCs that ask for a second factor not older than ten minutes (auth.StepUp); a key has no second
// factor, so a call with a key answers FAILED_PRECONDITION "step_up_required" and the action is done in the browser.
// CreateStaff asks for it only when the new account gets roles, SavePickupRestriction only when a recorded one
// holds on fewer days or names another account.
var stepUp = map[string]bool{
	"/schulkern.core.v1.MasterDataService/CreateStaff":                    true,
	"/schulkern.core.v1.MasterDataService/SetRoles":                       true,
	"/schulkern.core.v1.MasterDataService/SaveCoachSettings":              true,
	"/schulkern.core.v1.StaffService/ApproveStaffRecovery":                true,
	"/schulkern.core.v1.StaffService/OpenStaffRecovery":                   true,
	"/schulkern.core.v1.StaffService/PlanStaffExit":                       true,
	"/schulkern.core.v1.StaffService/LiftStaffExit":                       true,
	"/schulkern.core.v1.StaffService/CompleteStaffHandover":               true,
	"/schulkern.core.v1.AdapterService/ApplyRoster":                       true,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":        true,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":               true,
	"/schulkern.account.v1.AccountService/EndAllSessions":                 true,
	"/schulkern.account.v1.AccountService/RemovePasskey":                  true,
	"/schulkern.account.v1.AccountService/CreateApiKey":                   true,
	"/schulkern.account.v1.DeviceService/PairDevice":                      true,
	"/schulkern.health.v1.HealthService/OpenEmergencyCard":                true,
	"/schulkern.health.v1.HealthService/ReadParentsNote":                  true,
	"/schulkern.health.v1.HealthService/ReadHealthInSingleCase":           true,
	"/schulkern.safety.v1.RollCallService/GetRollCallChild":               true,
	"/schulkern.health.v1.EmergencyListService/GetImportantInfo":          true,
	"/schulkern.health.v1.EmergencyListService/SaveImportantInfo":         true,
	"/schulkern.health.v1.EmergencyListService/DecideImportantInfoReport": true,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyList":          true,
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList":        true,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormChanges":           true,
	"/schulkern.core.v1.FamilyFormService/DecideFamilyFormChange":         true,
	"/schulkern.core.v1.ChildListService/ReadChildList":                   true,
	"/schulkern.core.v1.ChildListService/PrintChildList":                  true,
	"/schulkern.comm.v1.ListRequestService/GetListRequest":                true,
	"/schulkern.comm.v1.ListRequestService/SendListRequest":               true,
	"/schulkern.comm.v1.ListRequestService/ExtendListRequest":             true,
	"/schulkern.core.v1.DocumentService/SaveDocumentKind":                 true,
	"/schulkern.core.v1.DocumentService/RemoveDocumentKind":               true,
	"/schulkern.core.v1.DocumentService/SendDocumentLetter":               true,
	"/schulkern.core.v1.DocumentService/OpenDocument":                     true,
	"/schulkern.core.v1.DocumentService/CheckDocument":                    true,
	"/schulkern.core.v1.DocumentService/ReturnDocument":                   true,
	"/schulkern.core.v1.DocumentService/DeleteDocument":                   true,
	"/schulkern.core.v1.DocumentService/SettleDeletedDocument":            true,
	"/schulkern.core.v1.DocumentService/CorrectDocument":                  true,
	"/schulkern.core.v1.DocumentService/SetDocumentMark":                  true,
	"/schulkern.health.v1.DiagnosisService/GetDiagnosis":                  true,
	"/schulkern.health.v1.DiagnosisService/SaveDiagnosis":                 true,
	"/schulkern.health.v1.DiagnosisService/CheckDiagnosisDocument":        true,
	"/schulkern.health.v1.DiagnosisService/DeleteDiagnosisDocument":       true,
	"/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument":         true,
	"/schulkern.health.v1.DiagnosisService/ListDiagnoses":                 true,
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":                true,
	"/schulkern.logins.v1.LoginsService/RevealLogin":                      true,
	"/schulkern.logins.v1.LoginsService/PrintLogins":                      true,
	"/schulkern.logins.v1.LoginsService/SaveLogins":                       true,
	"/schulkern.core.v1.PickupService/SavePickupRestriction":              true,
	"/schulkern.core.v1.PickupService/EndPickupRestriction":               true,
}

// StepUpCondition says when a marked RPC asks for the second factor: "roles" for CreateStaff, which asks only when the
// new account gets roles, "shorter" for SavePickupRestriction, which asks only for fewer days and for another account, "info" for GetRollCallChild, which asks
// only for the important information, "health" for a list of children, which asks when it has a column of the health tier, "filter" for the
// request to the parents, which asks when such a column narrows the list; "" where it always asks.
func StepUpCondition(fullMethod string) string {
	switch fullMethod {
	case "/schulkern.core.v1.MasterDataService/CreateStaff":
		return "roles"
	case "/schulkern.core.v1.PickupService/SavePickupRestriction":
		return "shorter"
	case "/schulkern.safety.v1.RollCallService/GetRollCallChild":
		return "info"
	case "/schulkern.core.v1.ChildListService/ReadChildList", "/schulkern.core.v1.ChildListService/PrintChildList":
		return "health"
	case "/schulkern.comm.v1.ListRequestService/GetListRequest", "/schulkern.comm.v1.ListRequestService/SendListRequest", "/schulkern.comm.v1.ListRequestService/ExtendListRequest":
		return "filter"
	}
	return ""
}

// StepUpRPC reports whether the RPC asks for a recent second factor.
func StepUpRPC(fullMethod string) bool { return stepUp[fullMethod] }

// StepUpRPCs lists them (the tests compare them with the generated code).
func StepUpRPCs() []string {
	out := make([]string, 0, len(stepUp))
	for m := range stepUp {
		out = append(out, m)
	}
	return out
}

// ActionRow is the row of PROFILES §3 an RPC stands for; "" for an RPC without a rule.
func ActionRow(fullMethod string) string {
	if row, ok := rowOf[fullMethod]; ok {
		return row
	}
	if a, ok := rpcRules[fullMethod]; ok {
		return actionRows[a]
	}
	return ""
}

// ActionRows lists every row text this file knows (the tests find each in PROFILES §3).
func ActionRows() []string {
	seen := map[string]bool{}
	var out []string
	for _, row := range actionRows {
		if !seen[row] {
			seen[row] = true
			out = append(out, row)
		}
	}
	for _, row := range rowOf {
		if !seen[row] {
			seen[row] = true
			out = append(out, row)
		}
	}
	return out
}

// AllowedRoles are the roles that pass the RPC's rule, by name and in the order of the roles ("SECRETARY",
// "SCHOOL_ADMIN"). A service may narrow it further by the person's relations (her own coachees, her own offerings).
// An RPC without a rule has none.
func AllowedRoles(fullMethod string) []string {
	a, ok := rpcRules[fullMethod]
	if !ok {
		return nil
	}
	var out []string
	for bit := RoleGuardian; bit <= RoleDPOAuditor; bit <<= 1 {
		if Allow(Subject{UserID: "docs", Roles: bit}, a) {
			out = append(out, bit.String())
		}
	}
	return out
}

// RoleNames are the names of every role, in the order of the roles.
func RoleNames() []string { return append([]string(nil), roleNames[:]...) }
