package authz

import "strings"

// Personal API keys (slice 1D.20; REQ-TECH-SEC-014, ADR-29, API-AND-MCP §4): a call with a key is decided like a
// call of its person (AllowRPC with her roles of the moment, only those the key holds), and two more marks decide
// what a key never does and what a key that only reads may do.

// browserOnly are the RPCs a key never calls (PERMISSION_DENIED "browser_only"): the keys themselves, the live
// stream, the own sign-in methods, sessions and appearance (they belong to a browser session) and test-build
// feedback (bound to the session's demo state).
var browserOnly = map[string]bool{
	"/schulkern.account.v1.AccountService/CreateApiKey":                 true,
	"/schulkern.account.v1.AccountService/ListApiKeys":                  true,
	"/schulkern.account.v1.AccountService/RevokeApiKey":                 true,
	"/schulkern.core.v1.GovernanceService/ListSchoolApiKeys":            true,
	"/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey":           true,
	"/schulkern.events.v1.EventService/Subscribe":                       true,
	"/schulkern.account.v1.AccountService/GetSignInMethods":             true,
	"/schulkern.account.v1.AccountService/GetPush":                      true,
	"/schulkern.account.v1.AccountService/SetPush":                      true,
	"/schulkern.account.v1.AccountService/RenewPush":                    true,
	"/schulkern.account.v1.AccountService/ListSessions":                 true,
	"/schulkern.account.v1.AccountService/EndSession":                   true,
	"/schulkern.account.v1.AccountService/EndAllSessions":               true,
	"/schulkern.account.v1.AccountService/RemovePasskey":                true,
	"/schulkern.account.v1.AccountService/SetAppearance":                true,
	"/schulkern.core.v1.StaffService/OpenStaffRecovery":                 true, // a check in person and two people
	"/schulkern.core.v1.StaffService/ApproveStaffRecovery":              true,
	"/schulkern.core.v1.StaffService/WithdrawStaffRecovery":             true,
	"/schulkern.core.v1.StaffService/DeclineStaffRecovery":              true,
	"/schulkern.core.v1.FeedbackService/Send":                           true,
	"/schulkern.core.v1.FeedbackService/ListMine":                       true,
	"/schulkern.account.v1.CalendarService/ListCalendarFeeds":           true,
	"/schulkern.account.v1.CalendarService/ExportCalendar":              true,
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed":          true,
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":           true,
	"/schulkern.core.v1.OfficeCalendarService/ListPersonCalendars":      true,
	"/schulkern.core.v1.OfficeCalendarService/ExportPersonCalendar":     true,
	"/schulkern.core.v1.OfficeCalendarService/CreatePersonCalendarFeed": true,
	"/schulkern.core.v1.OfficeCalendarService/RenewPersonCalendarFeed":  true,

	// Every child of the school in one answer never leaves it through a key (REQ-CUST-GOV-049, -052, -062, -065, REQ-CUST-COMM-019); the lists of core are streams.
	"/schulkern.core.v1.ContactListService/GetClassList":                 true,
	"/schulkern.core.v1.ContactListService/ExportClassListPdf":           true,
	"/schulkern.core.v1.ContactListService/GetCoachList":                 true,
	"/schulkern.core.v1.ContactListService/ExportCoachListPdf":           true,
	"/schulkern.core.v1.ContactListService/GetPhoneList":                 true,
	"/schulkern.core.v1.ContactListService/ExportPhoneList":              true,
	"/schulkern.core.v1.SchoolYearService/ListYearStudents":              true,
	"/schulkern.comm.v1.PhoneListService/GetSchoolPhoneList":             true,
	"/schulkern.comm.v1.PhoneListService/ExportPhoneListPdf":             true,
	"/schulkern.comm.v1.ConferenceRoundService/GetConferenceRound":       true,
	"/schulkern.comm.v1.ConferenceRoundService/ExportConferenceRoundPdf": true,
	// What was said about a child in a conference (REQ-CUST-COMM-028, -029).
	"/schulkern.comm.v1.ConferenceNoteService/ListConferenceNotes":       true,
	"/schulkern.comm.v1.ConferenceNoteService/SaveConferenceNote":        true,
	"/schulkern.comm.v1.ConferenceNoteService/ShareConferenceNote":       true,
	"/schulkern.comm.v1.ConferenceNoteService/GetShortTalkForm":          true,
	"/schulkern.comm.v1.ConferenceNoteService/SaveShortTalk":             true,
	"/schulkern.comm.v1.ConferenceNoteService/RemoveShortTalk":           true,
	"/schulkern.comm.v1.ConferenceNoteService/ListSharedConferenceNotes": true,
	"/schulkern.meals.v1.LunchListService/GetLunchList":                  true,
	"/schulkern.safety.v1.AttendanceService/GetAttendance":               true,
	"/schulkern.meals.v1.LunchListService/ExportLunchWeek":               true,
	"/schulkern.safety.v1.AttendanceService/ExportAttendanceWeek":        true,
	// A missing child: whoever knows of her acts herself, and the answer of a guardian is hers.
	"/schulkern.safety.v1.MissingCaseService/ListOpenCases":     true,
	"/schulkern.safety.v1.MissingCaseService/GetMissingCase":    true,
	"/schulkern.safety.v1.MissingCaseService/TellParents":       true,
	"/schulkern.safety.v1.MissingCaseService/SetPoliceInformed": true,
	"/schulkern.safety.v1.MissingCaseService/AnswerMissingCase": true,
	"/schulkern.safety.v1.MissingCaseService/CloseMissingCase":  true,
	// The check-in lists hold every child of a site, and whoever ticks stands before them.
	"/schulkern.safety.v1.RollCallService/GetRollCalls":             true,
	"/schulkern.safety.v1.RollCallService/MarkRollCall":             true,
	"/schulkern.safety.v1.RollCallService/FinishRollCall":           true,
	"/schulkern.safety.v1.RollCallService/GetRollCallChild":         true,
	"/schulkern.safety.v1.RollCallService/GetAttendanceOverview":    true,
	"/schulkern.safety.v1.RollCallService/ExportAttendanceOverview": true,
	"/schulkern.safety.v1.MissingCaseService/TakeMissingCase":       true,
	"/schulkern.safety.v1.MissingCaseService/AddMissingCall":        true,
	// An alarm is started, counted and ended by people at the school, and its list holds every child there.
	"/schulkern.safety.v1.AttendanceService/ListRunningEvacuations": true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLists":     true,
	"/schulkern.safety.v1.AttendanceService/StartEvacuation":        true,
	"/schulkern.safety.v1.AttendanceService/TurnIntoEmergency":      true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuation":          true,
	"/schulkern.safety.v1.AttendanceService/MarkEvacuation":         true,
	"/schulkern.safety.v1.AttendanceService/EndEvacuation":          true,
	"/schulkern.safety.v1.AttendanceService/AnswerOpenPerson":       true,
	"/schulkern.safety.v1.AttendanceService/ListEvacuations":        true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLog":       true,
	// An answer to an anonymous survey: a command with a key writes an audit row with the person and the time (audit.APICall).
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey": true,
	// A stream.
	"/schulkern.epochs.v1.SurveyService/ExportSurveyResults": true,

	// A stream, and files from the disk of whoever sits there.
	"/schulkern.core.v1.SchoolDatesService/ExportDateLetterPdf": true,
	"/schulkern.core.v1.SchoolDatesService/PreviewHolidayFile":  true,
	"/schulkern.core.v1.SchoolDatesService/ImportHolidayFile":   true,

	"/schulkern.meals.v1.MealImportService/DryRunMealImport": true,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":  true,

	"/schulkern.epochs.v1.CatalogImportService/DryRunCatalogImport": true,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":  true,
	"/schulkern.epochs.v1.CatalogImportService/GetCatalogImportRun": true,
}

