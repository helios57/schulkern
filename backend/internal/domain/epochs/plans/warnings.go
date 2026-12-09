package plans

import (
	"slices"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The warnings of an enrolment (slice 2B.4; DATA-MODEL §4, "Enrolment warnings"; AGENTS.md §5). None
// blocks: an enrolment with one is saved as PENDING and waits for the offering's teacher or the
// student's coach. TRIAL marks a trial enrolment (slice 2B.8).
const (
	WarnGrade        = "RULE_GRADE"
	WarnPrerequisite = "RULE_PREREQUISITE"
	WarnAgreement    = "RULE_AGREEMENT"
	WarnClash        = "CLASH"
	WarnWindowClosed = "WINDOW_CLOSED"
	WarnTrial        = "TRIAL"
)

// MaxNote is the longest student note.
const MaxNote = 500

// warningsOf lists the warnings of a pick in the order of the contract: the module's rules the student
// does not meet (the agreement rule is never met by itself), a clash with another choice and a pick
// after the enrolment window.
func warningsOf(rules []*epochsv1.RuleCheck, clash, windowClosed bool) []string {
	var out []string
	has := func(kind epochsv1.RuleKind, unmetOnly bool) bool {
		return slices.ContainsFunc(rules, func(r *epochsv1.RuleCheck) bool {
			return r.GetRule().GetKind() == kind && (!unmetOnly || !r.GetMet())
		})
	}
	if has(epochsv1.RuleKind_RULE_KIND_GRADE_RANGE, true) {
		out = append(out, WarnGrade)
	}
	if has(epochsv1.RuleKind_RULE_KIND_PREREQUISITE, true) {
		out = append(out, WarnPrerequisite)
	}
	if has(epochsv1.RuleKind_RULE_KIND_AGREEMENT, false) {
		out = append(out, WarnAgreement)
	}
	if clash {
		out = append(out, WarnClash)
	}
	if windowClosed {
		out = append(out, WarnWindowClosed)
	}
	return out
}

// stateOfPick is the state a new enrolment is saved in: PENDING with any warning, else REQUESTED in a
// limited offering (until the draw) and CONFIRMED in an unlimited one.
func stateOfPick(warnings []string, max int) string {
	switch {
	case len(warnings) > 0:
		return Pending
	case max > 0:
		return Requested
	default:
		return Confirmed
	}
}
