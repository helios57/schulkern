package plans

import (
	"slices"
	"testing"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The warnings of a pick over every combination of the three rules (met or not), a clash and a closed
// window, and the state each is saved in (slice 2B.4; DATA-MODEL §4, "Enrolment warnings").
func TestWarningsAndState_table(t *testing.T) {
	t.Parallel()
	check := func(kind epochsv1.RuleKind, met bool) *epochsv1.RuleCheck {
		return &epochsv1.RuleCheck{Rule: &epochsv1.ModuleRule{Kind: kind}, Met: met}
	}
	// A rule is absent, met or not met; the agreement is never met by itself.
	const absent, met, unmet = 0, 1, 2
	build := func(grade, pre, agree int) []*epochsv1.RuleCheck {
		var rules []*epochsv1.RuleCheck
		for kind, state := range map[epochsv1.RuleKind]int{
			epochsv1.RuleKind_RULE_KIND_GRADE_RANGE: grade, epochsv1.RuleKind_RULE_KIND_PREREQUISITE: pre,
			epochsv1.RuleKind_RULE_KIND_AGREEMENT: agree} {
			if state != absent {
				rules = append(rules, check(kind, state == met))
			}
		}
		return rules
	}
	n := 0
	for grade := range 3 {
		for pre := range 3 {
			for agree := range 2 {
				for _, clash := range []bool{false, true} {
					for _, closed := range []bool{false, true} {
						var want []string
						if grade == unmet {
							want = append(want, WarnGrade)
						}
						if pre == unmet {
							want = append(want, WarnPrerequisite)
						}
						if agree != absent {
							want = append(want, WarnAgreement)
						}
						if clash {
							want = append(want, WarnClash)
						}
						if closed {
							want = append(want, WarnWindowClosed)
						}
						got := warningsOf(build(grade, pre, agree*unmet), clash, closed)
						if !slices.Equal(got, want) {
							t.Errorf("grade %d pre %d agree %d clash %v closed %v: %v, want %v", grade, pre, agree, clash, closed, got, want)
						}
						for max, free := range map[int]string{0: Confirmed, 8: Requested} {
							state := stateOfPick(got, max)
							if len(want) > 0 {
								if state != Pending {
									t.Errorf("%v: state %s, want PENDING", want, state)
								}
							} else if state != free {
								t.Errorf("no warning, max %d: state %s, want %s", max, state, free)
							}
						}
						n++
					}
				}
			}
		}
	}
	if n != 72 {
		t.Fatalf("combinations: %d", n)
	}
}

// Overlap by real times: touching ends are no clash, an offering without a fixed time never clashes.
func TestOverlap_realTimes(t *testing.T) {
	t.Parallel()
	at := func(day int32, from, to string) *epochsv1.Offering {
		return &epochsv1.Offering{StartsAt: from, EndsAt: to, Fields: &epochsv1.OfferingFields{Weekday: day}}
	}
	for _, c := range []struct {
		a, b *epochsv1.Offering
		want bool
	}{
		{at(4, "13:30", "14:30"), at(4, "14:30", "15:00"), false},
		{at(4, "13:30", "14:30"), at(4, "14:15", "15:00"), true},
		{at(4, "13:30", "14:30"), at(3, "13:30", "14:30"), false},
		{at(4, "13:30", "14:30"), at(0, "", ""), false},
		{at(4, "13:30", "15:45"), at(4, "14:45", "15:45"), true},
	} {
		if got := overlap(c.a, c.b); got != c.want {
			t.Errorf("%v %v: %v", c.a, c.b, got)
		}
	}
}