// browserOnlyPackages are the proto packages whose every RPC stays in the browser: the health tier, the week plans with their look back and the children's logins for
// external services, whose sealed fields never leave the school through a key (ADR-29), and the pairing of the shared devices.
var browserOnlyPackages = []string{"/schulkern.health.", "/schulkern.logins.", "/schulkern.weekplans.", "/schulkern.account.v1.DeviceService/",
	// The form of the families holds all of it: health data, the AHV number, what the school asks.
	"/schulkern.core.v1.FamilyFormService/",
	// What the families allow, with who answered what.
	"/schulkern.core.v1.PermissionService/", "/schulkern.core.v1.DocumentService/",
	// Who came for a trial, the addresses of the families, and signatures.
	"/schulkern.core.v1.LetterService/", "/schulkern.core.v1.CommuneService/",
	// Whatever the school knows about its children, put together by the reader.
	"/schulkern.core.v1.ChildListService/", "/schulkern.comm.v1.ListRequestService/"}

// BrowserOnlyRPC reports whether a key may never call the RPC.
func BrowserOnlyRPC(fullMethod string) bool {
	if browserOnly[fullMethod] {
		return true
	}
	for _, p := range browserOnlyPackages {
		if strings.HasPrefix(fullMethod, p) {
			return true
		}
	}
	return false
}

