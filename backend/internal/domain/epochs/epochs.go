// Package epochs is the feature of the epoch modules (ADR-24, ADR-27; PLAN Phase 2): the epochs of the
// school year, the module catalog with its offerings, the plans and enrolments. It imports only core
// and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays.
package epochs

import (
	"context"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/calendar"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/exports"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/importer"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/surveys"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "epochs"

// offeringRPCs and kindRPCs name the embedded offerings and kinds services in catalogServer.
type (
	offeringRPCs = offerings.Service
	kindRPCs     = kinds.Service
	ruleRPCs     = plans.RuleService
)

// catalogServer is the feature's CatalogService: the epochs of the year (package catalog), the
// offerings (package offerings) and the kinds of the time grids (package kinds), one service as
// PROTO-CONTRACTS §3 lists it.
type catalogServer struct {
	*catalog.Service
	*offeringRPCs
	*kindRPCs
	*ruleRPCs
}

// Feature is the epochs feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		YearMoved:  special.YearMoved,
		Maintain:   daysheet.Maintain,
		SchoolYear: feature.SchoolYear{Nothing: "every epoch, offering, plan and unlock belongs to one school year of its own; those of the next year are planned in it"},
		Services:   []*grpc.ServiceDesc{&epochsv1.CatalogService_ServiceDesc, &epochsv1.ModuleService_ServiceDesc, &epochsv1.PlanService_ServiceDesc, &epochsv1.EnrolmentAdminService_ServiceDesc, &epochsv1.CoachService_ServiceDesc, &epochsv1.TeacherService_ServiceDesc, &epochsv1.SelfModuleService_ServiceDesc, &epochsv1.ExportService_ServiceDesc, &epochsv1.CatalogImportService_ServiceDesc, &epochsv1.DaySheetService_ServiceDesc, &epochsv1.TeamDayService_ServiceDesc, &epochsv1.CompletionService_ServiceDesc, &epochsv1.CoachingService_ServiceDesc, &epochsv1.ReflectionCatalogService_ServiceDesc, &epochsv1.TimetableService_ServiceDesc, &epochsv1.EnrolmentRuleService_ServiceDesc, &epochsv1.EpochCopyService_ServiceDesc, &epochsv1.PlanTextService_ServiceDesc, &epochsv1.PlanOverviewService_ServiceDesc, &epochsv1.EvaluationService_ServiceDesc, &epochsv1.SurveyService_ServiceDesc, &epochsv1.ReportService_ServiceDesc, &epochsv1.SpecialDayService_ServiceDesc},
		Register: func(r *feature.Registrar) error {
			planner := plans.NewService(r.Pool, r.Clock, r.Log)
			// A cancel ends the enrolments of the offering and a raised maximum promotes its waitlist (slice 2D.3).
			offeringsSvc := offerings.NewService(r.Pool, r.Clock, r.Log)
			offeringsSvc.Places = planner
			catalogSvc := catalog.NewService(r.Pool, r.Clock, r.Log)
			catalogSvc.DaysMoved = covers.SettleNow
			r.Service(&epochsv1.CatalogService_ServiceDesc, catalogServer{catalogSvc, offeringsSvc, kinds.NewService(r.Pool, r.Clock, r.Log), plans.NewRuleService(planner)})
			r.Service(&epochsv1.ModuleService_ServiceDesc, modules.NewService(r.Pool, r.Clock, r.Log))
			// A change of what a student sees tells her live streams, and the grids unlocked for her are their scopes (slice 2D.13).
			if r.Events != nil {
				planner.OnFactsChanged(func(ctx context.Context, ids []string) { r.Events.FactsChanged(ctx, ids) })
				r.Events.AddGridSource(plans.UnlockedGrids)
			}
			// The requests to the owners of soft rules: a removal after the window and a place over the maximum (slice 2D.4).
			if r.Overrides != nil {
				planner.UseOverrides(r.Overrides)
				offeringsSvc.UseOverrides(r.Overrides)
			}
			// The half-days of the students beside their plans, the modules a change of them touches, and the starts of the epochs (slice 5B.3).
			planner.UseHalfDays(r.HalfDays)
			if r.HalfDays != nil {
				r.HalfDays.AddEffects(plans.HalfDays{})
				r.HalfDays.SetTerms(plans.HalfDays{})
			}
			r.Service(&epochsv1.PlanService_ServiceDesc, planner)
			r.Service(&epochsv1.EnrolmentAdminService_ServiceDesc, plans.NewAdminService(planner))
			r.Service(&epochsv1.CoachService_ServiceDesc, plans.NewCoachService(planner))
			r.Service(&epochsv1.TeacherService_ServiceDesc, plans.NewTeacherService(planner))
			// The coaching appointments of a coach for her coachees (slice 2F.9d).
			r.Service(&epochsv1.CoachingService_ServiceDesc, plans.NewCoachingService(planner))
			// The timetable of all offerings of an epoch (wish #356).
			r.Service(&epochsv1.TimetableService_ServiceDesc, plans.NewTimetableService(planner))
			// Who enrols the students of each level (issue #423).
			r.Service(&epochsv1.EnrolmentRuleService_ServiceDesc, plans.NewEnrolmentRuleService(planner))
			// The copies of whole epochs, the children taken along and who prepares epochs (issue #559).
			r.Service(&epochsv1.EpochCopyService_ServiceDesc, plans.NewEpochCopyService(planner, offeringsSvc))
			// The special days and weeks (issue #562).
			specialSvc := special.NewService(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs})
			r.Service(&epochsv1.SpecialDayService_ServiceDesc, specialSvc)
			for kind, handler := range specialSvc.Jobs() {
				r.Job(kind, handler)
			}
			special.RegisterTopics()
			// The student's own text in her week plan (issue #426).
			r.Service(&epochsv1.PlanTextService_ServiceDesc, plans.NewPlanTextService(planner))
			// The week plans of many children at once (wish #457).
			r.Service(&epochsv1.PlanOverviewService_ServiceDesc, plans.NewPlanOverviewService(planner))
			r.Service(&epochsv1.SelfModuleService_ServiceDesc, plans.NewSelfModuleService(planner))
			// The participant lists and the enrolments as files, and the history of the downloads (slice 2E.1).
			r.Service(&epochsv1.ExportService_ServiceDesc, exports.NewService(r.Pool, r.Clock, r.Log))
			// The one-time import of the existing modules and offerings (slice 2E.4).
			r.Service(&epochsv1.CatalogImportService_ServiceDesc, importer.NewService(r.Pool, r.Clock, r.Log))
			// The day sheet *Tagblatt* and the marks *nicht da* (slice 2E.6).
			sheet := daysheet.NewService(r.Pool, r.Clock, r.Log).WithPresence(r.Presence).WithDuty(r.Duty).WithWake(r.WakeJobs)
			r.Service(&epochsv1.DaySheetService_ServiceDesc, sheet)
			// The view *Team* of the day sheet (issue #565).
			r.Service(&epochsv1.TeamDayService_ServiceDesc, daysheet.NewTeamService(sheet, command.Runner{Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}))
			// At which other site a child has a module (slice 7B.3).
			if r.Onsite != nil {
				r.Onsite.AddPlaces(daysheet.Places{})
			}
			// The completions of an offering (slice 2F.1).
			completed := completions.NewService(r.Pool, r.Clock, r.Log)
			r.Service(&epochsv1.CompletionService_ServiceDesc, completed)
			// The questions of the weekly and epoch reflection in the settings (slice 2F.11).
			r.Service(&epochsv1.ReflectionCatalogService_ServiceDesc, completions.NewQuestionService(completed))
			completions.RegisterTopics()
			// What follows the completions of an epoch: the reminders, the one notice, *Eltern benachrichtigen* (slice 2F.10).
			evaluationSvc := evaluation.NewService(r.Pool, r.Clock, r.Log, plans.PlanFor, r.People)
			r.Service(&epochsv1.EvaluationService_ServiceDesc, evaluationSvc)
			evaluation.RegisterTopics()
			// What the year report reads of the modules, and the way back for a summary written there (slice 6B.4).
			if r.People != nil {
				r.People.SetOfferingTexts(evaluation.OfferingTexts{Table: reports.Overview})
				r.People.SetGoals(completions.Goals{}) // her week plan can take the goal over as a task
				r.People.SetStudyTimeName(func(ctx context.Context, db people.Querier) (string, error) { return printouts.StudyTimeName(ctx, db) })
			}
			for kind, handler := range evaluationSvc.Jobs() {
				r.Job(kind, handler)
			}
			// The reports of a student, computed on request (milestone 2G).
			r.Service(&epochsv1.ReportService_ServiceDesc, reports.NewService(r.Pool, r.Clock, r.Log))
			// The anonymous surveys: opened, reminded of and closed by jobs at the start of a day (slice 2H.1).
			surveySvc := surveys.NewService(r.Pool, r.Clock, r.Log)
			r.Service(&epochsv1.SurveyService_ServiceDesc, surveySvc)
			r.Job(surveys.JobOpen, surveySvc.OpenJob)
			r.Job(surveys.JobRemind, surveySvc.RemindJob)
			r.Job(surveys.JobClose, surveySvc.CloseJob)
			surveys.RegisterTopics()
			// The notice that an enrolment window opened, queued when an epoch is saved (slice 2B.1).
			r.Job(catalog.JobEnrolmentOpen, planner.OpenJob)
			// The draw at the close of the window (slice 2B.5).
			r.Job(catalog.JobDraw, planner.DrawJob)
			// What a removal remembers for its Rückgängig goes when the 24 hours are over (REQ-CUST-ACAD-008).
			r.Job(plans.JobForgetRemovals, planner.ForgetRemovalsJob)
			// The two reminders of the coach: undecided trials after the first week, unconfirmed plans a week before (slice 2F.8).
			r.Job(catalog.JobTrialReminder, planner.TrialReminderJob)
			r.Job(catalog.JobPlanReminder, planner.PlanReminderJob)
			r.Job(catalog.JobRemindersBackfill, planner.RemindersBackfillJob)
			// The reminders of the epochs that exist already, queued once (the key makes later starts no-ops).
			if r.Pool != nil {
				if err := catalog.EnqueueRemindersBackfill(context.Background(), r.Pool, r.Clock.Now()); err != nil {
					return err
				}
				if err := catalog.EnqueueCompletionsBackfill(context.Background(), r.Pool, r.Clock.Now()); err != nil {
					return err
				}
			}
			// The notice that enrolment for the whole school year opened, at the date the school admin set (slice 2D.21).
			r.Job(catalog.JobYearPlanningOpen, catalogSvc.YearOpenJob)
			plans.RegisterTopic()
			// The choice how the notices of the feature are mailed (slice 2E.3): Module und Einschreibung on the account page.
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeCategoryEpochs)
			}
			plans.RegisterRequestTopics()
			offerings.RegisterTopics()
			modules.RegisterTopics()
			catalog.RegisterTopic()
			daysheet.RegisterTopic()
			// The notices of an offering in the notification list (slice 2A.6).
			if r.Notices != nil {
				r.Notices.FamilyWeek() // *Meine Woche* is the start page of a family
				r.Notices.Register(plans.KindEnrolmentOpen, plans.Renderer())
				r.Notices.Register(daysheet.KindModuleMissing, daysheet.Renderer())
				r.Notices.Register(covers.KindSubstitute, daysheet.TeamRenderer())
				r.Notices.Register(catalog.KindEpochChanged, catalog.Renderer())
				r.Notices.Register(catalog.KindYearPlanningOpen, catalog.YearRenderer())
				for _, renderers := range []map[string]notify.Renderer{
					offerings.Renderers(),
					modules.Renderers(),
					offerings.WindowRenderers(),
					plans.DrawRenderers(),
					plans.CoachRenderers(),
					plans.CoachingRenderers(),
					plans.DecisionRenderers(),
					plans.PlanRenderers(),
					plans.SelfRenderers(),
					plans.GridUnlockRenderers(),
					plans.GridRuleRenderers(),
					plans.ReminderRenderers(),
					plans.CoachReminderRenderers(),
					plans.RequestRenderers(),
					plans.RemarkRenderers(),
					completions.Renderers(),
					evaluation.Renderers(),
					surveys.Renderers(),
					offerings.RequestRenderers(),
					plans.EpochCopyRenderers(),
					special.Renderers(),
				} {
					// Whoever reads a notice as staff never finds her own child behind its link.
					for kind, renderer := range plans.StaffLinks(renderers) {
						r.Notices.Register(kind, renderer)
					}
				}
			}
			// The confirmed modules of a student and the offerings of a teacher in the calendar files and subscriptions (slice 2E.2).
			if r.Calendar != nil {
				r.Calendar.Add(calendar.Source{})
			}
			// The rooms, subjects and time windows its offerings and modules use are kept (slice 2A.8).
			if r.Usages != nil {
				r.Usages.Add(offerings.Usage{})
				// The coaching appointments are uses of the grids and windows too (slice 2F.9d).
				r.Usages.Add(plans.CoachingUsage{})
				r.Usages.AddEffects(plans.WindowEffects{})
			}
			// The dashboard, the person page and a coach move of the people pages (slice 2C.5).
			if r.People != nil {
				r.People.AddPlans(plans.Facts{})
				r.People.AddTaught(plans.Facts{})
				// What a teacher who leaves hands to her successor (slice 5C.3).
				r.People.AddLifecycle(offerings.Handover{})
				r.People.AddLifecycle(special.Handover{})
				// A child who changes the class or the level gives her place in a special day back (issue #562).
				r.People.AddContacts(specialSvc)
				// The appointments of children who are kept from the reader (REQ-CUST-SAFE-012).
				r.People.AddHidden(plans.Hidden...)
			}
			// Whom a teacher teaches, for whoever asks (the allergies on a student's page, slice 6A.1).
			if r.Duty != nil {
				r.Duty.Teaching = daysheet.Teaching{}
				r.Duty.Lessons = daysheet.Lessons{}
			}
			return nil
		},
	}
}
