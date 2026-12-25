package seed

// The assembly point on the demo (REQ-CUST-SAFE-008, -015): the school admins and the coach hear at once of a child missing after an alarm, the parents when a
// school admin decides it; and the drill of the last school day, with its log and the closed case of a child who turned up three minutes after the end.

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

func (d *daily) alarm() error {
	rules := safety.NewMissing(d.run(safety.Name))
	old, err := rules.GetSafetySettings(d.as(Karin), &safetyv1.GetSafetySettingsRequest{})
	if err != nil {
		return err
	}
	if _, err := rules.SaveSafetySettings(d.as(Karin), &safetyv1.SaveSafetySettingsRequest{IdempotencyKey: d.key(),
		Settings: &safetyv1.SafetySettings{TellsCoach: true, ParentsWait: true, TakeOverMinutes: old.Settings.TakeOverMinutes, Version: old.Settings.Version}}); err != nil {
		return err
	}
	today, err := time.Parse(time.DateOnly, d.today)
	if err != nil {
		return err
	}
	days, err := presence.SchoolDays(d.ctx, d.tx, today.AddDate(0, 0, -30), today.AddDate(0, 0, -1))
	if err != nil || len(days) == 0 {
		return err // nobody was at school in the last weeks
	}
	day := days[len(days)-1]
	// at runs the commands of a minute after ten on that day.
	at := func(minute int) command.Runner {
		return command.Runner{Feature: safety.Name, Pool: command.InTx(d.tx), Clock: instant{time.Date(day.Year(), day.Month(), day.Day(), 10, minute, 0, 0, clock.Zurich)},
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	point := func(minute int) *safety.Attendance {
		return safety.NewAttendance(at(minute), onsite.NewHooks(&presence.Hooks{}), &duty.Hooks{})
	}
	var site string
	if err := d.tx.QueryRow(d.ctx, `SELECT coalesce((SELECT site_id::text FROM sites ORDER BY name LIMIT 1), '')`).Scan(&site); err != nil {
		return err
	}
	drill, err := point(0).StartEvacuation(d.as(Claudia), &safetyv1.StartEvacuationRequest{IdempotencyKey: d.key(), Kind: safetyv1.EvacuationKind_EVACUATION_KIND_DRILL, SiteId: site})
	if err != nil {
		return err
	}
	list, err := point(1).GetEvacuation(d.as(Claudia), &safetyv1.GetEvacuationRequest{EvacuationId: drill.EvacuationId})
	if err != nil {
		return err
	}
	// Three people tick one after the other; the last child on the list, whose parents are no persona, is nowhere.
	var missing string
	marks := map[int][]*safetyv1.EvacuationMark{}
	for i, p := range list.People {
		if p.Group != safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED {
			continue
		}
		if p.Who == safetyv1.EvacuationWho_EVACUATION_WHO_CHILD {
			var ours bool
			if err := d.tx.QueryRow(d.ctx, `SELECT EXISTS (SELECT 1 FROM student_guardians JOIN guardians USING (guardian_id) JOIN demo_personas USING (user_id) WHERE student_id = $1::uuid)
				OR EXISTS (SELECT 1 FROM students JOIN demo_personas USING (user_id) WHERE student_id = $1::uuid)`, p.Id).Scan(&ours); err != nil {
				return err
			}
			if missing == "" && !ours {
				missing = p.Id
				continue
			}
		}
		marks[i%3] = append(marks[i%3], &safetyv1.EvacuationMark{Id: d.key(), PersonId: p.Id, State: safetyv1.EvacuationState_EVACUATION_STATE_PRESENT})
	}
	for i, who := range []context.Context{d.as(Claudia), d.as(Lukas), d.as(Andrea)} {
		if len(marks[i]) == 0 {
			continue
		}
		if _, err := point(3+2*i).MarkEvacuation(who, &safetyv1.MarkEvacuationRequest{EvacuationId: drill.EvacuationId, Marks: marks[i]}); err != nil {
			return err
		}
	}
	end := &safetyv1.EndEvacuationRequest{IdempotencyKey: d.key(), EvacuationId: drill.EvacuationId, Told: "Karin Tobler"}
	if missing != "" {
		end.MissingIds = []string{missing}
	}
	if _, err := point(9).EndEvacuation(d.as(Claudia), end); err != nil {
		return err
	}
	cases, err := safety.NewMissing(at(12)).ListOpenCases(d.as(Karin), &safetyv1.ListOpenCasesRequest{})
	if err != nil {
		return err
	}
	for _, c := range cases.Cases {
		if _, err := safety.NewMissing(at(12)).CloseMissingCase(d.as(Karin), &safetyv1.CloseMissingCaseRequest{IdempotencyKey: d.key(), CaseId: c.Id}); err != nil {
			return err
		}
	}
	return nil
}