// reads are the RPCs that only read: a key of the mode "read only" may call them and nothing else
// (PERMISSION_DENIED "read_only_key"). An RPC whose request carries an idempotency_key is a command and never
// listed (a test holds it). An export that records its run, a dry run that stores its upload and marking
// notifications read write something, so they are not listed (slice 1D.23 decides on the dry run).
var reads = map[string]bool{
	"/schulkern.core.v1.SessionService/WhoAmI":                                  true,
	"/schulkern.account.v1.AccountService/ListNotifications":                    true,
	"/schulkern.account.v1.AccountService/GetNotificationPreferences":           true,
	"/schulkern.account.v1.AccountService/GetSignInMethods":                     true,
	"/schulkern.account.v1.AccountService/GetPush":                              true,
	"/schulkern.account.v1.AccountService/ListSessions":                         true,
	"/schulkern.account.v1.AccountService/ListApiKeys":                          true,
	"/schulkern.core.v1.FeedbackService/ListMine":                               true,
	"/schulkern.core.v1.FamilyService/ListMyChildren":                           true,
	"/schulkern.core.v1.EmergencyContactService/ListEmergencyContacts":          true,
	"/schulkern.core.v1.ContactListService/GetContactPersons":                   true,
	"/schulkern.core.v1.ContactListService/GetContactRoles":                     true,
	"/schulkern.core.v1.ContactListService/GetRoleHolders":                      true,
	"/schulkern.core.v1.MasterDataService/GetDashboard":                         true,
	"/schulkern.core.v1.MasterDataService/ListPeople":                           true,
	"/schulkern.safety.v1.MissingCaseService/ListOpenCases":                     true,
	"/schulkern.safety.v1.MissingCaseService/GetMissingCase":                    true,
	"/schulkern.safety.v1.MissingCaseService/GetSafetySettings":                 true,
	"/schulkern.safety.v1.RollCallService/GetRollCalls":                         true,
	"/schulkern.safety.v1.RollCallService/GetRollCallSettings":                  true,
	"/schulkern.safety.v1.RollCallService/GetAttendanceOverview":                true,
	"/schulkern.epochs.v1.DaySheetService/ListModuleCheckIns":                   true,
	"/schulkern.absences.v1.AbsenceService/GetAbsenceWeek":                      true,
	"/schulkern.meals.v1.LunchListService/GetLunchList":                         true,
	"/schulkern.safety.v1.AttendanceService/GetAttendance":                      true,
	"/schulkern.safety.v1.AttendanceService/ListRunningEvacuations":             true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLists":                 true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuation":                      true,
	"/schulkern.safety.v1.AttendanceService/ListEvacuations":                    true,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLog":                   true,
	"/schulkern.core.v1.VisitService/ListVisits":                                true,
	"/schulkern.core.v1.SchoolDatesService/PreviewHolidayFile":                  true,
	"/schulkern.core.v1.StaffPlanService/ListStaffPlans":                        true,
	"/schulkern.core.v1.StaffPlanService/GetMyStaffWeek":                        true,
	"/schulkern.core.v1.StaffService/GetStaffStanding":                          true,
	"/schulkern.core.v1.StaffService/PreviewStaffExit":                          true,
	"/schulkern.core.v1.MasterDataService/GetPerson":                            true,
	"/schulkern.core.v1.MasterDataService/ListClasses":                          true,
	"/schulkern.core.v1.MasterDataService/GetCoaching":                          true,
	"/schulkern.core.v1.MasterDataService/GetOwnDeputies":                       true,
	"/schulkern.core.v1.MasterDataService/GetInvitations":                       true,
	"/schulkern.core.v1.MasterDataService/GetGuardianDefaults":                  true,
	"/schulkern.core.v1.PickupService/FindPickupPersons":                        true,
	"/schulkern.core.v1.PickupService/ListPickupRestrictions":                   true,
	"/schulkern.core.v1.PickupService/GetPickupList":                            true,
	"/schulkern.core.v1.FamilyChangeService/ListFamilyChanges":                  true,
	"/schulkern.core.v1.AdapterService/GetSyncRun":                              true,
	"/schulkern.core.v1.AdapterService/DryRunRoster":                            true,
	"/schulkern.core.v1.SettingsService/GetSchoolSettings":                      true,
	"/schulkern.core.v1.SettingsService/GetTheme":                               true,
	"/schulkern.core.v1.GovernanceService/ListAuditEntries":                     true,
	"/schulkern.core.v1.GovernanceService/ListSchoolApiKeys":                    true,
	"/schulkern.core.v1.OverrideService/ListOverrideRequests":                   true,
	"/schulkern.core.v1.SchoolYearService/GetYearPreparation":                   true,
	"/schulkern.core.v1.SchoolYearService/GetYearSettings":                      true,
	"/schulkern.core.v1.SchoolYearService/ListYearStudents":                     true,
	"/schulkern.core.v1.SchoolYearService/PreviewYearReset":                     true,
	"/schulkern.core.v1.ChoreService/ListChoreClasses":                          true,
	"/schulkern.core.v1.ChoreService/GetClassChores":                            true,
	"/schulkern.core.v1.ChoreService/ListFamilyChores":                          true,
	"/schulkern.core.v1.ChoreService/ExportChoreGrid":                           true,
	"/schulkern.core.v1.ChoreService/GetChorePlan":                              true,
	"/schulkern.core.v1.ChoreService/ListChoreRules":                            true,
	"/schulkern.epochs.v1.CatalogService/ListEpochs":                            true,
	"/schulkern.epochs.v1.CatalogService/ListLevelWorkloadBands":                true,
	"/schulkern.epochs.v1.CatalogService/ListMyOfferings":                       true,
	"/schulkern.epochs.v1.CatalogService/GetOffering":                           true,
	"/schulkern.epochs.v1.CatalogService/GetWeekProgramme":                      true,
	"/schulkern.epochs.v1.CatalogService/ListEpochOfferings":                    true,
	"/schulkern.epochs.v1.CatalogService/SearchStudents":                        true,
	"/schulkern.epochs.v1.CatalogService/ListOfferingTypes":                     true,
	"/schulkern.epochs.v1.ModuleService/ListMyModules":                          true,
	"/schulkern.epochs.v1.ModuleService/ListAllModules":                         true,
	"/schulkern.epochs.v1.ModuleService/GetModule":                              true,
	"/schulkern.epochs.v1.PlanService/GetWeekGrid":                              true,
	"/schulkern.epochs.v1.PlanService/GetPlan":                                  true,
	"/schulkern.epochs.v1.PlanService/SearchOfferings":                          true,
	"/schulkern.epochs.v1.PlanService/GetOfferingInfo":                          true,
	"/schulkern.epochs.v1.PlanService/ListPendingEnrolments":                    true,
	"/schulkern.epochs.v1.CoachService/ListCoachees":                            true,
	"/schulkern.epochs.v1.CoachService/GetCoacheePlan":                          true,
	"/schulkern.epochs.v1.TeacherService/GetTeacherWeek":                        true,
	"/schulkern.epochs.v1.TeacherService/GetTeacherOffering":                    true,
	"/schulkern.epochs.v1.TeacherService/FindStudents":                          true,
	"/schulkern.epochs.v1.TeacherService/GetStudentWeekPlan":                    true,
	"/schulkern.epochs.v1.SelfModuleService/GetSelfModule":                      true,
	"/schulkern.epochs.v1.EnrolmentAdminService/GetEnrolmentOverview":           true,
	"/schulkern.epochs.v1.EnrolmentAdminService/GetOfferingEnrolments":          true,
	"/schulkern.epochs.v1.ExportService/GetExports":                             true,
	"/schulkern.epochs.v1.ExportService/ExportControlSheet":                     true,
	"/schulkern.epochs.v1.PlanService/GetWeekPlanPdf":                           true,
	"/schulkern.epochs.v1.PlanService/GetCataloguePdf":                          true,
	"/schulkern.epochs.v1.TimetableService/GetTimetable":                        true,
	"/schulkern.epochs.v1.TimetableService/GetTimetablePdf":                     true,
	"/schulkern.epochs.v1.TimetableService/ListTimetableParticipants":           true,
	"/schulkern.epochs.v1.TimetableService/ListFreeStudents":                    true,
	"/schulkern.epochs.v1.TimetableService/GetTimetableSettings":                true,
	"/schulkern.epochs.v1.EnrolmentRuleService/ListEnrolmentRules":              true,
	"/schulkern.epochs.v1.EpochCopyService/ListEpochCopies":                     true,
	"/schulkern.epochs.v1.EpochCopyService/GetTakenAlong":                       true,
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialDays":                    true,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialDay":                      true,
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialParticipants":            true,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialWeek":                     true,
	"/schulkern.epochs.v1.EnrolmentRuleService/GetPlacePriority":                true,
	"/schulkern.epochs.v1.PlanOverviewService/ListPlanOverviewLevels":           true,
	"/schulkern.epochs.v1.PlanTextService/ListPlanTexts":                        true,
	"/schulkern.epochs.v1.PlanTextService/ListOfferingTexts":                    true,
	"/schulkern.epochs.v1.CoachService/GetWeekOverviewPdf":                      true,
	"/schulkern.epochs.v1.DaySheetService/GetDaySheet":                          true,
	"/schulkern.epochs.v1.DaySheetService/ListNotThere":                         true,
	"/schulkern.epochs.v1.DaySheetService/GetDaySheetPdf":                       true,
	"/schulkern.epochs.v1.TeamDayService/GetTeamDay":                            true,
	"/schulkern.epochs.v1.TeamDayService/GetTeamDayPdf":                         true,
	"/schulkern.epochs.v1.CompletionService/GetCompletions":                     true,
	"/schulkern.epochs.v1.CompletionService/GetCompletionSheet":                 true,
	"/schulkern.epochs.v1.CompletionService/GetSelfModuleCompletion":            true,
	"/schulkern.epochs.v1.CompletionService/GetMyCompletions":                   true,
	"/schulkern.epochs.v1.SurveyService/ListSurveys":                            true,
	"/schulkern.epochs.v1.SurveyService/ListSurveyMissing":                      true,
	"/schulkern.epochs.v1.SurveyService/ListSurveyComments":                     true,
	"/schulkern.epochs.v1.SurveyService/GetSurveySettings":                      true,
	"/schulkern.epochs.v1.SurveyService/ListMySurveys":                          true,
	"/schulkern.epochs.v1.SurveyService/GetSurveyForm":                          true,
	"/schulkern.epochs.v1.SurveyService/ListSurveyResults":                      true,
	"/schulkern.epochs.v1.SurveyService/GetSurveyResults":                       true,
	"/schulkern.epochs.v1.CompletionService/GetSelfReflection":                  true,
	"/schulkern.epochs.v1.CompletionService/GetPlanReflections":                 true,
	"/schulkern.epochs.v1.ReflectionCatalogService/GetReflectionCatalog":        true,
	"/schulkern.epochs.v1.CompletionService/GetMyGoal":                          true,
	"/schulkern.epochs.v1.CompletionService/GetTimeLog":                         true,
	"/schulkern.meals.v1.MealService/GetFamilyMeals":                            true,
	"/schulkern.meals.v1.MealService/GetStudentMeals":                           true,
	"/schulkern.meals.v1.MealService/ListMealSubscriptions":                     true,
	"/schulkern.meals.v1.MealService/QuoteMeals":                                true,
	"/schulkern.meals.v1.MealService/ListMealStudents":                          true,
	"/schulkern.meals.v1.MealService/GetMealSettings":                           true,
	"/schulkern.meals.v1.MenuService/GetMenuWeek":                               true,
	"/schulkern.meals.v1.StaffMealService/GetMyStaffMeals":                      true,
	"/schulkern.meals.v1.StaffMealService/GetStaffMealOverview":                 true,
	"/schulkern.meals.v1.MealBillingService/GetMealExport":                      true,
	"/schulkern.meals.v1.MealService/GetKitchenDay":                             true,
	"/schulkern.epochs.v1.EvaluationService/GetCompletionReminders":             true,
	"/schulkern.epochs.v1.EvaluationService/GetCompletionProgress":              true,
	"/schulkern.epochs.v1.EvaluationService/ListLevelEvaluations":               true,
	"/schulkern.epochs.v1.EvaluationService/GetMyEvaluation":                    true,
	"/schulkern.epochs.v1.EvaluationService/GetOfferingFeedback":                true,
	"/schulkern.epochs.v1.EvaluationService/GetStudentFeedback":                 true,
	"/schulkern.epochs.v1.EvaluationService/GetYearSummary":                     true,
	"/schulkern.schedules.v1.ScheduleService/GetSchedule":                       true,
	"/schulkern.schedules.v1.ScheduleService/PreviewScheduleChange":             true,
	"/schulkern.schedules.v1.ScheduleService/ListScheduleRequests":              true,
	"/schulkern.schedules.v1.ScheduleService/GetScheduleSettings":               true,
	"/schulkern.epochs.v1.ReportService/GetEpochReport":                         true,
	"/schulkern.epochs.v1.ReportService/GetYearReport":                          true,
	"/schulkern.epochs.v1.ReportService/GetCoachStatistics":                     true,
	"/schulkern.epochs.v1.ReportService/GetSchoolStatistics":                    true,
	"/schulkern.epochs.v1.ReportService/ListTeacherYear":                        true,
	"/schulkern.epochs.v1.ReportService/GetOverviewSettings":                    true,
	"/schulkern.epochs.v1.ReportService/PreviewOverviewSettings":                true,
	"/schulkern.comm.v1.AnnouncementService/ListAnnouncements":                  true,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncement":                    true,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncementForm":                true,
	"/schulkern.comm.v1.AnnouncementService/CountAudience":                      true,
	"/schulkern.comm.v1.AnnouncementService/ListRegistrations":                  true,
	"/schulkern.comm.v1.AnnouncementService/GetReadReceipts":                    true,
	"/schulkern.comm.v1.AnnouncementService/ExportRegistrations":                true,
	"/schulkern.comm.v1.ConferenceService/ListFamilyConferences":                true,
	"/schulkern.comm.v1.ConferenceService/ListTeacherConferences":               true,
	"/schulkern.comm.v1.ConferenceService/GetConferenceForm":                    true,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferencePlans":             true,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceRounds":            true,
	"/schulkern.comm.v1.ConferenceRoundService/GetConferenceRound":              true,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceTimes":             true,
	"/schulkern.comm.v1.ConferenceNoteService/ListConferenceNotes":              true,
	"/schulkern.comm.v1.ConferenceNoteService/GetShortTalkForm":                 true,
	"/schulkern.comm.v1.ConferenceNoteService/ListSharedConferenceNotes":        true,
	"/schulkern.comm.v1.ConsentService/ListConsents":                            true,
	"/schulkern.comm.v1.ConsentService/ListTakedowns":                           true,
	"/schulkern.comm.v1.ChildCalendarService/GetChildCalendar":                  true,
	"/schulkern.comm.v1.MessageService/ListThreads":                             true,
	"/schulkern.comm.v1.MessageService/GetThread":                               true,
	"/schulkern.comm.v1.MessageService/GetThreadForm":                           true,
	"/schulkern.comm.v1.MessageService/GetOutOfOffice":                          true,
	"/schulkern.comm.v1.MessageService/GetQuietHours":                           true,
	"/schulkern.comm.v1.PhoneListService/GetPhoneList":                          true,
	"/schulkern.comm.v1.PhoneListService/GetPhoneEntries":                       true,
	"/schulkern.comm.v1.CommSettingsService/GetCommSettings":                    true,
	"/schulkern.learning.v1.YearReportTemplateService/ListYearReportTemplates":  true,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportTemplate":    true,
	"/schulkern.learning.v1.YearReportTemplateService/CheckYearReportSentences": true,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportPeople":      true,
	"/schulkern.learning.v1.YearReportService/ListYearReports":                  true,
	"/schulkern.learning.v1.YearReportService/ListOpenFields":                   true,
	"/schulkern.learning.v1.YearReportService/ListStudentYearReports":           true,
	"/schulkern.learning.v1.YearReportService/GetYearReport":                    true,
	"/schulkern.learning.v1.YearReportService/PreviewYearReport":                true,
	"/schulkern.learning.v1.YearReportService/GetYearReportFile":                true,
	"/schulkern.learning.v1.YearReportService/ListMyYearReports":                true,
	"/schulkern.learning.v1.YearReportService/GetFinishedYearReport":            true,
	"/schulkern.learning.v1.YearReportService/GetYearReportPrintFile":           true,
	"/schulkern.absences.v1.AbsenceService/GetFamilyAbsences":                   true,
	"/schulkern.absences.v1.AbsenceService/PreviewAbsence":                      true,
	"/schulkern.absences.v1.AbsenceService/ListAbsences":                        true,
	"/schulkern.bus.v1.BusRouteService/ListBusRoutes":                           true,
	"/schulkern.bus.v1.BusRouteService/ListBusRiders":                           true,
	"/schulkern.care.v1.CareOfferService/ListCareOffers":                        true,
	"/schulkern.safety.v1.BroadcastTemplateService/ListBroadcastTemplates":      true,
}

