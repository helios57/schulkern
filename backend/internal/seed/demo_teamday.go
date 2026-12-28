package seed

// The day sheet of the team on the demo (REQ-CUST-GOV-100 to -103): on the next school day of the epoch a colleague is not there, a lesson is open, another one
// has a substitute, a meeting stands in *Erinnern*, and there are notes.

import (
	"io"
	"log/slog"
	"slices"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (d *daily) teamDay() error {
	next, ok, err := presence.NextSchoolDay(d.ctx, d.tx, d.now)
	if err != nil || !ok {
		return err
	}
	// A school day after the last epoch of a year has no blocks.
	var inside bool
	if err := d.tx.QueryRow(d.ctx, `SELECT EXISTS (SELECT 1 FROM epochs WHERE active_period @> $1::date)`, next).Scan(&inside); err != nil || !inside {
		return err
	}
	team := daysheet.NewTeamService(daysheet.NewService(nil, instant{d.now}, slog.New(slog.NewTextHandler(io.Discard, nil))), d.run("epochs"))
	office, day := d.as(Karin), localDate(next)
	own, err := team.GetTeamDay(d.as(Lukas), &epochsv1.GetTeamDayRequest{Date: day})
	if err != nil {
		return err
	}
	at := &epochsv1.GetTeamDayRequest{Date: day, SiteId: own.SiteId, LevelId: own.LevelId}
	got, err := team.GetTeamDay(office, at)
	if err != nil {
		return err
	}
	// Two lessons of colleagues without a persona: whoever tries the demo is there herself.
	type lesson struct {
		who  string
		duty *epochsv1.TeamDuty
	}
	var lessons []lesson
	for _, p := range got.People {
		if p.PersonId == d.users[Lukas.Persona] || p.UserId == "" {
			continue
		}
		for _, c := range p.Cells {
			for _, x := range c.Duties {
				if !x.Elsewhere && !x.Coaching && c.State != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY && !slices.ContainsFunc(lessons, func(l lesson) bool { return l.duty.Id == x.Id }) {
					lessons = append(lessons, lesson{p.PersonId, x})
				}
			}
		}
	}
	away := map[string][]*epochsv1.TeamTime{}
	for i, l := range lessons {
		if i == 2 {
			break
		}
		times := away[l.who]
		if !slices.ContainsFunc(times, func(t *epochsv1.TeamTime) bool { return t.StartsAt < l.duty.EndsAt && l.duty.StartsAt < t.EndsAt }) {
			away[l.who] = append(times, &epochsv1.TeamTime{StartsAt: l.duty.StartsAt, EndsAt: l.duty.EndsAt})
		}
	}
	for who, times := range away {
		if _, err := team.SetTeamAway(office, &epochsv1.SetTeamAwayRequest{IdempotencyKey: d.key(), Date: day, PersonId: who, Times: times}); err != nil {
			return err
		}
	}
	if len(lessons) > 1 {
		if _, err := team.SaveSubstitute(office, &epochsv1.SaveSubstituteRequest{IdempotencyKey: d.key(), Date: day, DutyId: lessons[1].duty.Id, ReplacedId: lessons[1].duty.ReplacedId, PersonId: d.users[Lukas.Persona], Anyway: true}); err != nil {
			return err
		}
	}
	if _, err := team.SaveTeamMeeting(office, &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: d.key(), Date: day, StartsAt: "16:15", EndsAt: "17:00", Title: "Planung Projektwoche",
		UserIds: []string{d.users[Karin.Persona], d.users[Lukas.Persona]}, Anyway: true}); err != nil {
		return err
	}
	if _, err := team.SaveTeamNote(d.as(Lukas), &epochsv1.SaveTeamNoteRequest{IdempotencyKey: d.key(), Date: day, UserId: d.users[Lukas.Persona], Text: "Beamer aus dem Lager holen"}); err != nil {
		return err
	}
	_, err = team.SaveTeamNote(office, &epochsv1.SaveTeamNoteRequest{IdempotencyKey: d.key(), Date: day, SiteId: own.SiteId, LevelId: own.LevelId, Text: "Der Kopierer im ersten Stock ist defekt. Die Pausenaufsicht beginnt heute fünf Minuten früher."})
	return err
}
