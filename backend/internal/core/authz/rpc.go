package authz

// rpcRules maps every RPC, by its full gRPC method name, to the action it asks for: its row of
// PROFILES §3 (PROTO-CONTRACTS §5). An RPC that is not listed here is refused for everyone, and
// the matrix test (matrix_test.go) fails on every RPC of the generated code without a row.
var rpcRules = map[string]Action{
	"/schulkern.core.v1.SessionService/WhoAmI": ActionOwnSession,
	// The live stream: the person's own scopes only, which the server derives (internal/core/events).
	"/schulkern.events.v1.EventService/Subscribe": ActionOwnSession,
	"/schulkern.core.v1.FeedbackService/Send":     ActionOwnFeedback,
	"/schulkern.core.v1.FeedbackService/ListMine": ActionOwnFeedback,
	// The office's people (slice 1A.1). Linking guardians inside CreateStudent is checked again by
	// the service (ActionStaffAndLinks), and the dashboard's audit entries by ActionAuditRead.
	"/schulkern.core.v1.MasterDataService/GetDashboard": ActionPeople,
	"/schulkern.core.v1.MasterDataService/ListPeople":   ActionPeople,
	"/schulkern.core.v1.MasterDataService/GetPerson":    ActionPersonRead,
	"/schulkern.core.v1.MasterDataService/ListClasses":  ActionPeople,
	// Klassen und Coaches (slice 1A.8): "coach assignment" belongs to the office.
	"/schulkern.core.v1.MasterDataService/GetCoaching":       ActionPeople,
	"/schulkern.core.v1.MasterDataService/MoveCoachees":      ActionPeople,
	"/schulkern.core.v1.MasterDataService/UndoCoachMove":     ActionPeople,
	"/schulkern.core.v1.MasterDataService/SaveCoachSettings": ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/SetCoachRole":      ActionStaffAndLinks,
	// A coach's deputy (slice 2D.19): ✓ secretary and school admin.
	"/schulkern.core.v1.MasterDataService/SetCoachDeputy":    ActionCoachDeputy,
	"/schulkern.core.v1.MasterDataService/RemoveCoachDeputy": ActionCoachDeputy,
	"/schulkern.core.v1.MasterDataService/GetOwnDeputies":    ActionCoachDeputy,
	"/schulkern.core.v1.MasterDataService/SaveClass":         ActionSettings,
	"/schulkern.core.v1.MasterDataService/ArchiveClass":      ActionSettings,
	"/schulkern.core.v1.MasterDataService/RestoreClass":      ActionSettings,
	"/schulkern.core.v1.MasterDataService/CreateStudent":     ActionPeople,
	"/schulkern.core.v1.MasterDataService/CreateStaff":       ActionStaffAndLinks,
	// Corrections, guardian links and rights, account locks (slice 1A.2).
	"/schulkern.core.v1.MasterDataService/UpdateStudent":        ActionPeople,
	"/schulkern.core.v1.MasterDataService/RemoveCorrection":     ActionPeople,
	"/schulkern.core.v1.MasterDataService/LinkGuardian":         ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/SetGuardianFlags":     ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/UnlinkGuardian":       ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/LockAccount":          ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/UnlockAccount":        ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/GetGuardianDefaults":  ActionStaffAndLinks,
	"/schulkern.core.v1.MasterDataService/SaveGuardianDefaults": ActionStaffAndLinks,
	// The pickup restrictions, who may collect a child, and the contract to check after a change in a family (slice 9B.2).
	"/schulkern.core.v1.PickupService/ListPickupRestrictions":      ActionPickupRead,
	"/schulkern.core.v1.PickupService/SavePickupRestriction":       ActionPickupRestrict,
	"/schulkern.core.v1.PickupService/EndPickupRestriction":        ActionPickupRestrict,
	"/schulkern.core.v1.PickupService/FindPickupPersons":           ActionPickupRestrict,
	"/schulkern.core.v1.PickupService/GetPickupList":               ActionPickupList,
	"/schulkern.core.v1.FamilyChangeService/ListFamilyChanges":     ActionFamilyChanges,
	"/schulkern.core.v1.FamilyChangeService/CompleteContractCheck": ActionFamilyChanges,
	// Roles (slice 1A.3): the school admin alone.
	"/schulkern.core.v1.MasterDataService/SetRoles": ActionStaffRoles,
	// A staff member's recovery (slice 5C.2): the office opens it, another school admin decides it.
	"/schulkern.core.v1.StaffService/GetStaffStanding":      ActionStaffRecovery,
	"/schulkern.core.v1.StaffService/PreviewStaffExit":      ActionStaffAndLinks,
	"/schulkern.core.v1.StaffService/PlanStaffExit":         ActionStaffAndLinks,
	"/schulkern.core.v1.StaffService/LiftStaffExit":         ActionStaffAndLinks,
	"/schulkern.core.v1.StaffService/CompleteStaffHandover": ActionStaffAndLinks,
	"/schulkern.core.v1.StaffService/WithdrawStaffRecovery": ActionStaffRecovery,
	"/schulkern.core.v1.StaffService/OpenStaffRecovery":     ActionStaffRecovery,
	"/schulkern.core.v1.StaffService/ApproveStaffRecovery":  ActionStaffAndLinks,
	"/schulkern.core.v1.StaffService/DeclineStaffRecovery":  ActionStaffAndLinks,
	// The roster sync (slice 1A.4): the office.
	"/schulkern.core.v1.AdapterService/DryRunRoster": ActionRosterSync,
	"/schulkern.core.v1.AdapterService/ApplyRoster":  ActionRosterSync,
	"/schulkern.core.v1.AdapterService/GetSyncRun":   ActionRosterSync,
	// Invitations (slice 1A.6): the row "invitation waves", the office.
	"/schulkern.core.v1.MasterDataService/InvitePeople": ActionPeople,
	// Invitation waves (slice 1A.7): the same row, the office.
	"/schulkern.core.v1.MasterDataService/GetInvitations":    ActionPeople,
	"/schulkern.core.v1.MasterDataService/ResendInvitations": ActionPeople,
	"/schulkern.core.v1.MasterDataService/CorrectEmail":      ActionPeople,
	// Contact and statistics data, the class list (slice 1A.10): the office (the secretary's
	// "contact changes", PROFILES §3); the statistics travel with UpdateStudent.
	"/schulkern.core.v1.MasterDataService/UpdateGuardianContact": ActionPeople,
	"/schulkern.core.v1.MasterDataService/ExportClassList":       ActionPeople,
	// A student's real grade and class (REQ-CUST-GOV-069): the office, like her other master data.
	"/schulkern.core.v1.MasterDataService/SetStudentClass": ActionPeople,
	// A student's level by hand (slice 2D.15): her coach and the school admin; the service decides whose coachee.
	"/schulkern.core.v1.MasterDataService/SetStudentLevel": ActionStudentLevel,
	// A guardian's own children on the start page: the caller's own links only (empty for others).
	"/schulkern.core.v1.FamilyService/ListMyChildren": ActionOwnSession,
	// The own appearance and language (slice 1C.2): always the caller's own account.
	"/schulkern.account.v1.AccountService/SetAppearance": ActionOwnSession,
	// The shared tablets of the school (slice 3A.5).
	"/schulkern.account.v1.DeviceService/ListDevices":   ActionDevices,
	"/schulkern.account.v1.DeviceService/PairDevice":    ActionDevices,
	"/schulkern.account.v1.DeviceService/RevokeDevice":  ActionDevices,
	"/schulkern.account.v1.DeviceService/SetDeviceDays": ActionDevices,
	// The own notification list (slice 1A.9): always the caller's own entries; the service filters
	// them by SeesStudent and refuses another person's entry.
	"/schulkern.account.v1.AccountService/ListNotifications":     ActionOwnSession,
	"/schulkern.account.v1.AccountService/MarkNotificationsRead": ActionOwnSession,
	// The own choice how a topic reaches her by email (slice 2E.3): every signed-in person, her own choice only.
	"/schulkern.account.v1.AccountService/GetNotificationPreferences": ActionOwnSession,
	"/schulkern.account.v1.AccountService/SetNotificationPreference":  ActionOwnSession,
	// The pushes to the device of the own session (slice 8A.5).
	"/schulkern.account.v1.AccountService/GetPush":   ActionOwnSession,
	"/schulkern.account.v1.AccountService/SetPush":   ActionOwnSession,
	"/schulkern.account.v1.AccountService/RenewPush": ActionOwnSession,
	// The own sign-in methods (slice 1C.1): always the caller's own account.
	"/schulkern.account.v1.AccountService/GetSignInMethods": ActionOwnSession,
	// The own sessions (slice 1C.3): always the caller's own; signing all out needs a step-up.
	"/schulkern.account.v1.AccountService/ListSessions":   ActionOwnSession,
	"/schulkern.account.v1.AccountService/EndSession":     ActionOwnSession,
	"/schulkern.account.v1.AccountService/EndAllSessions": ActionOwnSession,
	// The own passkeys (slice 5C.1): removing one needs a step-up or a fresh sign-in.
	"/schulkern.account.v1.AccountService/RemovePasskey": ActionOwnSession,
	// The own API keys (slice 1D.20): every signed-in person, her own keys only; the service checks the school's
	// setting and the step-up. A key never calls them (BrowserOnlyRPC).
	"/schulkern.account.v1.AccountService/CreateApiKey": ActionOwnSession,
	"/schulkern.account.v1.AccountService/ListApiKeys":  ActionOwnSession,
	"/schulkern.account.v1.AccountService/RevokeApiKey": ActionOwnSession,
	// The own calendar file and subscription links (slice 2E.2): every signed-in person, her own calendars only; the service
	// decides which kinds she has from her relations. A key never calls them (BrowserOnlyRPC).
	"/schulkern.account.v1.CalendarService/ListCalendarFeeds":  ActionOwnSession,
	"/schulkern.account.v1.CalendarService/ExportCalendar":     ActionOwnSession,
	"/schulkern.account.v1.CalendarService/CreateCalendarFeed": ActionOwnSession,
	"/schulkern.account.v1.CalendarService/RenewCalendarFeed":  ActionOwnSession,
	// Every key of the school (slice 1D.20): the row "API access of the school and every key of the school", the
	// school admin alone.
	"/schulkern.core.v1.GovernanceService/ListSchoolApiKeys":  ActionSettings,
	"/schulkern.core.v1.GovernanceService/RevokeSchoolApiKey": ActionSettings,
	// The calendars of other people (slice 5A.4): the secretary and the school admin.
	"/schulkern.core.v1.OfficeCalendarService/ListPersonCalendars":      ActionOthersCalendars,
	"/schulkern.core.v1.OfficeCalendarService/ExportPersonCalendar":     ActionOthersCalendars,
	"/schulkern.core.v1.OfficeCalendarService/CreatePersonCalendarFeed": ActionOthersCalendars,
	"/schulkern.core.v1.OfficeCalendarService/RenewPersonCalendarFeed":  ActionOthersCalendars,
	// The school settings (slice 1B.1): everyone signed in reads them, the school admin saves them.
	"/schulkern.core.v1.SettingsService/GetSchoolSettings":  ActionSettingsRead,
	"/schulkern.core.v1.SettingsService/SaveSchoolSettings": ActionSettings,
	// The weekly grid (slice 1B.2): the school admin, like the other settings.
	"/schulkern.core.v1.SettingsService/SaveTimeWindows": ActionSettings,
	"/schulkern.core.v1.SettingsService/SaveTimeGrid":    ActionSettings,
	"/schulkern.core.v1.SettingsService/DeleteTimeGrid":  ActionSettings,
	// The subject colours (slice 2A.11): the row "Subject colours (settings)", the school admin alone.
	"/schulkern.core.v1.SettingsService/SetSubjectColour": ActionSettings,
	// The school theme (slice 5A.1): the row "School theme", the school admin alone; everyone signed in reads it.
	"/schulkern.core.v1.SettingsService/GetTheme": ActionSettingsRead,
	"/schulkern.core.v1.SettingsService/SetTheme": ActionSettings,
	// The audit trail (slice 1B.3): the school admin and the DPO read it; no RPC writes it.
	"/schulkern.core.v1.GovernanceService/ListAuditEntries": ActionAuditRead,
	// The chore lists (slice 1D.1): the families and the staff of the class read them, the class
	// teacher and the school admin change them; the service decides on the class and the family.
	"/schulkern.core.v1.ChoreService/ListChoreClasses": ActionChoresRead,
	"/schulkern.core.v1.ChoreService/GetClassChores":   ActionChoresRead,
	"/schulkern.core.v1.ChoreService/ListFamilyChores": ActionChoresRead,
	"/schulkern.core.v1.ChoreService/ExportChoreGrid":  ActionChoresRead,
	"/schulkern.core.v1.ChoreService/AddChore":         ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/AssignChore":      ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/SetChoreCheck":    ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/RemoveChore":      ActionChoresWrite,
	// The lists by the epoch and the day, and the rules of the levels (REQ-CUST-OPS-040 to -044).
	"/schulkern.core.v1.ChoreService/GetChorePlan":          ActionChoresTeam,
	"/schulkern.core.v1.ChoreService/ChangeChore":           ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/RemoveChoreAssignment": ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/MarkChore":             ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/WaiveChore":            ActionChoresWrite,
	"/schulkern.core.v1.ChoreService/ListChoreRules":        ActionDailySettings,
	"/schulkern.core.v1.ChoreService/SaveChoreRules":        ActionDailySettings,
	// The staff plan (slice 7B.2): the office keeps it, everybody in it reads her own week and enters her own days; the service decides whose.
	"/schulkern.core.v1.StaffPlanService/ListStaffPlans":     ActionStaffPlan,
	"/schulkern.core.v1.StaffPlanService/SaveStaffPlan":      ActionStaffPlan,
	"/schulkern.core.v1.StaffPlanService/SaveStaffMember":    ActionStaffPlan,
	"/schulkern.core.v1.StaffPlanService/GetMyStaffWeek":     ActionStaffOwn,
	"/schulkern.core.v1.StaffPlanService/SaveStaffDay":       ActionStaffOwn,
	"/schulkern.core.v1.StaffPlanService/SaveStaffAbsence":   ActionStaffOwn,
	"/schulkern.core.v1.StaffPlanService/RemoveStaffAbsence": ActionStaffOwn,
	// The next school year (slice 11A.2a): the office.
	"/schulkern.core.v1.SchoolYearService/GetYearPreparation":   ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/ListYearStudents":     ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/SaveYearStudents":     ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/SetYearClassMove":     ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/AddYearStudent":       ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/SaveYearClass":        ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/RemoveYearClass":      ActionYearPrepare,
	"/schulkern.core.v1.SchoolYearService/GetYearSettings":      ActionYearDecide,
	"/schulkern.core.v1.SchoolYearService/SaveYearSettings":     ActionYearDecide,
	"/schulkern.core.v1.SchoolYearService/PreviewYearReset":     ActionYearDecide,
	"/schulkern.core.v1.SchoolYearService/ResetYearPreparation": ActionYearDecide,
	"/schulkern.core.v1.SchoolYearService/RemoveSchoolYear":     ActionYearDecide,
	// The epochs of the year (slice 2A.1, feature epochs): the row "School settings, rooms, subjects,
	// time windows, epochs of the year", the school admin alone (PROTO-CONTRACTS §5).
	"/schulkern.epochs.v1.CatalogService/ListEpochs":             ActionEpochsPrepare,
	"/schulkern.epochs.v1.CatalogService/SaveEpoch":              ActionEpochsPrepare,
	"/schulkern.epochs.v1.CatalogService/SetYearPlanningDate":    ActionSettings,
	"/schulkern.epochs.v1.CatalogService/ListLevelWorkloadBands": ActionSettings,
	"/schulkern.epochs.v1.CatalogService/SaveLevelWorkloadBands": ActionSettings,
	// The module catalog (slice 2A.2, feature epochs): teachers, the secretary and the school admin read
	// it; a teacher creates and edits her own modules, the school admin every one (the service decides
	// on the owner).
	"/schulkern.epochs.v1.ModuleService/ListMyModules":  ActionModulesRead,
	"/schulkern.epochs.v1.ModuleService/ListAllModules": ActionModulesRead,
	"/schulkern.epochs.v1.ModuleService/GetModule":      ActionModulesRead,
	"/schulkern.epochs.v1.ModuleService/CreateModule":   ActionModulesWrite,
	"/schulkern.epochs.v1.ModuleService/UpdateModule":   ActionModulesWrite,
	"/schulkern.epochs.v1.ModuleService/SetModuleRules": ActionModulesWrite,
	// Delete, archive and restore (slice 2A.9): the author, the school admin any (the service decides).
	"/schulkern.epochs.v1.ModuleService/DeleteModule":  ActionModulesWrite,
	"/schulkern.epochs.v1.ModuleService/ArchiveModule": ActionModulesWrite,
	"/schulkern.epochs.v1.ModuleService/RestoreModule": ActionModulesWrite,
	// The offerings (slice 2A.4): a teacher's own offerings and one offering (also for the families,
	// who see only released ones: the service answers NOT_FOUND for a draft); a teacher creates,
	// changes and releases the offerings she teaches, the school admin all (the service decides).
	"/schulkern.epochs.v1.CatalogService/ListMyOfferings": ActionModulesRead,
	"/schulkern.epochs.v1.CatalogService/GetOffering":     ActionOfferingsRead,
	"/schulkern.epochs.v1.CatalogService/CreateOffering":  ActionModulesWrite,
	"/schulkern.epochs.v1.CatalogService/UpdateOffering":  ActionModulesWrite,
	"/schulkern.epochs.v1.CatalogService/ReleaseOffering": ActionModulesWrite,
	// Copy and cancel (slice 2A.6): the offering's teachers, the school admin all (the service decides).
	"/schulkern.epochs.v1.CatalogService/CopyOffering":   ActionModulesWrite,
	"/schulkern.epochs.v1.CatalogService/CancelOffering": ActionModulesWrite,
	// The series of offerings (slice 2D.22): written like the offering.
	"/schulkern.epochs.v1.CatalogService/SaveOfferingSeries":     ActionModulesWrite,
	"/schulkern.epochs.v1.CatalogService/DissolveOfferingSeries": ActionModulesWrite,
	// The week programme (slice 2A.10): read by everyone who may see the offering, written by its
	// teachers and the school admin (the service decides).
	"/schulkern.epochs.v1.CatalogService/GetWeekProgramme":  ActionOfferingsRead,
	"/schulkern.epochs.v1.CatalogService/SaveWeekProgramme": ActionModulesWrite,
	// The office catalog (slice 2A.7): the offerings of an epoch for the row "Epochs: catalog and
	// offerings" (a draft only for its teachers and the office, the service decides); copying an
	// epoch's offerings is the row "School settings, rooms, subjects, time windows, epochs of the
	// year", the school admin alone (PROTO-CONTRACTS §5).
	"/schulkern.epochs.v1.CatalogService/ListEpochOfferings": ActionModulesRead,
	"/schulkern.epochs.v1.CatalogService/CopyEpochOfferings": ActionEpochsPrepare,
	// The copy of a whole epoch, the children taken along, the persons who prepare epochs (issue #559).
	"/schulkern.epochs.v1.EpochCopyService/ListEpochCopies":    ActionEpochsPrepare,
	"/schulkern.epochs.v1.EpochCopyService/UndoEpochCopy":      ActionEpochsPrepare,
	"/schulkern.epochs.v1.EpochCopyService/GetTakenAlong":      ActionEpochsPrepare,
	"/schulkern.epochs.v1.EpochCopyService/ChangeTakenAlong":   ActionEpochsPrepare,
	"/schulkern.epochs.v1.EpochCopyService/SaveEpochPreparers": ActionSettings,
	// The special days (issue #562): the service decides who prepares epochs, whose offering it is and who enrols a child.
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialDays":         ActionModulesRead,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialDay":           ActionModulesRead,
	"/schulkern.epochs.v1.SpecialDayService/SaveSpecialDay":          ActionEpochsPrepare,
	"/schulkern.epochs.v1.SpecialDayService/ReleaseSpecialDay":       ActionEpochsPrepare,
	"/schulkern.epochs.v1.SpecialDayService/DeleteSpecialDay":        ActionEpochsPrepare,
	"/schulkern.epochs.v1.SpecialDayService/SaveSpecialOffering":     ActionModulesWrite,
	"/schulkern.epochs.v1.SpecialDayService/ReleaseSpecialOffering":  ActionModulesWrite,
	"/schulkern.epochs.v1.SpecialDayService/DeleteSpecialOffering":   ActionModulesWrite,
	"/schulkern.epochs.v1.SpecialDayService/ListSpecialParticipants": ActionModulesRead,
	"/schulkern.epochs.v1.SpecialDayService/SetSpecialEnrolment":     ActionPlanBuild,
	"/schulkern.epochs.v1.SpecialDayService/SetOfferingCover":        ActionSettings,
	"/schulkern.epochs.v1.SpecialDayService/GetSpecialWeek":          ActionPlanBuild,
	// The level and site of the catalog view (slice 2E.8): every teacher and the school admin, for her own choice.
	"/schulkern.epochs.v1.CatalogService/SetCatalogScope": ActionCatalogScope,

	"/schulkern.epochs.v1.CatalogImportService/DryRunCatalogImport": ActionCatalogImport,
	"/schulkern.epochs.v1.CatalogImportService/ApplyCatalogImport":  ActionCatalogImport,
	"/schulkern.epochs.v1.CatalogImportService/GetCatalogImportRun": ActionCatalogImport,
	// The person picker of a personal offering (slice 2B.4): the people who write offerings.
	"/schulkern.epochs.v1.CatalogService/SearchStudents": ActionModulesRead,
	// The kinds (*Arten*) of the time grids (slice 2D.11): every signed-in role reads them (data every screen needs),
	// the school admin alone saves and removes them (the row of the school settings).
	"/schulkern.epochs.v1.CatalogService/ListOfferingTypes":  ActionSettingsRead,
	"/schulkern.epochs.v1.CatalogService/SaveOfferingTypes":  ActionSettings,
	"/schulkern.epochs.v1.CatalogService/DeleteOfferingType": ActionSettings,
	"/schulkern.epochs.v1.CatalogService/ListGridGradeRules": ActionSettings,
	"/schulkern.epochs.v1.CatalogService/SaveGridGradeRules": ActionSettings,
	// The coaching settings of the time grids (slice 2F.9c): read by every signed-in role, saved by the school admin.
	"/schulkern.epochs.v1.CatalogService/ListCoachingSettings": ActionSettingsRead,
	"/schulkern.epochs.v1.CatalogService/SaveCoachingSettings": ActionSettings,
	// The questions of the weekly and epoch reflection (slice 2F.11): the school admin alone; the other roles get them with a reflection.
	"/schulkern.epochs.v1.ReflectionCatalogService/GetReflectionCatalog":  ActionSettings,
	"/schulkern.epochs.v1.ReflectionCatalogService/SaveReflectionCatalog": ActionSettings,
	// The week planner (slice 2B.1): the row "Epoch plan: build and submit"; the service decides whose plan. The
	// grid of any student is read by every teacher as well (slice 2D.9, the service decides).
	"/schulkern.epochs.v1.PlanService/GetWeekGrid":       ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/GetPlan":           ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/Enrol":             ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/EnrolSeries":       ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/Withdraw":          ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/RemoveEnrolments":  ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/RestoreEnrolments": ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/SearchOfferings":   ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/GetOfferingInfo":   ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/SetAlternative":    ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/ConvertTrial":      ActionPlanBuild,
	// Submitting a plan (slice 2B.7): the same row; the service decides whose plan (the own one, or a
	// child without a login for a guardian with custody or academic view).
	"/schulkern.epochs.v1.PlanService/SubmitPlan": ActionPlanBuild,
	// The coach's plans (slice 2C.1): the row "Confirm an epoch plan, send it back, set the target band"; the
	// service decides whose coachee.
	// The coaching appointments (slice 2F.9d): the coach and the school admin change them, the service checks the coachee; the
	// student, her guardians, every teacher and the office read them, the service decides whose.
	"/schulkern.epochs.v1.CoachingService/SaveCoachingAppointment":   ActionCoachPlans,
	"/schulkern.epochs.v1.CoachingService/DeleteCoachingAppointment": ActionCoachPlans,
	"/schulkern.epochs.v1.CoachingService/ListCoachingAppointments":  ActionPlanBuild,
	"/schulkern.epochs.v1.CoachService/ListCoachees":                 ActionCoachPlans,
	"/schulkern.epochs.v1.CoachService/GetCoacheePlan":               ActionCoachPlans,
	"/schulkern.epochs.v1.CoachService/ConfirmPlan":                  ActionCoachPlans,
	"/schulkern.epochs.v1.CoachService/ReturnPlan":                   ActionCoachPlans,
	"/schulkern.epochs.v1.CoachService/SetTargetBand":                ActionCoachPlans,
	"/schulkern.epochs.v1.CoachService/SetCoachRemark":               ActionCoachPlans,
	"/schulkern.epochs.v1.ReportService/SetReportTargetPrint":        ActionCoachPlans,
	"/schulkern.epochs.v1.ReportService/SaveReportChoice":            ActionSchoolStatistics,
	"/schulkern.epochs.v1.ReportService/GetOverviewSettings":         ActionSettings,
	"/schulkern.epochs.v1.ReportService/PreviewOverviewSettings":     ActionSettings,
	"/schulkern.epochs.v1.ReportService/SaveOverviewSettings":        ActionSettings,
	// The offerings of another level for one student (slice 2D.13): her coach, the secretary and the school admin.
	"/schulkern.epochs.v1.PlanService/SetGridUnlock":         ActionGridUnlock,
	"/schulkern.epochs.v1.PlanService/UnlockGridForStudents": ActionGridUnlock,
	// Deciding pending enrolments and the teacher's week (slice 2C.2): the service decides whose offering or coachee.
	"/schulkern.epochs.v1.PlanService/ListPendingEnrolments": ActionDecideEnrolment,
	"/schulkern.epochs.v1.PlanService/DecideEnrolment":       ActionDecideEnrolment,
	// Removing a student from a whole-year series (slice 2D.23): her coach of the day, the teachers of the offerings and the school admin;
	// the service decides.
	"/schulkern.epochs.v1.PlanService/RemoveFromSeries":      ActionDecideEnrolment,
	"/schulkern.epochs.v1.PlanService/GetSeriesEnrolments":   ActionDecideEnrolment,
	"/schulkern.epochs.v1.TeacherService/GetTeacherWeek":     ActionDecideEnrolment,
	"/schulkern.epochs.v1.TeacherService/GetTeacherOffering": ActionStudentPlansRead,
	// The week plan of any student, read-only (slice 2D.9): every teacher and the school admin.
	"/schulkern.epochs.v1.TeacherService/FindStudents":       ActionStudentPlansRead,
	"/schulkern.epochs.v1.TeacherService/GetStudentWeekPlan": ActionStudentPlansRead,
	// Self modules (slice 2D.1): the row "Self modules: propose / decide"; propose and revise like the planner, decide
	// like a pending enrolment (the service decides whose coachee).
	"/schulkern.epochs.v1.SelfModuleService/GetSelfModule":      ActionPlanBuild,
	"/schulkern.epochs.v1.SelfModuleService/ProposeSelfModule":  ActionPlanBuild,
	"/schulkern.epochs.v1.SelfModuleService/ResubmitSelfModule": ActionPlanBuild,
	"/schulkern.epochs.v1.SelfModuleService/DecideSelfModule":   ActionDecideEnrolment,
	// The office's enrolments (slice 2B.6): the overview R secretary and ✓ school admin; adding to a waitlist
	// and enrolling over the maximum the school admin alone (PROFILES §3). Every teacher reads the overview, and any
	// offering through TeacherService.GetTeacherOffering (slice 2D.12); GetOfferingEnrolments stays the office's.
	"/schulkern.epochs.v1.EnrolmentAdminService/GetEnrolmentOverview":  ActionSchoolDataRead,
	"/schulkern.epochs.v1.EnrolmentAdminService/GetOfferingEnrolments": ActionEnrolmentsRead,
	"/schulkern.epochs.v1.EnrolmentAdminService/AddToWaitlist":         ActionEnrolmentsWrite,
	// Several students at once (slices 2D.5, 2D.20): the school admin, and a teacher (a class teacher for her own class, a teacher
	// of the offering for her offering; the service decides); the secretary never.
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolStudents": ActionOverrideRequests,
	// A place over the maximum (slice 2D.4): the school admin and the offering's teachers enrol, a coach of the student sends a
	// request to the teachers (the service decides which); the rule lets the teacher and the school admin in.
	"/schulkern.epochs.v1.EnrolmentAdminService/EnrolOverMaximum": ActionOverrideRequests,
	// The requests to the owners of soft rules (slice 2D.4): the owner (coach, offering's teacher, the author of an event) and the school admin.
	"/schulkern.core.v1.OverrideService/ListOverrideRequests":     ActionRuleOwner,
	"/schulkern.core.v1.OverrideService/DecideOverrideRequest":    ActionRuleOwner,
	"/schulkern.epochs.v1.EnrolmentAdminService/MoveEnrolment":    ActionEnrolmentsWrite,
	"/schulkern.epochs.v1.EnrolmentAdminService/SendPlanReminder": ActionEnrolmentsWrite,
	// The exports (slice 2E.1): every teacher downloads any participant list, the office also the enrolments and the history.
	"/schulkern.epochs.v1.ExportService/GetExports":         ActionExports,
	"/schulkern.epochs.v1.ExportService/ExportParticipants": ActionParticipantLists,
	"/schulkern.epochs.v1.ExportService/ExportEnrolments":   ActionExports,
	// The printouts (slice 2E.5): the control sheet as the participant lists, the week plan and the catalogue as the plan they print (the
	// service decides whose), the week overview of any coach for every teacher and the school admin.
	"/schulkern.epochs.v1.ExportService/ExportControlSheet": ActionParticipantLists,
	"/schulkern.epochs.v1.PlanService/GetWeekPlanPdf":       ActionPlanBuild,
	"/schulkern.epochs.v1.PlanService/GetCataloguePdf":      ActionPlanBuild,
	// The timetable of all offerings of an epoch (wish #356, "Timetable of all offerings of an epoch"): the service decides on the
	// view of staff or of a student and never names a participant to a family; the names are the participant lists' row.
	"/schulkern.epochs.v1.TimetableService/GetTimetable":              ActionOfferingsRead,
	"/schulkern.epochs.v1.TimetableService/GetTimetablePdf":           ActionOfferingsRead,
	"/schulkern.epochs.v1.TimetableService/ListTimetableParticipants": ActionParticipantLists,
	"/schulkern.epochs.v1.TimetableService/ListFreeStudents":          ActionParticipantLists,
	"/schulkern.epochs.v1.TimetableService/GetTimetableSettings":      ActionOfferingsRead,
	"/schulkern.epochs.v1.TimetableService/SaveTimetableSettings":     ActionSettings,
	// Who enrols the students of each level (issue #423, "School settings").
	"/schulkern.epochs.v1.EnrolmentRuleService/ListEnrolmentRules": ActionSettings,
	"/schulkern.epochs.v1.EnrolmentRuleService/SaveEnrolmentRule":  ActionSettings,
	// The school's default for the priority of grades (wish #441): the teachers read it in the form of an offering.
	"/schulkern.epochs.v1.EnrolmentRuleService/GetPlacePriority":  ActionParticipantLists,
	"/schulkern.epochs.v1.EnrolmentRuleService/SavePlacePriority": ActionSettings,
	// The week plans of many children (wish #457): the service decides whose; the setting of the levels is the school admin's.
	"/schulkern.epochs.v1.PlanOverviewService/GetPlanOverview":        ActionPlanOverview,
	"/schulkern.epochs.v1.PlanOverviewService/SavePlanOverviewChoice": ActionPlanOverview,
	"/schulkern.epochs.v1.PlanOverviewService/ExportWeekPlans":        ActionPlanOverview,
	"/schulkern.epochs.v1.PlanOverviewService/ListPlanOverviewLevels": ActionSettings,
	"/schulkern.epochs.v1.PlanOverviewService/SavePlanOverviewLevel":  ActionSettings,
	// The student's own text in her week plan (issue #426): the service decides on whose plan and which texts.
	"/schulkern.epochs.v1.PlanTextService/ListPlanTexts":     ActionPlanBuild,
	"/schulkern.epochs.v1.PlanTextService/SavePlanText":      ActionPlanBuild,
	"/schulkern.epochs.v1.PlanTextService/ListOfferingTexts": ActionParticipantLists,
	"/schulkern.epochs.v1.CoachService/GetWeekOverviewPdf":   ActionStudentPlansRead,
	// The day sheet and the marks *nicht da* (slice 2E.6): every teacher and the office read; marking is the office for every student and
	// a teacher for her own site and level, participants and coachees (the service decides with authz.MarksNotThere).
	"/schulkern.epochs.v1.DaySheetService/GetDaySheet":        ActionDaySheet,
	"/schulkern.epochs.v1.DaySheetService/ListNotThere":       ActionDaySheet,
	"/schulkern.epochs.v1.DaySheetService/GetDaySheetPdf":     ActionDaySheet,
	"/schulkern.epochs.v1.DaySheetService/SetNotThere":        ActionNotThere,
	"/schulkern.epochs.v1.DaySheetService/ClearNotThere":      ActionNotThere,
	"/schulkern.epochs.v1.DaySheetService/ListModuleCheckIns": ActionDaySheet,
	"/schulkern.epochs.v1.DaySheetService/TickModule":         ActionNotThere,
	"/schulkern.epochs.v1.DaySheetService/FinishModule":       ActionNotThere,
	// The completions of an offering (slice 2F.1): every teacher and the school admin read; a teacher records for her own offerings
	// (the service decides), the school admin for every one.
	"/schulkern.epochs.v1.CompletionService/GetCompletions":    ActionStudentPlansRead,
	"/schulkern.epochs.v1.CompletionService/RecordCompletions": ActionCompletionRecord,
	// The completion sheet of a participant and the completion of an approved self module (slice 2F.2): every teacher and the school
	// admin read; the student's coach and the school admin record a self module's completion (the service decides).
	"/schulkern.epochs.v1.CompletionService/GetCompletionSheet":         ActionStudentPlansRead,
	"/schulkern.epochs.v1.CompletionService/GetSelfModuleCompletion":    ActionStudentPlansRead,
	"/schulkern.epochs.v1.CompletionService/RecordSelfModuleCompletion": ActionCoachPlans,
	// The student's completions and her self-reflection (slice 2F.3): the roles of the plan builders pass, the service decides.
	// The anonymous surveys (slice 2H.1): the school admin keeps them, the family answers, teachers read their own results.
	"/schulkern.epochs.v1.SurveyService/ListSurveys":         ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/SaveSurvey":          ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/SendSurveyReminder":  ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/WithdrawSurvey":      ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/ListSurveyMissing":   ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/ListSurveyComments":  ActionSurveyResults,
	"/schulkern.epochs.v1.SurveyService/GetSurveySettings":   ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/SaveSurveySettings":  ActionSurveys,
	"/schulkern.epochs.v1.SurveyService/ListMySurveys":       ActionSurveyAnswer,
	"/schulkern.epochs.v1.SurveyService/GetSurveyForm":       ActionSurveyAnswer,
	"/schulkern.epochs.v1.SurveyService/AnswerSurvey":        ActionSurveyAnswer,
	"/schulkern.epochs.v1.SurveyService/ListSurveyResults":   ActionSurveyResults,
	"/schulkern.epochs.v1.SurveyService/GetSurveyResults":    ActionSurveyResults,
	"/schulkern.epochs.v1.SurveyService/ExportSurveyResults": ActionSurveys,
	// GetMyCompletions reads only for the student and her guardians (teachers and the school admin are denied); GetSelfReflection
	// also for every teacher and the school admin; SaveSelfReflection fills in only for the student and a guardian of a child without
	// a login (PROFILES §3, "Module completion" and "Self-reflection").
	"/schulkern.epochs.v1.CompletionService/GetMyCompletions":   ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/GetSelfReflection":  ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/SaveSelfReflection": ActionPlanBuild,
	// The individual learning goals of a participant (slice 2F.5): the teachers and the school admin call; the service lets only the offering's teachers and the school admin through.
	"/schulkern.epochs.v1.CompletionService/SetIndividualGoals": ActionCompletionRecord,
	// The weekly and epoch reflection, the goal of an epoch and the time log of a self module (slice 2F.4): the student, her guardians,
	// every teacher and the school admin call; the service decides who reads and who writes (PROFILES §3, "Weekly and epoch reflection").
	"/schulkern.epochs.v1.CompletionService/GetPlanReflections": ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/SavePlanReflection": ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/GetMyGoal":          ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/SaveMyGoal":         ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/GetTimeLog":         ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/SaveTimeEntry":      ActionPlanBuild,
	"/schulkern.epochs.v1.CompletionService/DeleteTimeEntry":    ActionPlanBuild,
	// The evaluation of an epoch (slice 2F.10): every signed-in role reads the reminders, the school admin saves them; the coach, her
	// deputy and the school admin see how far a coachee's completions are and tell the guardians (the service checks the coachee).
	"/schulkern.epochs.v1.EvaluationService/GetCompletionReminders":  ActionSettingsRead,
	"/schulkern.epochs.v1.EvaluationService/SaveCompletionReminders": ActionSettings,
	"/schulkern.epochs.v1.EvaluationService/GetCompletionProgress":   ActionCoachPlans,
	"/schulkern.epochs.v1.EvaluationService/NotifyParents":           ActionCoachPlans,
	// The evaluation of a level is the school admin's setting; the feedback of an offering (slice 2F.12) is written by its teachers and the
	// school admin and read by every teacher, never by the family, who only learns whether she has completions.
	"/schulkern.epochs.v1.EvaluationService/ListLevelEvaluations": ActionSettings,
	"/schulkern.epochs.v1.EvaluationService/SaveLevelEvaluation":  ActionSettings,
	"/schulkern.epochs.v1.EvaluationService/GetMyEvaluation":      ActionPlanBuild,
	"/schulkern.epochs.v1.EvaluationService/GetOfferingFeedback":  ActionStudentPlansRead,
	"/schulkern.epochs.v1.EvaluationService/SaveOfferingFeedback": ActionCompletionRecord,
	"/schulkern.epochs.v1.EvaluationService/GetStudentFeedback":   ActionStudentPlansRead,
	// The year summary (slice 2F.13): the same readers; the module's teachers, the coach and the school admin write (the service decides).
	"/schulkern.epochs.v1.EvaluationService/GetYearSummary":  ActionStudentPlansRead,
	"/schulkern.epochs.v1.EvaluationService/SaveYearSummary": ActionCompletionRecord,
	// The half-days (feature schedules, slice 5B.1): the readers of a student's timetable, a guardian with custody who asks for a change,
	// the school admin who decides and sets the rules. The service decides about the student.
	"/schulkern.schedules.v1.ScheduleService/GetSchedule":            ActionScheduleRead,
	"/schulkern.schedules.v1.ScheduleService/PreviewScheduleChange":  ActionScheduleRequest,
	"/schulkern.schedules.v1.ScheduleService/RequestScheduleChange":  ActionScheduleRequest,
	"/schulkern.schedules.v1.ScheduleService/ListScheduleRequests":   ActionScheduleDecide,
	"/schulkern.schedules.v1.ScheduleService/ApproveScheduleChange":  ActionScheduleDecide,
	"/schulkern.schedules.v1.ScheduleService/RejectScheduleChange":   ActionScheduleDecide,
	"/schulkern.schedules.v1.ScheduleService/WithdrawScheduleChange": ActionScheduleRequest,
	"/schulkern.schedules.v1.ScheduleService/GetScheduleSettings":    ActionSettings,
	"/schulkern.schedules.v1.ScheduleService/SaveScheduleSettings":   ActionSettings,
	// The year report (feature learning, slice 6B.2): the templates are the school admin's, a draft is written by its team, the coach and whoever
	// is responsible for a field; the service decides which report and which field.
	"/schulkern.learning.v1.YearReportTemplateService/ListYearReportTemplates":      ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportTemplate":        ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/CreateYearReportTemplate":     ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTemplate":       ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSection":        ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportBlock":          ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/MoveYearReportPart":           ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/DeleteYearReportTemplate":     ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/ArchiveYearReportPart":        ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/RestoreYearReportPart":        ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/CheckYearReportSentences":     ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/AddYearReportSentences":       ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportSentence":       ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/GetYearReportPeople":          ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTeam":           ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTextSuggestion": ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportTimeline":       ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportTemplateService/SaveYearReportReader":         ActionYearReportTemplates,
	"/schulkern.learning.v1.YearReportService/HandOnYearReport":                     ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/CloseYearReportReading":               ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/ReopenYearReportReading":              ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/SaveYearReportNote":                   ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/TickYearReportNote":                   ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/RemindYearReportField":                ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/SwitchYearReportTemplate":             ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/SaveYearReportExtraField":             ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/RemoveYearReportExtraField":           ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/MarkYearReportFeedback":               ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/ListYearReports":                      ActionYearReportList,
	"/schulkern.learning.v1.YearReportService/ListStudentYearReports":               ActionYearReportList,
	"/schulkern.learning.v1.YearReportService/GetYearReport":                        ActionYearReportList,
	"/schulkern.learning.v1.YearReportService/PreviewYearReport":                    ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/FinishYearReport":                     ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/CorrectYearReport":                    ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/SetYearReportWithdrawal":              ActionYearReportFinish,
	"/schulkern.learning.v1.YearReportService/GetYearReportFile":                    ActionYearReportRead,
	"/schulkern.learning.v1.YearReportService/ListMyYearReports":                    ActionYearReportFamily,
	"/schulkern.learning.v1.YearReportService/GetFinishedYearReport":                ActionYearReportFamily,
	"/schulkern.learning.v1.YearReportService/RequestYearReportPrint":               ActionYearReportPrint,
	"/schulkern.learning.v1.YearReportService/GetYearReportPrintFile":               ActionYearReportPrint,
	"/schulkern.learning.v1.YearReportService/SaveYearReportField":                  ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/ListOpenFields":                       ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/SaveGeneralDescription":               ActionYearReportWrite,
	"/schulkern.learning.v1.YearReportService/SetFirstNameForm":                     ActionFirstNameForm,
	"/schulkern.learning.v1.YearReportService/SeeYearReportFacts":                   ActionYearReportWrite,
	// The reports of a student (slice 2G.1): the family, every teacher and the school admin; the service decides whose.
	"/schulkern.epochs.v1.ReportService/GetCoachOverviewPdf":    ActionCoachPlans,
	"/schulkern.epochs.v1.ReportService/GetCoachReportsPdf":     ActionCoachPlans,
	"/schulkern.epochs.v1.ReportService/GetSchoolStatistics":    ActionSchoolStatistics,
	"/schulkern.epochs.v1.ReportService/GetSchoolStatisticsPdf": ActionSchoolStatistics,
	"/schulkern.epochs.v1.ReportService/ListTeacherYear":        ActionSchoolStatistics,
	"/schulkern.epochs.v1.ReportService/ExportTeacherYear":      ActionSchoolStatistics,
	"/schulkern.epochs.v1.ReportService/GetCoachStatistics":     ActionCoachPlans,
	"/schulkern.epochs.v1.ReportService/GetEpochReport":         ActionReportsRead,
	// The year report and the two as PDFs (slice 2G.2): as the epoch report.
	"/schulkern.epochs.v1.ReportService/GetYearReport":     ActionReportsRead,
	"/schulkern.epochs.v1.ReportService/GetEpochReportPdf": ActionReportsRead,
	"/schulkern.epochs.v1.ReportService/GetYearReportPdf":  ActionReportsRead,
	// The announcements (feature comm, slice 8A.1): the families and the staff who send read, teachers and the office write, a guardian
	// registers her child; the service decides which announcement, audience and child.
	"/schulkern.comm.v1.AnnouncementService/ListAnnouncements":   ActionAnnouncementsRead,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncement":     ActionAnnouncementsRead,
	"/schulkern.comm.v1.AnnouncementService/GetAnnouncementForm": ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/CountAudience":       ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/SaveAnnouncement":    ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/CancelAnnouncement":  ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/DeleteAnnouncement":  ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/ListRegistrations":   ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/ExportRegistrations": ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/RegisterChild":       ActionEventRegister,
	// The read receipts (slice 8A.2): whoever reads notes it, the author counts and reminds.
	"/schulkern.comm.v1.AnnouncementService/MarkAnnouncementRead": ActionAnnouncementsRead,
	"/schulkern.comm.v1.AnnouncementService/GetReadReceipts":      ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/RemindUnread":         ActionAnnouncementsWrite,
	"/schulkern.comm.v1.AnnouncementService/WithdrawRequest":      ActionEventRegister,
	// The conferences with parents (slice 8A.6): a guardian books and joins for her child, the teacher and the office keep the slots.
	"/schulkern.comm.v1.ConferenceService/ListFamilyConferences":  ActionConferenceBook,
	"/schulkern.comm.v1.ConferenceService/BookConference":         ActionConferenceBook,
	"/schulkern.comm.v1.ConferenceService/MoveConference":         ActionConferenceCancel,
	"/schulkern.comm.v1.ConferenceService/JoinConference":         ActionConferenceBook,
	"/schulkern.comm.v1.ConferenceService/CancelConference":       ActionConferenceCancel,
	"/schulkern.comm.v1.ConferenceService/ListTeacherConferences": ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/GetConferenceForm":      ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/PublishConferences":     ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/RemoveConferenceSlot":   ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/CancelConferenceDay":    ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/EnterConference":        ActionConferenceKeep,
	"/schulkern.comm.v1.ConferenceService/AnswerConference":       ActionConferenceBook,
	// The rounds of conferences (slice 9B.40).
	"/schulkern.comm.v1.ConferenceRoundService/ListConferencePlans":      ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferencePlan":       ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferencePlan":     ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRound":      ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/RemoveConferenceRound":    ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/OpenConferenceRound":      ActionConferenceRounds,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceRounds":     ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/GetConferenceRound":       ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceChild":      ActionConferenceManage,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceView":       ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/SaveConferenceRemark":     ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/BlockConferenceTime":      ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/UnblockConferenceTime":    ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceRoundService/DeclineOtherDate":         ActionConferenceManage,
	"/schulkern.comm.v1.ConferenceRoundService/ListConferenceTimes":      ActionConferenceManage,
	"/schulkern.comm.v1.ConferenceRoundService/ExportConferenceRoundPdf": ActionConferenceTeam,
	"/schulkern.comm.v1.ConferenceNoteService/ListConferenceNotes":       ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/SaveConferenceNote":        ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/ShareConferenceNote":       ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/GetShortTalkForm":          ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/SaveShortTalk":             ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/RemoveShortTalk":           ActionConferenceNotes,
	"/schulkern.comm.v1.ConferenceNoteService/ListSharedConferenceNotes": ActionConferenceNotesShared,
	// The consents (slice 8A.8): guardians answer, the office reads.
	"/schulkern.comm.v1.ConsentService/ListConsents":    ActionConsentsRead,
	"/schulkern.comm.v1.ConsentService/SetPhotoConsent": ActionConsentsAnswer,
	"/schulkern.comm.v1.ConsentService/AnswerConsent":   ActionConsentsAnswer,
	"/schulkern.comm.v1.ConsentService/ListTakedowns":   ActionTakedowns,
	"/schulkern.comm.v1.ConsentService/SettleTakedown":  ActionTakedowns,
	// The messages between a family and the school (slice 8A.3): the service decides which conversation.
	"/schulkern.comm.v1.ChildCalendarService/GetChildCalendar": ActionChildCalendar,
	"/schulkern.comm.v1.MessageService/ListThreads":            ActionMessages,
	"/schulkern.comm.v1.MessageService/GetThread":              ActionMessages,
	"/schulkern.comm.v1.MessageService/GetThreadForm":          ActionMessages,
	"/schulkern.comm.v1.MessageService/StartThread":            ActionMessages,
	"/schulkern.comm.v1.MessageService/SendMessage":            ActionMessages,
	"/schulkern.comm.v1.MessageService/MarkThreadRead":         ActionMessages,
	"/schulkern.comm.v1.MessageService/GetQuietHours":          ActionQuietHours,
	"/schulkern.comm.v1.MessageService/GetOutOfOffice":         ActionQuietHours,
	"/schulkern.comm.v1.MessageService/SetOutOfOffice":         ActionQuietHours,
	"/schulkern.comm.v1.MessageService/SetQuietHours":          ActionQuietHours,
	// The phone list of a class (slice 8A.10): the guardians of its children.
	"/schulkern.comm.v1.PhoneListService/GetPhoneList":        ActionPhoneList,
	"/schulkern.comm.v1.PhoneListService/GetSchoolPhoneList":  ActionPhoneSchool,
	"/schulkern.comm.v1.PhoneListService/ExportPhoneListPdf":  ActionPhoneRead,
	"/schulkern.comm.v1.PhoneListService/GetPhoneEntries":     ActionPhoneEntries,
	"/schulkern.comm.v1.PhoneListService/SavePhoneEntry":      ActionPhoneEntries,
	"/schulkern.comm.v1.PhoneListService/RemovePhoneEntry":    ActionPhoneEntries,
	"/schulkern.comm.v1.PhoneListService/ConfirmPhoneEntries": ActionPhoneList,
	// The settings of the communication: the school admin.
	"/schulkern.comm.v1.CommSettingsService/GetCommSettings":  ActionSettings,
	"/schulkern.comm.v1.CommSettingsService/SaveCommSettings": ActionSettings,
	// The lunch (feature meals, slice 3A.1): a guardian for her own children (the service checks the child), finance and the office for every
	// one; *Kulanz* finance and the school admin; the count the kitchen and the school admin.
	"/schulkern.meals.v1.MealService/GetFamilyMeals":             ActionMealsBook,
	"/schulkern.meals.v1.MealService/GetStudentMeals":            ActionMealsBook,
	"/schulkern.meals.v1.MealService/ListMealSubscriptions":      ActionMealsOverview,
	"/schulkern.meals.v1.MealService/QuoteMeals":                 ActionMealsBook,
	"/schulkern.meals.v1.MealService/SubscribeMeals":             ActionMealsBook,
	"/schulkern.meals.v1.MealService/ChangeMeals":                ActionMealsBook,
	"/schulkern.meals.v1.MealService/EndMeals":                   ActionMealsBook,
	"/schulkern.meals.v1.MealService/ListMealStudents":           ActionMealsOverview,
	"/schulkern.meals.v1.MealService/AddMeal":                    ActionMealsBook,
	"/schulkern.meals.v1.MealService/GetMealSettings":            ActionMealsSettings,
	"/schulkern.meals.v1.MealService/SaveMealSettings":           ActionMealsSettings,
	"/schulkern.meals.v1.MealService/CancelMeal":                 ActionMealsBook,
	"/schulkern.meals.v1.MealService/WaiveMeal":                  ActionMealsWaive,
	"/schulkern.meals.v1.MenuService/GetMenuWeek":                ActionMenuRead,
	"/schulkern.meals.v1.MenuService/SaveMenuWeek":               ActionMenuWrite,
	"/schulkern.meals.v1.LunchListService/GetLunchList":          ActionLunchList,
	"/schulkern.meals.v1.LunchListService/ExportLunchWeek":       ActionLunchList,
	"/schulkern.meals.v1.StaffMealService/GetMyStaffMeals":       ActionStaffMeals,
	"/schulkern.meals.v1.StaffMealService/BookStaffMeals":        ActionStaffMeals,
	"/schulkern.meals.v1.StaffMealService/CancelStaffMeal":       ActionStaffMeals,
	"/schulkern.meals.v1.StaffMealService/SaveStaffSubscription": ActionStaffMeals,
	"/schulkern.meals.v1.StaffMealService/GetStaffMealOverview":  ActionStaffMealsOverview,
	"/schulkern.meals.v1.MealBillingService/GetMealExport":       ActionBillingExport,
	"/schulkern.meals.v1.MealBillingService/ExportMealLines":     ActionBillingExport,
	"/schulkern.meals.v1.MealService/ConfirmWeekdays":            ActionMealsBook,
	"/schulkern.meals.v1.MealImportService/DryRunMealImport":     ActionMealsSettings,
	"/schulkern.meals.v1.MealImportService/ApplyMealImport":      ActionMealsSettings,
	"/schulkern.meals.v1.MealService/GetKitchenDay":              ActionKitchen,
	// Whom the school calls (slice 6A.1): the guardians with custody keep the list; the service decides about the student.
	// The telephone list and the class list (slices 9B.5, 9B.6): every teacher and the office; the roles of the contact persons: the office;
	// who sees which children: the school admin.
	"/schulkern.core.v1.ContactListService/GetPhoneList":                ActionContactLists,
	"/schulkern.core.v1.ContactListService/SetListScope":                ActionOwnSession, // who may read the list: lists.ScopeLists
	"/schulkern.core.v1.ContactListService/ExportPhoneList":             ActionContactLists,
	"/schulkern.core.v1.ContactListService/GetClassList":                ActionContactLists,
	"/schulkern.core.v1.ContactListService/ExportClassListPdf":          ActionContactLists,
	"/schulkern.core.v1.ContactListService/GetCoachList":                ActionCoachList,
	"/schulkern.core.v1.ContactListService/ExportCoachListPdf":          ActionCoachList,
	"/schulkern.core.v1.ContactListService/GetContactPersons":           ActionContactRoles,
	"/schulkern.core.v1.ContactListService/SetGuardianRole":             ActionContactRoles,
	"/schulkern.core.v1.ContactListService/GetRoleHolders":              ActionContactRoles,
	"/schulkern.core.v1.ContactListService/ClearContactRole":            ActionContactRoles,
	"/schulkern.core.v1.ContactListService/GetContactRoles":             ActionContactRoles,
	"/schulkern.core.v1.ContactListService/SaveContactRoles":            ActionContactRoles,
	"/schulkern.core.v1.ContactListService/SaveContactListSettings":     ActionSettings,
	"/schulkern.core.v1.EmergencyContactService/ListEmergencyContacts":  ActionContactsRead,
	"/schulkern.core.v1.EmergencyContactService/SaveEmergencyContact":   ActionContactsWrite,
	"/schulkern.core.v1.EmergencyContactService/MoveEmergencyContact":   ActionContactsWrite,
	"/schulkern.core.v1.EmergencyContactService/RemoveEmergencyContact": ActionContactsWrite,
	// The health data (feature health, slice 6A.1): the family keeps it, each reader of the school has the read of her cell. The service
	// decides about the student, asks for the second factor and logs, refusals too.
	"/schulkern.health.v1.HealthService/GetHealthProfile":             ActionHealthOwn,
	"/schulkern.health.v1.HealthService/GiveHealthConsent":            ActionHealthOwn,
	"/schulkern.health.v1.HealthService/RevokeHealthConsent":          ActionHealthOwn,
	"/schulkern.health.v1.HealthService/AskForHealthConsent":          ActionHealthOwn,
	"/schulkern.health.v1.HealthService/SaveHealthData":               ActionHealthOwn,
	"/schulkern.health.v1.HealthService/GetHealthSummary":             ActionDietTags,
	"/schulkern.health.v1.HealthService/ListEmergencyCards":           ActionEmergencyCard,
	"/schulkern.health.v1.HealthService/OpenEmergencyCard":            ActionEmergencyCard,
	"/schulkern.health.v1.HealthService/ListStudentsInEmergency":      ActionEmergencyCard,
	"/schulkern.health.v1.HealthService/OpenEmergencyCardInEmergency": ActionEmergencyCard,
	"/schulkern.health.v1.HealthService/ReadParentsNote":              ActionParentsNote,
	"/schulkern.health.v1.HealthService/ReadHealthInSingleCase":       ActionHealthSingleCase,
	"/schulkern.health.v1.HealthService/ListSafetyFlags":              ActionSafetyFlags,
	"/schulkern.health.v1.HealthService/CloseSafetyFlag":              ActionSafetyFlags,
	// The important information and the emergency list (slice 9B.16): the service decides which child, as above.
	"/schulkern.health.v1.EmergencyListService/GetImportantInfo":          ActionImportantInfo,
	"/schulkern.health.v1.EmergencyListService/SaveImportantInfo":         ActionImportantInfoWrite,
	"/schulkern.health.v1.EmergencyListService/ReportImportantInfo":       ActionImportantInfoReport,
	"/schulkern.health.v1.EmergencyListService/SetEmergencyListConsent":   ActionImportantInfoReport,
	"/schulkern.health.v1.EmergencyListService/DecideImportantInfoReport": ActionImportantInfoDecide,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyListTasks":     ActionImportantInfoDecide,
	"/schulkern.health.v1.EmergencyListService/TakeDownEmergencyList":     ActionImportantInfoDecide,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyList":          ActionEmergencyList,
	"/schulkern.health.v1.EmergencyListService/PrintEmergencyList":        ActionEmergencyList,
	"/schulkern.health.v1.EmergencyListService/GetEmergencyListSettings":  ActionSettings,
	"/schulkern.health.v1.EmergencyListService/SaveEmergencyListSettings": ActionSettings,
	// The form of the families (slice 9B.18): the service decides which child.
	"/schulkern.core.v1.PermissionService/GetPermissionSettings":  ActionSettings,
	"/schulkern.core.v1.PermissionService/SavePermissionTopic":    ActionSettings,
	"/schulkern.core.v1.PermissionService/RemovePermissionTopic":  ActionSettings,
	"/schulkern.core.v1.PermissionService/SavePermissionRules":    ActionSettings,
	"/schulkern.core.v1.PermissionService/ListPermissions":        ActionPermissionAnswer,
	"/schulkern.core.v1.PermissionService/AnswerPermission":       ActionPermissionAnswer,
	"/schulkern.core.v1.PermissionService/ListAllowed":            ActionPermissionRead,
	"/schulkern.core.v1.PermissionService/TakeOverPermissions":    ActionPermissionDecide,
	"/schulkern.core.v1.PermissionService/ExportAllowed":          ActionPermissionRead,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormSettings":  ActionSettings,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormLevel":    ActionSettings,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormBlock":    ActionSettings,
	"/schulkern.core.v1.FamilyFormService/RemoveFamilyFormBlock":  ActionSettings,
	"/schulkern.core.v1.FamilyFormService/ListFamilyForms":        ActionFamilyFormOwn,
	"/schulkern.core.v1.FamilyFormService/GetFamilyForm":          ActionFamilyForm,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormAnswer":   ActionFamilyForm,
	"/schulkern.core.v1.FamilyFormService/ConfirmFamilyForm":      ActionFamilyForm,
	"/schulkern.core.v1.FamilyFormService/PrintFamilyForm":        ActionFamilyForm,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormCheck":     ActionFamilyFormDecide,
	"/schulkern.core.v1.FamilyFormService/SaveFamilyFormCheck":    ActionSettings,
	"/schulkern.core.v1.FamilyFormService/RemindFamilyForms":      ActionFamilyFormDecide,
	"/schulkern.core.v1.FamilyFormService/ListFamilyFormChanges":  ActionFamilyFormDecide,
	"/schulkern.core.v1.FamilyFormService/GetFamilyFormChanges":   ActionFamilyFormDecide,
	"/schulkern.core.v1.FamilyFormService/DecideFamilyFormChange": ActionFamilyFormDecide,
	"/schulkern.core.v1.FamilyFormService/GetChildData":           ActionChildData,
	// The diagnoses of the children (slice 9B.17): the service decides which child.
	// The lists of children the team puts together (slice 9B.21): the service decides about each column of each child, and who keeps a template.
	"/schulkern.core.v1.ChildListService/ListChildLists":  ActionChildLists,
	"/schulkern.core.v1.ChildListService/ReadChildList":   ActionChildLists,
	"/schulkern.core.v1.ChildListService/SaveChildList":   ActionChildLists,
	"/schulkern.core.v1.ChildListService/DeleteChildList": ActionChildLists,
	"/schulkern.core.v1.ChildListService/PrintChildList":  ActionChildLists,
	// Their own fields and with whom they are shared (slice 9B.22): the service keeps to the owner, and a request to the parents to whom the sender may write.
	"/schulkern.core.v1.ChildListService/ShareChildList":        ActionChildLists,
	"/schulkern.core.v1.ChildListService/FillChildList":         ActionChildLists,
	"/schulkern.comm.v1.ListRequestService/GetListRequest":      ActionChildLists,
	"/schulkern.comm.v1.ListRequestService/SendListRequest":     ActionAnnouncementsWrite,
	"/schulkern.comm.v1.ListRequestService/ExtendListRequest":   ActionAnnouncementsWrite,
	"/schulkern.comm.v1.ListRequestService/ChangeListRequest":   ActionAnnouncementsWrite,
	"/schulkern.comm.v1.ListRequestService/GetListQuestions":    ActionEventRegister,
	"/schulkern.comm.v1.ListRequestService/AnswerListQuestions": ActionEventRegister,

	"/schulkern.core.v1.LetterService/GetLetterSettings":       ActionLetterSettings,
	"/schulkern.core.v1.LetterService/SaveLetterTemplate":      ActionLetterSettings,
	"/schulkern.core.v1.LetterService/RemoveLetterTemplate":    ActionLetterSettings,
	"/schulkern.core.v1.LetterService/SaveLetterRules":         ActionLetterSettings,
	"/schulkern.core.v1.LetterService/GetOwnSignature":         ActionOwnSignature,
	"/schulkern.core.v1.LetterService/SaveOwnSignature":        ActionOwnSignature,
	"/schulkern.core.v1.LetterService/ListTrialChildren":       ActionLettersWork,
	"/schulkern.core.v1.LetterService/SaveTrialChild":          ActionLettersWork,
	"/schulkern.core.v1.LetterService/RemoveTrialChild":        ActionLettersWork,
	"/schulkern.core.v1.LetterService/GetLetterDraft":          ActionLettersWork,
	"/schulkern.core.v1.LetterService/WriteLetter":             ActionLettersWork,
	"/schulkern.core.v1.LetterService/ListLetters":             ActionLettersWork,
	"/schulkern.core.v1.LetterService/SendLetter":              ActionLettersWork,
	"/schulkern.core.v1.LetterService/RemoveLetter":            ActionLettersWork,
	"/schulkern.core.v1.LetterService/OpenLetter":              ActionLetterOpen,
	"/schulkern.core.v1.LetterService/ListMyLetters":           ActionOwnLetters,
	"/schulkern.core.v1.CommuneService/ListCommunes":           ActionLettersWork,
	"/schulkern.core.v1.CommuneService/SaveCommune":            ActionLettersWork,
	"/schulkern.core.v1.CommuneService/RemoveCommune":          ActionLettersWork,
	"/schulkern.core.v1.CommuneService/SaveCommuneRules":       ActionLetterSettings,
	"/schulkern.core.v1.CommuneService/GetStudentCommune":      ActionLettersWork,
	"/schulkern.core.v1.CommuneService/SetStudentCommune":      ActionLettersWork,
	"/schulkern.core.v1.CommuneService/ListConfirmations":      ActionLettersWork,
	"/schulkern.core.v1.CommuneService/FinishConfirmations":    ActionLettersWork,
	"/schulkern.core.v1.CommuneService/MarkConfirmationsSent":  ActionLettersWork,
	"/schulkern.core.v1.CommuneService/SettleConfirmation":     ActionLettersWork,
	"/schulkern.core.v1.CommuneService/OpenConfirmations":      ActionLettersWork,
	"/schulkern.core.v1.DocumentService/GetDocumentSettings":   ActionSettings,
	"/schulkern.core.v1.DocumentService/SaveDocumentKind":      ActionSettings,
	"/schulkern.core.v1.DocumentService/RemoveDocumentKind":    ActionSettings,
	"/schulkern.core.v1.DocumentService/ListDocumentStates":    ActionDocumentsWork,
	"/schulkern.core.v1.DocumentService/ExportDocumentStates":  ActionDocumentsWork,
	"/schulkern.core.v1.DocumentService/SendDocumentLetter":    ActionDocumentsWork,
	"/schulkern.core.v1.DocumentService/GetDocuments":          ActionDocuments,
	"/schulkern.core.v1.DocumentService/ListMyDocuments":       ActionOwnDocuments,
	"/schulkern.core.v1.DocumentService/OpenDocument":          ActionDocuments,
	"/schulkern.core.v1.DocumentService/OpenDocumentLetter":    ActionOwnDocuments,
	"/schulkern.core.v1.DocumentService/CheckDocument":         ActionDocumentsWork,
	"/schulkern.core.v1.DocumentService/ReturnDocument":        ActionDocumentsWork,
	"/schulkern.core.v1.DocumentService/DeleteDocument":        ActionDocumentsRemove,
	"/schulkern.core.v1.DocumentService/SettleDeletedDocument": ActionDocumentsCorrect,
	"/schulkern.core.v1.DocumentService/CorrectDocument":       ActionDocumentsCorrect,
	"/schulkern.core.v1.DocumentService/SetDocumentMark":       ActionDocumentsWork,

	"/schulkern.health.v1.DiagnosisService/GetDiagnosis":            ActionDiagnosis,
	"/schulkern.health.v1.DiagnosisService/SaveDiagnosis":           ActionDiagnosisWrite,
	"/schulkern.health.v1.DiagnosisService/SetDiagnosisConsent":     ActionDiagnosisAgree,
	"/schulkern.health.v1.DiagnosisService/CheckDiagnosisDocument":  ActionDiagnosisWrite,
	"/schulkern.health.v1.DiagnosisService/DeleteDiagnosisDocument": ActionDiagnosisSend,
	"/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument":   ActionDiagnosisOpen,
	"/schulkern.health.v1.DiagnosisService/ListDiagnoses":           ActionDiagnoses,
	"/schulkern.health.v1.DiagnosisService/PrintDiagnoses":          ActionDiagnosesPrint,
	"/schulkern.health.v1.DiagnosisService/GetDiagnosisSettings":    ActionSettings,
	"/schulkern.health.v1.DiagnosisService/SaveDiagnosisSettings":   ActionSettings,
	"/schulkern.health.v1.HealthAccessLogService/ListHealthAccess":  ActionHealthLog,
	"/schulkern.health.v1.HealthAccessLogService/CheckAccessLog":    ActionHealthLog,
	// The dates of the school year (issue #447): the service decides which of them somebody sees.
	"/schulkern.core.v1.SchoolDatesService/ListSchoolDates":     ActionDatesRead,
	"/schulkern.core.v1.SchoolDatesService/SaveSchoolDate":      ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/ChangeDateTeam":      ActionDateTeam,
	"/schulkern.core.v1.YearPartService/GetYearPart":            ActionYearPartRead,
	"/schulkern.core.v1.YearPartService/ConfirmYearPart":        ActionYearPartRead,
	"/schulkern.core.v1.YearPartService/AddYearPartFeedback":    ActionYearPartRead,
	"/schulkern.core.v1.YearPartService/SaveYearPart":           ActionYearPartKeep,
	"/schulkern.core.v1.YearPartService/WithdrawYearPart":       ActionYearPartKeep,
	"/schulkern.core.v1.YearPartService/SendYearPartNews":       ActionYearPartKeep,
	"/schulkern.core.v1.YearPartService/SettleYearPartFeedback": ActionYearPartKeep,
	"/schulkern.core.v1.SchoolDatesService/RemoveSchoolDate":    ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/CopySchoolDates":     ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/ReleaseSchoolDates":  ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/SaveDateKind":        ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/RemoveDateKind":      ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/SaveStaffPlaces":     ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/GetStaffPlaces":      ActionDateLetters,
	"/schulkern.core.v1.SchoolDatesService/ListDateLetters":     ActionDateLetters,
	"/schulkern.core.v1.SchoolDatesService/SetDateLetter":       ActionDateLetters,
	"/schulkern.core.v1.SchoolDatesService/GetDateLetter":       ActionDateLetters,
	"/schulkern.core.v1.SchoolDatesService/ExportDateLetterPdf": ActionDateLetters,
	"/schulkern.core.v1.SchoolDatesService/SaveDateLetterText":  ActionDatesWrite,
	"/schulkern.core.v1.SchoolDatesService/PreviewHolidayFile":  ActionHolidayFile,
	"/schulkern.core.v1.SchoolDatesService/ImportHolidayFile":   ActionHolidayFile,
	// The children's logins for external services (feature logins, issue #398): the service decides whose. A family looks at them, the school
	// enters and prints them; the services are the school admin's, the log hers and the DPO's.
	"/schulkern.logins.v1.LoginsService/ListLogins":                ActionLoginsRead,
	"/schulkern.logins.v1.LoginsService/GetStudentLogins":          ActionLoginsRead,
	"/schulkern.logins.v1.LoginsService/RevealLogin":               ActionLoginsRead,
	"/schulkern.logins.v1.LoginsService/PrintLogins":               ActionLoginsRead,
	"/schulkern.logins.v1.LoginsService/GetLoginEntry":             ActionLoginsWrite,
	"/schulkern.logins.v1.LoginsService/SaveLogins":                ActionLoginsWrite,
	"/schulkern.logins.v1.LoginsService/SetLoginScope":             ActionLoginsWrite,
	"/schulkern.logins.v1.LoginServicesService/ListLoginServices":  ActionLoginServices,
	"/schulkern.logins.v1.LoginServicesService/SaveLoginService":   ActionLoginServices,
	"/schulkern.logins.v1.LoginServicesService/DeleteLoginService": ActionLoginServices,
	"/schulkern.logins.v1.LoginServicesService/SaveLoginSettings":  ActionLoginServices,
	"/schulkern.logins.v1.LoginServicesService/ListLoginLog":       ActionLoginLog,

	// The week plans of the children (feature weekplans; issue #518).
	"/schulkern.weekplans.v1.WeekPlanService/ListWeekPlans":                 ActionWeekPlansList,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanChoice":            ActionWeekPlansList,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlans":                  ActionWeekPlansRead,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlanStart":              ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlan":                  ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/ReleaseWeekPlan":               ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/DeleteWeekPlan":                ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/AddTaskToWeekPlans":            ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/TickWeekPlanTask":              ActionWeekPlansTick,
	"/schulkern.weekplans.v1.WeekPlanService/SaveOwnWeekPlanTask":           ActionWeekPlansOwn,
	"/schulkern.weekplans.v1.WeekPlanService/RemoveOwnWeekPlanTask":         ActionWeekPlansTick,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanReflection":        ActionWeekPlansTick,
	"/schulkern.weekplans.v1.WeekPlanService/HideWeekPlanReflection":        ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/ListWeekPlanLevels":    ActionWeekPlanLevels,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanLevel":     ActionWeekPlanLevels,
	"/schulkern.weekplans.v1.WeekPlanService/SaveWeekPlanCell":              ActionWeekPlansTick,
	"/schulkern.weekplans.v1.WeekPlanService/AddWeekPlanPicture":            ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/ListWeekPlanPictures":          ActionWeekPlansWrite,
	"/schulkern.weekplans.v1.WeekPlanService/GetWeekPlanPicture":            ActionWeekPlansRead,
	"/schulkern.weekplans.v1.WeekPlanService/PrintWeekPlans":                ActionWeekPlansRead,
	"/schulkern.weekplans.v1.WeekPlanService/ExportWeekPlans":               ActionWeekPlansRead,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/GetWeekPlanSettings":   ActionWeekPlanLevels,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/SaveWeekPlanSettings":  ActionWeekPlanLevels,
	"/schulkern.weekplans.v1.WeekPlanSettingsService/RemoveWeekPlanPicture": ActionWeekPlanLevels,
	// The absences (slices 6C.1, 6C.2): a guardian reports for her own children, every teacher and the office read, the family and the office
	// change; the service decides on the child.
	"/schulkern.absences.v1.AbsenceService/GetFamilyAbsences": ActionAbsencesFamily,
	"/schulkern.absences.v1.AbsenceService/PreviewAbsence":    ActionAbsencesFamily,
	"/schulkern.absences.v1.AbsenceService/ReportAbsence":     ActionAbsencesFamily,
	"/schulkern.absences.v1.AbsenceService/TakeBackReport":    ActionAbsencesFamily,
	"/schulkern.absences.v1.AbsenceService/ChangeAbsence":     ActionAbsencesChange,
	"/schulkern.absences.v1.AbsenceService/CancelAbsence":     ActionAbsencesChange,
	"/schulkern.absences.v1.AbsenceService/ListAbsences":      ActionAbsencesRead,
	"/schulkern.absences.v1.AbsenceService/GetAbsenceWeek":    ActionAbsencesRead,
	// The master data of the daily features (slice 6C.0): the school admin keeps the lines, the groups and the prepared broadcasts, the
	// office the rides of the children.
	"/schulkern.bus.v1.BusRouteService/ListBusRoutes":                       ActionBusRoutesRead,
	"/schulkern.bus.v1.BusRouteService/SaveBusRoute":                        ActionDailySettings,
	"/schulkern.bus.v1.BusRouteService/RemoveBusRoute":                      ActionDailySettings,
	"/schulkern.bus.v1.BusRouteService/ListBusRiders":                       ActionBusRides,
	"/schulkern.bus.v1.BusRouteService/SetStudentRides":                     ActionBusRides,
	"/schulkern.care.v1.CareOfferService/ListCareOffers":                    ActionCareOffersRead,
	"/schulkern.care.v1.CareOfferService/SaveCareOffer":                     ActionDailySettings,
	"/schulkern.care.v1.CareOfferService/RemoveCareOffer":                   ActionDailySettings,
	"/schulkern.core.v1.VisitService/ListVisits":                            ActionVisits,
	"/schulkern.core.v1.VisitService/SaveVisit":                             ActionVisits,
	"/schulkern.core.v1.VisitService/CancelVisit":                           ActionVisits,
	"/schulkern.core.v1.VisitService/SaveVisitSettings":                     ActionVisitSettings,
	"/schulkern.safety.v1.AttendanceService/GetAttendance":                  ActionAttendance,
	"/schulkern.safety.v1.MissingCaseService/ListOpenCases":                 ActionMissingCase,
	"/schulkern.safety.v1.MissingCaseService/GetMissingCase":                ActionMissingCase,
	"/schulkern.safety.v1.MissingCaseService/TellParents":                   ActionTellParents,
	"/schulkern.safety.v1.MissingCaseService/SetPoliceInformed":             ActionActOnMissing,
	"/schulkern.safety.v1.MissingCaseService/AnswerMissingCase":             ActionAnswerMissing,
	"/schulkern.safety.v1.MissingCaseService/CloseMissingCase":              ActionActOnMissing,
	"/schulkern.safety.v1.MissingCaseService/GetSafetySettings":             ActionDailySettings,
	"/schulkern.safety.v1.MissingCaseService/SaveSafetySettings":            ActionDailySettings,
	"/schulkern.safety.v1.RollCallService/GetRollCalls":                     ActionRollCall,
	"/schulkern.safety.v1.RollCallService/MarkRollCall":                     ActionRollCall,
	"/schulkern.safety.v1.RollCallService/FinishRollCall":                   ActionRollCall,
	"/schulkern.safety.v1.RollCallService/GetRollCallChild":                 ActionRollCall,
	"/schulkern.safety.v1.RollCallService/GetRollCallSettings":              ActionDailySettings,
	"/schulkern.safety.v1.RollCallService/SaveRollCallSettings":             ActionDailySettings,
	"/schulkern.safety.v1.RollCallService/GetAttendanceOverview":            ActionRollCallCounts,
	"/schulkern.safety.v1.RollCallService/ExportAttendanceOverview":         ActionRollCallExport,
	"/schulkern.safety.v1.MissingCaseService/TakeMissingCase":               ActionActOnMissing,
	"/schulkern.safety.v1.MissingCaseService/AddMissingCall":                ActionActOnMissing,
	"/schulkern.safety.v1.AttendanceService/ExportAttendanceWeek":           ActionAttendance,
	"/schulkern.safety.v1.AttendanceService/ListRunningEvacuations":         ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLists":             ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/StartEvacuation":                ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/TurnIntoEmergency":              ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/GetEvacuation":                  ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/MarkEvacuation":                 ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/EndEvacuation":                  ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/AnswerOpenPerson":               ActionEvacuation,
	"/schulkern.safety.v1.AttendanceService/ListEvacuations":                ActionEvacuationLog,
	"/schulkern.safety.v1.AttendanceService/GetEvacuationLog":               ActionEvacuationLog,
	"/schulkern.safety.v1.BroadcastTemplateService/ListBroadcastTemplates":  ActionDailySettings,
	"/schulkern.safety.v1.BroadcastTemplateService/SaveBroadcastTemplate":   ActionDailySettings,
	"/schulkern.safety.v1.BroadcastTemplateService/RemoveBroadcastTemplate": ActionDailySettings,
}

// RPCAction returns the action of an RPC; ok is false for an RPC without a rule.
func RPCAction(fullMethod string) (action Action, ok bool) {
	action, ok = rpcRules[fullMethod]
	return action, ok
}

// AllowRPC decides a call: deny by default, also for an RPC without a rule.
func AllowRPC(s Subject, fullMethod string) bool {
	if s.Device != "" {
		return deviceRPCs[s.Device][fullMethod]
	}
	action, ok := rpcRules[fullMethod]
	return ok && Allow(s, action)
}

// RPCs lists the RPCs that have a rule (the matrix test compares them with the generated code).
func RPCs() []string {
	out := make([]string, 0, len(rpcRules))
	for method := range rpcRules {
		out = append(out, method)
	}
	return out
}