// ReadOnlyRPC reports whether the RPC only reads.
func ReadOnlyRPC(fullMethod string) bool { return reads[fullMethod] }

// ReadOnlyRPCs lists the RPCs that only read (the tests compare them with the generated code).
func ReadOnlyRPCs() []string {
	out := make([]string, 0, len(reads))
	for m := range reads {
		out = append(out, m)
	}
	return out
}

// openToNamed are the RPCs a guardian may still use for a child whom a pickup restriction keeps from her (REQ-CUST-SAFE-012, PROFILES §3), with the
// reason: they say nothing of where the child is or will be, or what she reads or does there is her own. Everything else is closed to her.
var openToNamed = map[string]string{
	"/schulkern.core.v1.PermissionService/ListPermissions":              "her own consents",
	"/schulkern.core.v1.PermissionService/AnswerPermission":             "her own consents",
	"/schulkern.account.v1.AccountService/ListNotifications":            "it judges every entry itself (notify.Renderer.Own)",
	"/schulkern.core.v1.FamilyService/ListMyChildren":                   "that the child is hers",
	"/schulkern.core.v1.ChoreService/ListFamilyChores":                  "what the child does in the class",
	"/schulkern.core.v1.ChoreService/GetClassChores":                    "what the child does in the class",
	"/schulkern.epochs.v1.ReportService/GetEpochReport":                 "how the child does at school",
	"/schulkern.epochs.v1.ReportService/GetEpochReportPdf":              "how the child does at school",
	"/schulkern.epochs.v1.ReportService/GetYearReport":                  "how the child does at school",
	"/schulkern.epochs.v1.ReportService/GetYearReportPdf":               "how the child does at school",
	"/schulkern.epochs.v1.EvaluationService/GetMyEvaluation":            "how the child does at school",
	"/schulkern.epochs.v1.SurveyService/ListMySurveys":                  "her own answer about the school",
	"/schulkern.epochs.v1.SurveyService/GetSurveyForm":                  "her own answer about the school",
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey":                   "her own answer about the school",
	"/schulkern.comm.v1.ConferenceService/ListFamilyConferences":        "her own conferences with the teachers",
	"/schulkern.comm.v1.ConferenceService/BookConference":               "her own conferences with the teachers",
	"/schulkern.comm.v1.ConferenceService/MoveConference":               "her own conferences with the teachers",
	"/schulkern.comm.v1.ConferenceService/CancelConference":             "her own conferences with the teachers",
	"/schulkern.comm.v1.ConferenceService/AnswerConference":             "her own conferences with the teachers",
	"/schulkern.comm.v1.AnnouncementService/ListAnnouncements":          "the letters; an event of the child is left out there",
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncement":            "the letters; an event of the child is left out there",
	"/schulkern.comm.v1.AnnouncementService/MarkAnnouncementRead":       "the letters; an event of the child is left out there",
	"/schulkern.comm.v1.ConsentService/ListConsents":                    "her own consents",
	"/schulkern.comm.v1.ConsentService/SetPhotoConsent":                 "her own consents",
	"/schulkern.comm.v1.ConsentService/AnswerConsent":                   "her own consents",
	"/schulkern.comm.v1.ChildCalendarService/GetChildCalendar":          "it says itself that the school tells it by phone, and nothing else",
	"/schulkern.comm.v1.MessageService/GetThreadForm":                   "her own conversations; who has the child in care now is left out there",
	"/schulkern.comm.v1.MessageService/ListThreads":                     "her own conversations; who has the child in care now is left out there",
	"/schulkern.comm.v1.MessageService/GetThread":                       "her own conversations; who has the child in care now is left out there",
	"/schulkern.comm.v1.MessageService/StartThread":                     "her own conversations; who has the child in care now is left out there",
	"/schulkern.comm.v1.MessageService/SendMessage":                     "her own conversations; who has the child in care now is left out there",
	"/schulkern.comm.v1.MessageService/MarkThreadRead":                  "her own conversations; who has the child in care now is left out there",
	"/schulkern.core.v1.SchoolDatesService/ChangeDateTeam":              "who of the team is there on a date of the school; it names no child",
	"/schulkern.core.v1.YearPartService/GetYearPart":                    "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/ConfirmYearPart":                "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/AddYearPartFeedback":            "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/SaveYearPart":                   "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/WithdrawYearPart":               "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/SendYearPartNews":               "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.YearPartService/SettleYearPartFeedback":         "parts of the next school year for the team; a child kept from her is in none of them (people.Keeper)",
	"/schulkern.core.v1.SchoolDatesService/ListSchoolDates":             "the dates of the school; those of the child's site and level are left out there",
	"/schulkern.learning.v1.YearReportService/ListMyYearReports":        "how the child does at school",
	"/schulkern.learning.v1.YearReportService/GetFinishedYearReport":    "how the child does at school",
	"/schulkern.learning.v1.YearReportService/GetYearReportFile":        "how the child does at school",
	"/schulkern.health.v1.HealthService/GetHealthProfile":               "her own consent and what she tells the school; who opened a card is not there",
	"/schulkern.health.v1.HealthService/GiveHealthConsent":              "her own consent and what she tells the school; who opened a card is not there",
	"/schulkern.health.v1.HealthService/RevokeHealthConsent":            "her own consent and what she tells the school; who opened a card is not there",
	"/schulkern.health.v1.HealthService/SaveHealthData":                 "her own consent and what she tells the school; who opened a card is not there",
	"/schulkern.health.v1.HealthService/AskForHealthConsent":            "her own consent and what she tells the school; who opened a card is not there",
	"/schulkern.health.v1.EmergencyListService/GetImportantInfo":        "what the team must know in an emergency, without who else wrote it",
	"/schulkern.health.v1.EmergencyListService/ReportImportantInfo":     "her own report, which waits for the office",
	"/schulkern.health.v1.EmergencyListService/SetEmergencyListConsent": "her own consents",
	"/schulkern.health.v1.DiagnosisService/GetDiagnosis":                "what she reads as a guardian with custody, without who else wrote or sent something",
	"/schulkern.health.v1.DiagnosisService/SetDiagnosisConsent":         "her own consents",
	"/schulkern.health.v1.DiagnosisService/DeleteDiagnosisDocument":     "her own document, which waits for the office",
	"/schulkern.absences.v1.AbsenceService/GetFamilyAbsences":           "what she reported herself, as she sent it",
	"/schulkern.absences.v1.AbsenceService/PreviewAbsence":              "her own report, without what follows from it",
	"/schulkern.absences.v1.AbsenceService/ReportAbsence":               "her own report, which waits for the office",
	"/schulkern.absences.v1.AbsenceService/TakeBackReport":              "her own report that waits",
	"/schulkern.meals.v1.MealService/GetFamilyMeals":                    "what is ordered and paid, as it was planned",
	"/schulkern.meals.v1.MealService/GetStudentMeals":                   "what is ordered and paid, as it was planned",
}

