package plans

// What stands against an enrolment, with the identity of each cause (REQ-CUST-ACAD-008). A warning alone says "a clash"; its causes say with
// which choice and how firmly that one held its time. An acceptance and an undo cover exactly the causes of their moment, never a new one of the
// same kind.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// causes maps each cause to its weight: a cause of today is covered by the same one of then with at least its weight.
type causes map[string]int

// causeCapacity is a place over the maximum; its weight is how many places over it is.
const causeCapacity = "CAPACITY"

// firmness is the weight of a clash: a choice that now holds its time more firmly than it did is a new cause.
func (c choice) firmness() int {
	switch {
	case c.status == Pending:
		return 1
	case c.status == Confirmed && c.trial:
		return 2
	case c.status == Requested:
		return 3
	case c.status == Confirmed:
		return 4
	}
	return 0 // a place on the waitlist and a rejected enrolment hold no time
}

// causesOf lists what stands against a module: the rules the student does not meet, the choices and self modules it overlaps, and the closed
// window.
func causesOf(rules []*epochsv1.RuleCheck, beside []choice, closed bool) causes {
	out := causes{}
	for _, r := range rules {
		switch m := r.Rule; {
		case r.Met:
		case m.Kind == epochsv1.RuleKind_RULE_KIND_GRADE_RANGE:
			out[fmt.Sprintf("%s %d-%d", WarnGrade, m.GradeFrom, m.GradeTo)] = 1
		case m.Kind == epochsv1.RuleKind_RULE_KIND_PREREQUISITE:
			out[WarnPrerequisite+" "+m.RequiredModuleId] = 1
		default:
			out[WarnAgreement] = 1
		}
	}
	for _, c := range beside {
		if n := c.firmness(); n > 0 {
			out[WarnClash+" "+c.id] = n
		}
	}
	if closed {
		out[WarnWindowClosed] = 1
	}
	return out
}

// beyond lists the kinds of the causes that then does not cover, each once: nothing for the same or fewer causes.
func (c causes) beyond(then causes) []string {
	var out []string
	for key, weight := range c {
		if kind, _, _ := strings.Cut(key, " "); then[key] < weight && !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

// stored is the form of the columns accepted_causes and undo_causes.
func (c causes) stored() []string {
	out := []string{}
	for key, weight := range c {
		out = append(out, key+"="+strconv.Itoa(weight))
	}
	slices.Sort(out)
	return out
}

func storedCauses(list []string) causes {
	out := causes{}
	for _, s := range list {
		if i := strings.LastIndexByte(s, '='); i > 0 {
			out[s[:i]], _ = strconv.Atoi(s[i+1:])
		}
	}
	return out
}

// planChoices is everything that holds a time in the plan: its active enrolments and approved self modules.
func planChoices(ctx context.Context, tx querier, planID string) ([]choice, error) {
	active, err := readChoices(ctx, tx, planID, false)
	if err != nil {
		return nil, err
	}
	busy, err := selfBusy(ctx, tx, planID)
	return append(active, busy...), err
}

// causesNow lists what stands against an offering for the student today, beside the given choices of her plan (itself aside).
func causesNow(ctx context.Context, tx pgx.Tx, now time.Time, student, offeringID string, plan []choice, closed bool) (causes, error) {
	var moduleID, epochID string
	if err := tx.QueryRow(ctx, `SELECT module_id::text, epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, offeringID).Scan(&moduleID, &epochID); err != nil {
		return nil, err
	}
	me, err := choiceOf(ctx, tx, offeringID)
	if err != nil {
		return nil, err
	}
	rules, err := rulesFor(ctx, tx, student, moduleID, catalog.Epoch{ID: epochID}, catalog.Day(now))
	if err != nil {
		return nil, err
	}
	var beside []choice
	for _, c := range plan {
		if c.offeringID != offeringID && c.takes(me) {
			beside = append(beside, c)
		}
	}
	return causesOf(rules, beside, closed), nil
}

// acceptedNow is what a decider accepts with a waiting enrolment: what stands against it at this moment. The closed window counts only when the
// enrolment was made after it.
func acceptedNow(ctx context.Context, tx pgx.Tx, now time.Time, student, planID, enrolment string) ([]string, error) {
	var offeringID string
	var late bool
	if err := tx.QueryRow(ctx, `SELECT offering_id::text, warnings @> ARRAY[$2::text] FROM enrolments WHERE enrolment_id = $1::uuid`, enrolment, WarnWindowClosed).
		Scan(&offeringID, &late); err != nil {
		return nil, err
	}
	plan, err := planChoices(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	found, err := causesNow(ctx, tx, now, student, offeringID, plan, late)
	return found.stored(), err
}