// judgesEverybody are the RPCs that judge for themselves what somebody named finds, in every role: the whole list a child stands on is closed to
// her, and a school without the child could not tell which list that is.
var judgesEverybody = map[string]bool{
	"/schulkern.comm.v1.PhoneListService/GetPhoneList":        true,
	"/schulkern.comm.v1.PhoneListService/GetSchoolPhoneList":  true,
	"/schulkern.comm.v1.PhoneListService/ExportPhoneListPdf":  true,
	"/schulkern.comm.v1.PhoneListService/GetPhoneEntries":     true,
	"/schulkern.comm.v1.PhoneListService/SavePhoneEntry":      true,
	"/schulkern.comm.v1.PhoneListService/RemovePhoneEntry":    true,
	"/schulkern.comm.v1.PhoneListService/ConfirmPhoneEntries": true,
}

// JudgesEverybody reports whether an RPC judges for itself what somebody finds whom a pickup restriction names, whatever she is at the school.
func JudgesEverybody(fullMethod string) bool { return judgesEverybody[fullMethod] }

// ClosedToNamed reports whether an RPC is refused to anybody at the school whom a pickup restriction names for a child, whatever the request says: it
// works on every child at once, so it can neither leave the child out nor tell nothing about her. Somebody else at the school does it.
func ClosedToNamed(fullMethod string) bool { return closedToNamed[fullMethod] != "" }

// closedToNamed are these RPCs with the reason.
var closedToNamed = map[string]string{
	"/schulkern.meals.v1.MealBillingService/ExportMealLines":       "the file says who pays for every child, and the bookkeeping needs all of it",
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList": "the paper hangs for the whole team, who would miss a child it leaves out",
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":         "the paper would pass for the whole list",
	// A saved line that leaves her out would change her ride without a word; one that asks about her tells her stop and her times. Whether a trip is
	// full counts her too.
	"/schulkern.bus.v1.BusRouteService/SaveBusRoute":    "the answer names every child whose ride changes, and which trips are full",
	"/schulkern.bus.v1.BusRouteService/RemoveBusRoute":  "the answer names every child whose ride changes, and which trips are full",
	"/schulkern.bus.v1.BusRouteService/SetStudentRides": "whether a trip is full tells who else rides it",
}

// JudgesNamed reports whether an RPC of openToNamed judges for itself what it shows her, in all her roles.
func JudgesNamed(fullMethod string) bool {
	return fullMethod == "/schulkern.account.v1.AccountService/ListNotifications"
}

// OpenToNamed reports whether a guardian may still use the RPC for a child whom a pickup restriction keeps from her.
func OpenToNamed(fullMethod string) bool { return openToNamed[fullMethod] != "" }

// readsAndLogs are reads that no key may use and whose name does not say that they are one; they keep in the access log or the audit trail what was opened.
var readsAndLogs = map[string]bool{
	"/schulkern.core.v1.ChildListService/ReadChildList":  true,
	"/schulkern.core.v1.ChildListService/PrintChildList": true,
	// The PDF of what goes to a commune; a child whom a pickup restriction keeps from the caller is not in it, and a sending with nobody else is not there.
	"/schulkern.core.v1.CommuneService/OpenConfirmations": true,
}

// Reads reports whether the RPC only reads or writes a file of what it reads (it may record that it ran), so its answer is a list, a page or a file.
func Reads(fullMethod string) bool {
	_, method, _ := strings.Cut(strings.TrimPrefix(fullMethod, "/"), "/")
	return reads[fullMethod] || readsAndLogs[fullMethod] || strings.HasPrefix(method, "Get") || strings.HasPrefix(method, "List") || strings.HasPrefix(method, "Export")
}
